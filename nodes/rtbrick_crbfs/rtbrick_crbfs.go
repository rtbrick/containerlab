// Copyright 2026 RtBrick, Inc.
// Licensed under the BSD 3-Clause License.
// SPDX-License-Identifier: BSD-3-Clause

// Package rtbrick_crbfs implements the kind of cRBFS, RtBrick's RBFS in a
// container.
package rtbrick_crbfs

import (
	"context"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/log"

	clabconstants "github.com/srl-labs/containerlab/constants"
	clabexec "github.com/srl-labs/containerlab/exec"
	clabnodes "github.com/srl-labs/containerlab/nodes"
	clabtypes "github.com/srl-labs/containerlab/types"
	clabutils "github.com/srl-labs/containerlab/utils"
)

var kindNames = []string{"rtbrick_crbfs", "crbfs"}

const (
	// DefaultImage is used if the node has no image configured.
	DefaultImage = "dkr.rtbrick.net:5000/rbfs-r2cp-virtual-containerlab:development"

	// envHostOSHostname is the lab host's name. With the container's hostname
	// it seeds the node's platform identity, which the data-port MACs derive
	// from.
	envHostOSHostname = "HOST_OS_HOSTNAME"
	// envPassword is the password the image sets for the supervisor user.
	envPassword = "RBFS_PASSWORD"
	// cliUser is the only user whose password the image sets.
	cliUser = "supervisor"

	// authDir holds the API signing key and system token in the container.
	authDir = "/var/rtbrick/auth"

	// startupConfig is the file the image applies on first boot, as RBFS CLI
	// set lines ending with commit; configFile its copy in the lab directory.
	startupConfig = "/var/config/startup.cfg"
	configFile    = "startup.cfg"

	// maxHostnameLen is the Linux hostname limit (HOST_NAME_MAX).
	maxHostnameLen = 64

	generateable     = true
	generateIfFormat = "hostif-0-0-%d"
)

var (
	defaultCredentials = clabnodes.NewCredentials(cliUser, "supervisor")

	// defaultTmpfs are the tmpfs mounts systemd in the image expects.
	defaultTmpfs = []string{"/run", "/run/lock", "/tmp"}

	// hostHostname and hostAuthDir are the host lookups, replaced in tests.
	hostHostname = os.Hostname
	// hostAuthDir holds the host's API signing key and system token when the
	// host has them, for example for ctrld. Bound into every node, all nodes
	// and ctrld share one key; without it, each node generates its own.
	hostAuthDir = authDir

	// rbfsIfaceRe matches a data port as RBFS names it, an alias of the
	// Linux interface; linuxIfaceRe the Linux interface.
	rbfsIfaceRe  = regexp.MustCompile(`^hostif-\d+/\d+/\d+$`)
	linuxIfaceRe = regexp.MustCompile(`^hostif-\d+-\d+-\d+$`)
)

// Register registers the node in the NodeRegistry.
func Register(r *clabnodes.NodeRegistry) {
	generateNodeAttributes := clabnodes.NewGenerateNodeAttributes(generateable, generateIfFormat)
	nrea := clabnodes.NewNodeRegistryEntryAttributes(defaultCredentials, generateNodeAttributes, nil)

	r.Register(kindNames, func() clabnodes.Node {
		return new(crbfs)
	}, nrea)
}

type crbfs struct {
	clabnodes.DefaultNode
}

func (n *crbfs) Init(cfg *clabtypes.NodeConfig, opts ...clabnodes.NodeOption) error {
	n.DefaultNode = *clabnodes.NewDefaultNode(n)
	n.Cfg = cfg
	n.InterfaceRegexp = rbfsIfaceRe

	n.Cfg.ResStartupConfig = path.Join(n.Cfg.LabDir, configFile)
	// A suppressed config is not written; binding the missing file would
	// make the runtime create a directory in its place.
	if !n.Cfg.SuppressStartupConfig {
		n.Cfg.Binds = append(n.Cfg.Binds, n.Cfg.ResStartupConfig+":"+startupConfig+":ro")
	}

	if n.Cfg.Image == "" {
		n.Cfg.Image = DefaultImage
	}
	if n.Cfg.CgroupnsMode == "" {
		n.Cfg.CgroupnsMode = "private"
	}

	if n.Cfg.Tmpfs == nil {
		n.Cfg.Tmpfs = map[string]string{}
	}
	for _, p := range defaultTmpfs {
		setDefault(n.Cfg.Tmpfs, p, "")
	}

	n.setHostname()

	if n.Cfg.Env == nil {
		n.Cfg.Env = map[string]string{}
	}
	if h, err := hostHostname(); err == nil {
		setDefault(n.Cfg.Env, envHostOSHostname, h)
	}
	setDefault(n.Cfg.Env, envPassword, n.Cfg.Credentials.Password)
	if u := n.Cfg.Credentials.Username; u != "" && u != cliUser {
		log.Warnf("node %s: username %q is not applied, cRBFS only sets the password of %s",
			n.Cfg.ShortName, u, cliUser)
	}

	if !clabutils.DestinationBindMountExists(n.Cfg.Binds, authDir) && isDir(hostAuthDir) {
		n.Cfg.Binds = append(n.Cfg.Binds, hostAuthDir+":"+authDir+":ro")
	}

	for _, o := range opts {
		o(n)
	}

	return nil
}

