// Copyright 2026 RtBrick, Inc.
// Licensed under the BSD 3-Clause License.
// SPDX-License-Identifier: BSD-3-Clause

package rtbrick_crbfs

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/google/go-cmp/cmp"

	clabnodes "github.com/srl-labs/containerlab/nodes"
	clabtypes "github.com/srl-labs/containerlab/types"
)

// fakeHost points the host lookups at test values: the host's name, and an
// API key directory that exists only when withAuth is set. It returns that
// directory.
func fakeHost(t *testing.T, withAuth bool) string {
	t.Helper()

	oldHostname, oldAuthDir := hostHostname, hostAuthDir
	t.Cleanup(func() { hostHostname, hostAuthDir = oldHostname, oldAuthDir })

	hostHostname = func() (string, error) { return "labhost", nil }
	hostAuthDir = t.TempDir() + "/auth"
	if withAuth {
		if err := os.Mkdir(hostAuthDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return hostAuthDir
}

// captureLog collects the log output of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	return &buf
}

func node(longName string) *clabtypes.NodeConfig {
	return &clabtypes.NodeConfig{
		ShortName:   "r1",
		LongName:    longName,
		Credentials: clabtypes.NodeCredentials{Username: "supervisor", Password: "secret"},
	}
}

func TestInit(t *testing.T) {
	longName := "clab-" + strings.Repeat("x", 60) + "-r1"

	tests := map[string]struct {
		withAuth bool
		cfg      func(auth string) *clabtypes.NodeConfig
		want     func(auth string) *clabtypes.NodeConfig
		warning  string
	}{
		"defaults": {
			cfg: func(string) *clabtypes.NodeConfig { return node("clab-lab-r1") },
			want: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Hostname = "clab-lab-r1"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}

				return c
			},
		},
		"topology values win": {
			withAuth: true,
			cfg: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Hostname = "r1"
				c.Image = "crbfs:test"
				c.CgroupnsMode = "host"
				c.Tmpfs = map[string]string{"/tmp": "size=64m"}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "other", "RBFS_PASSWORD": "fromenv"}
				c.Binds = []string{"/my/auth:/var/rtbrick/auth"}

				return c
			},
			want: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Hostname = "r1"
				c.Image = "crbfs:test"
				c.CgroupnsMode = "host"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": "size=64m"}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "other", "RBFS_PASSWORD": "fromenv"}
				c.Binds = []string{"/my/auth:/var/rtbrick/auth"}

				return c
			},
		},
		"host API key directory bound read-only": {
			withAuth: true,
			cfg:      func(string) *clabtypes.NodeConfig { return node("clab-lab-r1") },
			want: func(auth string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Hostname = "clab-lab-r1"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}
				c.Binds = []string{auth + ":/var/rtbrick/auth:ro"}

				return c
			},
		},
		"too long container name falls back to the node name": {
			cfg: func(string) *clabtypes.NodeConfig { return node(longName) },
			want: func(string) *clabtypes.NodeConfig {
				c := node(longName)
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}

				return c
			},
			warning: "hostname r1",
		},
		"username other than supervisor warns": {
			cfg: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Credentials.Username = "admin"

				return c
			},
			want: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Credentials.Username = "admin"
				c.Hostname = "clab-lab-r1"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}

				return c
			},
			warning: `username "admin" is not applied`,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			auth := fakeHost(t, tt.withAuth)
			logs := captureLog(t)

			n := new(crbfs)
			if err := n.Init(tt.cfg(auth)); err != nil {
				t.Fatal(err)
			}

			if d := cmp.Diff(tt.want(auth), n.Cfg); d != "" {
				t.Errorf("config mismatch (-want +got):\n%s", d)
			}
			if tt.warning == "" && logs.Len() > 0 {
				t.Errorf("unexpected log output: %s", logs)
			}
			if tt.warning != "" && !strings.Contains(logs.String(), tt.warning) {
				t.Errorf("log output %q does not contain %q", logs, tt.warning)
			}
		})
	}
}

func TestRegister(t *testing.T) {
	r := clabnodes.NewNodeRegistry()
	Register(r)

	for _, kind := range []string{"rtbrick_crbfs", "crbfs"} {
		e := r.Kind(kind)
		if e == nil {
			t.Fatalf("kind %s not registered", kind)
		}
		if u, p := e.GetCredentials().GetUsername(), e.GetCredentials().GetPassword(); u != "supervisor" ||
			p != "supervisor" {
			t.Errorf("kind %s: credentials %s/%s, want supervisor/supervisor", kind, u, p)
		}
		if !e.PrivilegedByDefault() {
			t.Errorf("kind %s is not privileged by default", kind)
		}
	}
}
