// Copyright 2026 RtBrick, Inc.
// Licensed under the BSD 3-Clause License.
// SPDX-License-Identifier: BSD-3-Clause

// Package rtbrick_crbfs implements the kind of cRBFS, RtBrick's RBFS in a
// container.
package rtbrick_crbfs

import (
	"os"

	"github.com/charmbracelet/log"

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

	// maxHostnameLen is the Linux hostname limit (HOST_NAME_MAX).
	maxHostnameLen = 64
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
)

// Register registers the node in the NodeRegistry.
func Register(r *clabnodes.NodeRegistry) {
	nrea := clabnodes.NewNodeRegistryEntryAttributes(defaultCredentials, nil, nil)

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