// PreDeploy writes the node's startup config to its lab directory.
func (n *crbfs) PreDeploy(ctx context.Context, params *clabnodes.PreDeployParams) error {
	if err := n.DefaultNode.PreDeploy(ctx, params); err != nil {
		return err
	}

	modulesChecked.Do(checkModules)

	clabutils.CreateDirectory(n.Cfg.LabDir, clabconstants.PermissionsOpen)

	cfg, err := n.startupConfig()
	if err != nil {
		return err
	}

	return n.GenerateConfig(ctx, n.Cfg.ResStartupConfig, cfg)
}

// SaveConfig writes the node's running config, as set lines ending in a
// commit, to its startup config in the lab directory. The next deploy boots
// from it, until a deploy with reconfigure or enforce writes the topology's
// config again. The file is kept when the CLI fails or shows no config.
func (n *crbfs) SaveConfig(ctx context.Context) (*clabnodes.SaveConfigResult, error) {
	home := "/home/" + cliUser
	cmd := clabexec.NewExecCmdFromSlice([]string{
		"runuser", "-u", cliUser, "--",
		"env", "-C", home, "HOME=" + home, "USER=" + cliUser,
		// The CLI needs a session ID, which an SSH login sets.
		"SSH_SESSION_ID=containerlab-save",
		"cli", "-n", "-1", "show", "config", "set",
	})

	res, err := n.RunExec(ctx, cmd)
	if err != nil {
		return nil, fmt.Errorf("%s: saving the config: %w", n.Cfg.ShortName, err)
	}

	if rc := res.GetReturnCode(); rc != 0 {
		return nil, fmt.Errorf("%s: saving the config: the CLI failed with exit code %d: %s",
			n.Cfg.ShortName, rc, strings.TrimSpace(res.GetStdErrString()))
	}

	var cfg strings.Builder

	for line := range strings.Lines(res.GetStdOutString()) {
		line = strings.TrimRight(line, " \r\n")
		if strings.HasPrefix(line, "set ") || line == "set" {
			cfg.WriteString(line + "\n")
		}
	}

	if cfg.Len() == 0 {
		return nil, fmt.Errorf("%s: saving the config: the CLI showed no configuration: %s",
			n.Cfg.ShortName, strings.TrimSpace(res.GetStdOutString()))
	}

	cfg.WriteString("commit\n")

	err = os.WriteFile(n.Cfg.ResStartupConfig, []byte(cfg.String()),
		clabconstants.PermissionsFileDefault)
	if err != nil {
		return nil, fmt.Errorf("%s: saving the config: %w", n.Cfg.ShortName, err)
	}

	log.FromContext(ctx).Info("Saved the running config", "node", n.Cfg.ShortName,
		"path", n.Cfg.ResStartupConfig)

	return &clabnodes.SaveConfigResult{ConfigPath: n.Cfg.ResStartupConfig}, nil
}

// startupConfig is the default config, the default config with the user's
// partial config before its final commit, or the user's full config. The
// image commits once, at the end, so commit lines of a partial are dropped.
func (n *crbfs) startupConfig() (string, error) {
	defaults := n.defaultConfig()
	if n.Cfg.StartupConfig == "" {
		return defaults + "commit\n", nil
	}

	user, err := os.ReadFile(n.Cfg.StartupConfig)
	if err != nil {
		return "", err
	}
	if !clabutils.IsPartialConfigFile(n.Cfg.StartupConfig) {
		return string(user), nil
	}

	var b strings.Builder
	b.WriteString(defaults)
	for line := range strings.Lines(string(user)) {
		if strings.TrimSpace(line) == "commit" {
			continue
		}
		b.WriteString(line)
		if !strings.HasSuffix(line, "\n") {
			b.WriteString("\n")
		}
	}
	b.WriteString("commit\n")

	return b.String(), nil
}

