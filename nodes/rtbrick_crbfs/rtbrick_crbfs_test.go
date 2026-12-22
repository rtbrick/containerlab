// Copyright 2026 RtBrick, Inc.
// Licensed under the BSD 3-Clause License.
// SPDX-License-Identifier: BSD-3-Clause

package rtbrick_crbfs

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/google/go-cmp/cmp"
	"go.uber.org/mock/gomock"

	clabexec "github.com/srl-labs/containerlab/exec"
	clablinks "github.com/srl-labs/containerlab/links"
	clabmocksmockruntime "github.com/srl-labs/containerlab/mocks/mockruntime"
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
		LabDir:      "/lab/r1",
		Credentials: clabtypes.NodeCredentials{Username: "supervisor", Password: "secret"},
	}
}

// configBind binds the config directory of node() into the container. A
// directory, not the file: editors replace a file, and a file bind would keep
// showing the old one.
const configBind = "/lab/r1/config:/var/config/clab:ro"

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
				c.ResStartupConfig = "/lab/r1/config/startup.cfg"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}
				c.Binds = []string{configBind}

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
				c.ResStartupConfig = "/lab/r1/config/startup.cfg"
				c.Image = "crbfs:test"
				c.CgroupnsMode = "host"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": "size=64m"}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "other", "RBFS_PASSWORD": "fromenv"}
				c.Binds = []string{"/my/auth:/var/rtbrick/auth", configBind}

				return c
			},
		},
		"host API key directory bound read-only": {
			withAuth: true,
			cfg:      func(string) *clabtypes.NodeConfig { return node("clab-lab-r1") },
			want: func(auth string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.Hostname = "clab-lab-r1"
				c.ResStartupConfig = "/lab/r1/config/startup.cfg"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}
				c.Binds = []string{configBind, auth + ":/var/rtbrick/auth:ro"}

				return c
			},
		},
		"too long container name falls back to the node name": {
			cfg: func(string) *clabtypes.NodeConfig { return node(longName) },
			want: func(string) *clabtypes.NodeConfig {
				c := node(longName)
				c.ResStartupConfig = "/lab/r1/config/startup.cfg"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}
				c.Binds = []string{configBind}

				return c
			},
			warning: "hostname r1",
		},
		"suppressed startup config: the empty directory is bound": {
			cfg: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.SuppressStartupConfig = true

				return c
			},
			want: func(string) *clabtypes.NodeConfig {
				c := node("clab-lab-r1")
				c.SuppressStartupConfig = true
				c.Hostname = "clab-lab-r1"
				c.ResStartupConfig = "/lab/r1/config/startup.cfg"
				c.Binds = []string{configBind}
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}

				return c
			},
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
				c.ResStartupConfig = "/lab/r1/config/startup.cfg"
				c.Image = DefaultImage
				c.CgroupnsMode = "private"
				c.Tmpfs = map[string]string{"/run": "", "/run/lock": "", "/tmp": ""}
				c.Env = map[string]string{"HOST_OS_HOSTNAME": "labhost", "RBFS_PASSWORD": "secret"}
				c.Binds = []string{configBind}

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

// linked returns an initialised node with endpoints of the given names.
func linked(t *testing.T, names ...string) (*crbfs, error) {
	t.Helper()
	fakeHost(t, false)

	n := new(crbfs)
	if err := n.Init(node("clab-lab-r1")); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		ep := &clablinks.EndpointVeth{EndpointGeneric: clablinks.EndpointGeneric{IfaceName: name}}
		if err := n.AddEndpoint(ep); err != nil {
			return n, err
		}
	}

	return n, n.CheckInterfaceName()
}

func TestInterfaces(t *testing.T) {
	tests := map[string]struct {
		names       []string
		wantNames   []string
		wantAliases []string
		wantErr     string
	}{
		"RBFS names map to Linux names": {
			names:       []string{"hostif-0/0/0", "hostif-0/1/12"},
			wantNames:   []string{"hostif-0-0-0", "hostif-0-1-12"},
			wantAliases: []string{"hostif-0/0/0", "hostif-0/1/12"},
		},
		"Linux names are kept": {
			names:       []string{"hostif-0-0-1"},
			wantNames:   []string{"hostif-0-0-1"},
			wantAliases: []string{""},
		},
		"other names are rejected": {
			names:   []string{"eth1"},
			wantErr: `"eth1"`,
		},
		"eth0 is rejected": {
			names:   []string{"eth0"},
			wantErr: "hostif-X/Y/Z",
		},
		"incomplete names are rejected": {
			names:   []string{"hostif-0/0"},
			wantErr: "hostif-X-Y-Z",
		},
		"the same port in both forms is rejected": {
			names:   []string{"hostif-0/0/0", "hostif-0-0-0"},
			wantErr: "overlapping",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			n, err := linked(t, tt.names...)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %v, want one containing %s", err, tt.wantErr)
				}

				return
			}
			if err != nil {
				t.Fatal(err)
			}

			var names, aliases []string
			for _, ep := range n.Endpoints {
				names = append(names, ep.GetIfaceName())
				aliases = append(aliases, ep.GetIfaceAlias())
			}
			if d := cmp.Diff(tt.wantNames, names); d != "" {
				t.Errorf("names (-want +got):\n%s", d)
			}
			if d := cmp.Diff(tt.wantAliases, aliases); d != "" {
				t.Errorf("aliases (-want +got):\n%s", d)
			}
		})
	}
}

