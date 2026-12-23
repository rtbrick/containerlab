// Copyright 2026 RtBrick, Inc.
// Licensed under the BSD 3-Clause License.
// SPDX-License-Identifier: BSD-3-Clause

// Package rtbrick_crbfs implements the kind of cRBFS, RtBrick's RBFS in a
// container.
package rtbrick_crbfs

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/template"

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

	// The image applies <configDir>/startup.cfg, RBFS CLI set lines ending
	// with commit, on first boot and with --reload. The lab directory's
	// config directory is bound there: a directory, as editors replace a
	// file, and a file bind would keep showing the old one. Not /var/config
	// itself: RBFS keeps its own data there.
	configDir     = "/var/config/clab"
	configDirName = "config"
	configFile    = "startup.cfg"

	// maxHostnameLen is the Linux hostname limit (HOST_NAME_MAX).
	maxHostnameLen = 64

	generateable     = true
	generateIfFormat = "hostif-0-0-%d"
)

var (
	// cfgTemplate is the default config, see the file. Its output is
	// rendered once more by GenerateConfig, as the user's partial is in it.
	//go:embed rtbrick_crbfs.cfg.tmpl
	cfgTemplateText string
	cfgTemplate     = template.Must(template.New("rtbrick_crbfs.cfg.tmpl").Parse(cfgTemplateText))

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

	n.Cfg.ResStartupConfig = path.Join(n.Cfg.LabDir, configDirName, configFile)
	n.Cfg.Binds = append(n.Cfg.Binds, path.Dir(n.Cfg.ResStartupConfig)+":"+configDir+":ro")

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

	clabutils.CreateDirectory(path.Dir(n.Cfg.ResStartupConfig), clabconstants.PermissionsOpen)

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

// startupConfig is the user's full config as is, or else the default config
// with the user's partial config, if any, before its final commit. The
// partial is copied as is: the image drops commit lines and commits once, at
// the end.
func (n *crbfs) startupConfig() (string, error) {
	var partial string
	if n.Cfg.StartupConfig != "" {
		user, err := os.ReadFile(n.Cfg.StartupConfig)
		if err != nil {
			return "", err
		}
		if !clabutils.IsPartialConfigFile(n.Cfg.StartupConfig) {
			return string(user), nil
		}

		partial = string(user)
		// Without it, the last line would run into the commit.
		if partial != "" && !strings.HasSuffix(partial, "\n") {
			partial += "\n"
		}
	}

	return n.defaultConfig(partial)
}

// cfgData is what cfgTemplate renders.
type cfgData struct {
	// ElementName is the container name.
	ElementName string
	// Ports are the node's linked ports, in numeric order.
	Ports []cfgPort
	// Partial is the user's partial config, empty or ending with a newline.
	Partial string
}

// cfgPort is a linked port, by its RBFS and its Linux name.
type cfgPort struct {
	RBFS  string
	Linux string
}

// defaultConfig renders cfgTemplate for the node, with partial before the
// commit.
func (n *crbfs) defaultConfig(partial string) (string, error) {
	linux := make([]string, 0, len(n.Endpoints))
	for _, e := range n.Endpoints {
		linux = append(linux, e.GetIfaceName())
	}
	slices.SortFunc(linux, comparePorts)

	data := cfgData{ElementName: n.Cfg.LongName, Partial: partial}
	for _, l := range linux {
		data.Ports = append(data.Ports, cfgPort{RBFS: rbfsName(l), Linux: l})
	}

	var b strings.Builder
	if err := cfgTemplate.Execute(&b, data); err != nil {
		return "", fmt.Errorf("rendering the default config: %w", err)
	}

	return b.String(), nil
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