// defaultConfig makes the node's linked ports usable: each gets its Linux
// interface as host-if. It keeps CLI changes across container restarts, names
// the element after the container, as ctrld tells nodes apart by it, and
// enables the web GUI. It ends without commit.
func (n *crbfs) defaultConfig() string {
	var b strings.Builder

	b.WriteString("set system load-last-config true\n")
	fmt.Fprintf(&b, "set system host element-name %s\n", n.Cfg.LongName)
	b.WriteString("set system web-gui admin-state enable\n")

	ports := make([]string, 0, len(n.Endpoints))
	for _, e := range n.Endpoints {
		ports = append(ports, e.GetIfaceName())
	}
	slices.SortFunc(ports, comparePorts)

	for _, linux := range ports {
		rbfs := rbfsName(linux)
		fmt.Fprintf(&b, "set interface %s\n", rbfs)
		fmt.Fprintf(&b, "set interface %s host-if %s\n", rbfs, linux)
	}

	return b.String()
}

// rbfsName turns a Linux data port, hostif-X-Y-Z, into its RBFS name.
func rbfsName(linux string) string {
	return "hostif-" + strings.ReplaceAll(strings.TrimPrefix(linux, "hostif-"), "-", "/")
}

// comparePorts orders Linux data ports by their numbers.
func comparePorts(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "hostif-"), "-")
	pb := strings.Split(strings.TrimPrefix(b, "hostif-"), "-")
	for i := range min(len(pa), len(pb)) {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x - y
		}
	}

	return len(pa) - len(pb)
}

// GetMappedInterfaceName maps a data port as RBFS names it, hostif-X/Y/Z, to
// its Linux interface, hostif-X-Y-Z.
func (*crbfs) GetMappedInterfaceName(ifName string) (string, error) {
	return strings.ReplaceAll(ifName, "/", "-"), nil
}

// CheckInterfaceName allows only data ports, in either form; the topology's
// RBFS names are mapped by now.
func (n *crbfs) CheckInterfaceName() error {
	for _, e := range n.Endpoints {
		if !linuxIfaceRe.MatchString(e.GetIfaceName()) {
			return fmt.Errorf("%s: interface name %q is not a cRBFS data port, "+
				"expected hostif-X/Y/Z or hostif-X-Y-Z", n.Cfg.ShortName, e.GetIfaceName())
		}
	}

	return n.CheckInterfaceOverlap()
}

// setHostname defaults the hostname to the container name, which tells nodes of
// different labs apart in the prompt, the logs and ctrld, and gives them
// different data-port MACs. A container name over the Linux limit leaves the
// runtime's default, the node name.
func (n *crbfs) setHostname() {
	if n.Cfg.Hostname != "" {
		return
	}
	if len(n.Cfg.LongName) > maxHostnameLen {
		log.Warnf("node %s: container name %s is longer than %d characters, using hostname %s; "+
			"nodes of the same name in other labs on this host get the same data-port MACs",
			n.Cfg.ShortName, n.Cfg.LongName, maxHostnameLen, n.Cfg.ShortName)

		return
	}
	n.Cfg.Hostname = n.Cfg.LongName
}

func isDir(p string) bool {
	fi, err := os.Stat(p)

	return err == nil && fi.IsDir()
}

func setDefault(m map[string]string, key, value string) {
	if _, ok := m[key]; !ok {
		m[key] = value
	}
}

// mplsModules are the kernel modules RBFS needs for MPLS and L3VPN traffic.
var mplsModules = []string{"mpls_router", "mpls_iptunnel", "mpls_gso", "vrf"}

var (
	// moduleLoaded reports whether a kernel module is loaded or built in.
	moduleLoaded = clabutils.IsKernelModuleLoaded
	// modulesChecked makes the check run once per deploy, not once per node.
	modulesChecked sync.Once
)

// checkModules warns when a kernel module RBFS needs is missing. It does not
// load them: no kind changes the host's kernel. Without them RBFS still
// boots, so the deploy goes on.
func checkModules() {
	var missing []string

	for _, m := range mplsModules {
		ok, err := moduleLoaded(m)
		if err != nil {
			// The same for every module, e.g. /proc/modules unreadable.
			log.Warnf("cRBFS: could not check the kernel modules %s: %v",
				strings.Join(mplsModules, ", "), err)

			return
		}

		if !ok {
			missing = append(missing, m)
		}
	}

	if len(missing) > 0 {
		log.Warnf("cRBFS: kernel modules %s are not loaded, MPLS and L3VPN traffic will not work; "+
			"load them with: sudo modprobe -a %s",
			strings.Join(missing, ", "), strings.Join(missing, " "))
	}
}