func TestDefaultStartupConfig(t *testing.T) {
	header := "set system load-last-config true\n" +
		"set system host element-name clab-lab-r1\n" +
		"set system web-gui admin-state enable\n"

	tests := map[string]struct {
		names    []string
		suppress bool
		want     string
	}{
		"no links": {
			want: header + "commit\n",
		},
		"ports in numeric order, in RBFS names with their Linux interface": {
			names: []string{"hostif-0/0/10", "hostif-0-0-2", "hostif-0/1/0"},
			want: header +
				"set interface hostif-0/0/2\n" +
				"set interface hostif-0/0/2 host-if hostif-0-0-2\n" +
				"set interface hostif-0/0/10\n" +
				"set interface hostif-0/0/10 host-if hostif-0-0-10\n" +
				"set interface hostif-0/1/0\n" +
				"set interface hostif-0/1/0 host-if hostif-0-1-0\n" +
				"commit\n",
		},
		"suppressed": {
			names:    []string{"hostif-0/0/0"},
			suppress: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			n, err := linked(t, tt.names...)
			if err != nil {
				t.Fatal(err)
			}
			n.Cfg.LabDir = t.TempDir() + "/r1"
			n.Cfg.ResStartupConfig = n.Cfg.LabDir + "/config/startup.cfg"
			n.Cfg.SuppressStartupConfig = tt.suppress

			if err := n.PreDeploy(context.Background(), &clabnodes.PreDeployParams{}); err != nil {
				t.Fatal(err)
			}

			got, err := os.ReadFile(n.Cfg.ResStartupConfig)
			if tt.suppress {
				if !os.IsNotExist(err) {
					t.Fatalf("suppressed config written: %v", err)
				}

				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(tt.want, string(got)); d != "" {
				t.Errorf("startup config (-want +got):\n%s", d)
			}
		})
	}
}

func TestUserStartupConfig(t *testing.T) {
	defaults := "set system load-last-config true\n" +
		"set system host element-name clab-lab-r1\n" +
		"set system web-gui admin-state enable\n" +
		"set interface hostif-0/0/0\n" +
		"set interface hostif-0/0/0 host-if hostif-0-0-0\n"
	address := "set interface hostif-0/0/0 unit 0 address ipv4 192.0.2.1/24"

	tests := map[string]struct {
		file     string
		content  string
		existing string
		enforce  bool
		want     string
	}{
		"partial config is added before the final commit": {
			file:    "r1.partial.cfg",
			content: address,
			want:    defaults + address + "\ncommit\n",
		},
		"a partial config is copied as is, commit lines too": {
			// The image drops commit lines and commits once, at the end.
			file:    "r1.partial.cfg",
			content: address + "\ncommit\n",
			want:    defaults + address + "\ncommit\ncommit\n",
		},
		"full config replaces the default": {
			file:    "r1.cfg",
			content: "set system host element-name mine\ncommit\n",
			want:    "set system host element-name mine\ncommit\n",
		},
		"templates and topology variables are rendered": {
			file:    "r1.partial.cfg",
			content: "set interface hostif-0/0/0 description {{ .ShortName }}\n",
			want:    defaults + "set interface hostif-0/0/0 description r1\ncommit\n",
		},
		"existing config in the lab directory is kept": {
			file:     "r1.cfg",
			content:  "set system host element-name new\ncommit\n",
			existing: "set system host element-name saved\ncommit\n",
			want:     "set system host element-name saved\ncommit\n",
		},
		"enforce replaces an existing config": {
			file:     "r1.cfg",
			content:  "set system host element-name new\ncommit\n",
			existing: "set system host element-name saved\ncommit\n",
			enforce:  true,
			want:     "set system host element-name new\ncommit\n",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			n, err := linked(t, "hostif-0/0/0")
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			n.Cfg.LabDir = dir + "/r1"
			n.Cfg.ResStartupConfig = n.Cfg.LabDir + "/config/startup.cfg"
			n.Cfg.StartupConfig = dir + "/" + tt.file
			n.Cfg.EnforceStartupConfig = tt.enforce
			if err := os.WriteFile(n.Cfg.StartupConfig, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if tt.existing != "" {
				if err := os.MkdirAll(n.Cfg.LabDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(n.Cfg.LabDir+"/config", 0o755); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(n.Cfg.ResStartupConfig, []byte(tt.existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			if err := n.PreDeploy(context.Background(), &clabnodes.PreDeployParams{}); err != nil {
				t.Fatal(err)
			}

			got, err := os.ReadFile(n.Cfg.ResStartupConfig)
			if err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(tt.want, string(got)); d != "" {
				t.Errorf("startup config (-want +got):\n%s", d)
			}
		})
	}
}

func TestSaveConfig(t *testing.T) {
	running := "## Last commit : 2026-12-22T14:15:54+0000 by supervisor\r\n" +
		"set system \r\n" +
		"set system load-last-config true\r\n" +
		"set interface hostif-0/0/0 description saved\r\n"
	old := "set system host element-name old\ncommit\n"

	tests := map[string]struct {
		stdout  string
		rc      int
		want    string
		wantErr string
	}{
		"running config is saved as set lines and a commit": {
			stdout: running,
			want: "set system\n" +
				"set system load-last-config true\n" +
				"set interface hostif-0/0/0 description saved\n" +
				"commit\n",
		},
		"a failing CLI keeps the saved file": {
			stdout:  running,
			rc:      1,
			want:    old,
			wantErr: "exit code 1",
		},
		"no set lines keeps the saved file": {
			stdout:  "cli: not ready\n",
			want:    old,
			wantErr: "no configuration",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fakeHost(t, false)

			cfg := node("clab-lab-r1")
			cfg.LabDir = t.TempDir()

			n := new(crbfs)
			if err := n.Init(cfg); err != nil {
				t.Fatal(err)
			}

			if err := os.MkdirAll(cfg.LabDir+"/config", 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(n.Cfg.ResStartupConfig, []byte(old), 0o644); err != nil {
				t.Fatal(err)
			}

			rt := clabmocksmockruntime.NewMockContainerRuntime(gomock.NewController(t))
			n.WithRuntime(rt)
			rt.EXPECT().Exec(gomock.Any(), "clab-lab-r1", gomock.Any()).DoAndReturn(
				func(_ context.Context, _ string, cmd *clabexec.ExecCmd) (*clabexec.ExecResult, error) {
					want := []string{
						"runuser", "-u", "supervisor", "--",
						"env", "-C", "/home/supervisor",
						"HOME=/home/supervisor", "USER=supervisor",
						"SSH_SESSION_ID=containerlab-save",
						"cli", "-n", "-1", "show", "config", "set",
					}
					if diff := cmp.Diff(want, cmd.GetCmd()); diff != "" {
						t.Errorf("command (-want +got):\n%s", diff)
					}

					res := clabexec.NewExecResult(cmd)
					res.SetStdOut([]byte(tc.stdout))
					res.SetReturnCode(tc.rc)

					return res, nil
				})

			result, err := n.SaveConfig(context.Background())

			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %v, want it to contain %q", err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}

				if result == nil || result.ConfigPath != n.Cfg.ResStartupConfig {
					t.Errorf("result = %+v, want the path %s", result, n.Cfg.ResStartupConfig)
				}
			}

			got, err := os.ReadFile(n.Cfg.ResStartupConfig)
			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(tc.want, string(got)); diff != "" {
				t.Errorf("saved file (-want +got):\n%s", diff)
			}
		})
	}
}

func TestKernelModules(t *testing.T) {
	all := []string{"mpls_router", "mpls_iptunnel", "mpls_gso", "vrf"}

	tests := map[string]struct {
		missing  []string
		checkErr error
		want     []string // in the warning; none when empty
	}{
		"all loaded: no warning": {},
		"missing modules are named with the command": {
			missing: []string{"mpls_gso", "vrf"},
			want: []string{
				"mpls_gso, vrf", "MPLS and L3VPN traffic will not work",
				"sudo modprobe -a mpls_gso vrf",
			},
		},
		"a failing check warns": {
			checkErr: os.ErrPermission,
			want:     []string{"could not check", "permission denied"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var checked []string

			old := moduleLoaded
			t.Cleanup(func() { moduleLoaded, modulesChecked = old, sync.Once{} })

			modulesChecked = sync.Once{}
			moduleLoaded = func(m string) (bool, error) {
				checked = append(checked, m)

				return !slices.Contains(tc.missing, m), tc.checkErr
			}

			out := captureLog(t)

			for range 2 { // a second node does not warn again
				fakeHost(t, false)

				cfg := node("clab-lab-r1")
				cfg.LabDir = t.TempDir()

				n := new(crbfs)
				if err := n.Init(cfg); err != nil {
					t.Fatal(err)
				}

				if err := n.PreDeploy(context.Background(), &clabnodes.PreDeployParams{}); err != nil {
					t.Fatalf("PreDeploy: %v", err)
				}
			}

			if tc.checkErr == nil {
				if diff := cmp.Diff(all, checked); diff != "" {
					t.Errorf("checked modules (-want +got):\n%s", diff)
				}
			}

			got := out.String()
			if len(tc.want) == 0 && strings.Contains(got, "WARN") {
				t.Errorf("unexpected warning: %s", got)
			}

			for _, w := range tc.want {
				if strings.Count(got, w) != 1 {
					t.Errorf("want %q once in the log, got:\n%s", w, got)
				}
			}
		})
	}
}
