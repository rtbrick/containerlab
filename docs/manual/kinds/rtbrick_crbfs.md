---
search:
  boost: 4
kind_code_name: rtbrick_crbfs
kind_display_name: RtBrick cRBFS
---
# -{{ kind_display_name }}-

-{{ kind_display_name }}- is the containerized RtBrick Full Stack (RBFS), the RtBrick routing software for broadband network gateways and for access leaf and spine switches. -{{ kind_display_name }}- node is identified with the `-{{ kind_code_name }}-` kind in the [topology file](../topo-def-file.md); `crbfs` is accepted as a short alias.

## Getting -{{ kind_display_name }}- image

If the node has no `image` configured, the kind uses `artifacts.rtbrick.com/rtbrick-containerlabs/crbfs:latest`. The registry needs a login. Sign up at [artifacts.rtbrick.com](https://artifacts.rtbrick.com/gui/home), then log in and pull the image before the first deployment:

```bash
docker login artifacts.rtbrick.com
docker pull artifacts.rtbrick.com/rtbrick-containerlabs/crbfs:latest
```

Containerlab does not update an image that is already on the host. To get the latest one, run the `docker pull` command again.

## Host requirements

* Linux on x86_64 with Docker; cgroup v2 is recommended.
* The kernel modules `mpls_router`, `mpls_iptunnel`, `mpls_gso` and `vrf` for MPLS and L3VPN traffic. Without them the nodes start, but this traffic does not work, and the deployment shows a warning naming the missing modules. Load them on the host before the deployment:

```bash
sudo modprobe -a mpls_router mpls_iptunnel mpls_gso vrf
```

## Managing -{{ kind_display_name }}- nodes

A node is ready when its state is `healthy`, which means that RBFS is running and the startup configuration is applied. The default credentials are `supervisor:supervisor`.

/// tab | CLI
Log in with SSH and start the RBFS CLI with `cli`:

```bash
ssh supervisor@clab-<lab-name>-<node-name>
cli
```

The CLI starts in operation mode. To change the configuration, switch to config mode and commit:

```
switch-mode config
set interface hostif-0/0/1 description uplink
commit
```

The containerlab VS Code extension may log in as `admin`, which does not exist on the node. Set the user in the VS Code settings (JSON):

```json
"containerlab.node.sshUserMapping": {
  "rtbrick_crbfs": "supervisor",
  "crbfs": "supervisor"
}
```

///

/// tab | Web GUI
The web GUI is available on port 8443, from the lab host at `https://clab-<lab-name>-<node-name>:8443`. It uses a self-signed certificate.

To reach it from a remote browser, publish the port with a different host port per node:

```yaml
    rbfs1:
      kind: rtbrick_crbfs
      ports:
        - 8443:8443
```

///

/// tab | Shell
```bash
docker exec -it clab-<lab-name>-<node-name> bash
```

///

### Password

The password of the user `supervisor` is taken from the node's [credentials](../nodes.md#credentials):

```yaml
    rbfs1:
      kind: rtbrick_crbfs
      credentials:
        password: my-password
```

The variable `RBFS_PASSWORD` in the node's `env` takes precedence. The username cannot be changed: another username in the credentials gives a warning and is not applied.

## Interface naming

* `eth0` - management interface connected to the containerlab management network
* `eth1` and up - data ports

RBFS has its own names for the ports: `ethN` is `hostif-0/0/N` in the RBFS CLI and in the configuration.

| Topology file and Linux | RBFS           |
| ----------------------- | -------------- |
| `eth1`                  | `hostif-0/0/1` |
| `eth2`                  | `hostif-0/0/2` |

Any other name in the topology file fails the deployment.

```yaml
  links:
    - endpoints: ["rbfs1:eth1", "rbfs2:eth1"]
```

## Features and options

### Default configuration

Without a startup configuration, a node starts with every linked port ready to use, so only addresses and protocols are left to configure. The default configuration:

* creates the interface `hostif-0/0/N` for each linked port `ethN` and binds it to that Linux interface (`host-if`);
* sets the element name to the container name;
* enables the web GUI;
* enables `load-last-config`, so that committed changes are kept when the node is restarted with `containerlab restart`.

It is rendered from [this template](https://github.com/srl-labs/containerlab/blob/main/nodes/rtbrick_crbfs/rtbrick_crbfs.cfg.tmpl).

### Startup configuration

The [`startup-config`](../nodes.md#startup-config) property sets the path to a file with RBFS CLI `set` commands. The file name decides how it is used:

| File name                                         | Effect                                                                      |
| ------------------------------------------------- | --------------------------------------------------------------------------- |
| contains `.partial`, for example `r1.partial.cfg` | The lines are added to the default configuration. No `commit` is needed.    |
| any other, for example `r1.cfg`                   | The file replaces the default configuration completely. End it with `commit`. |

A partial configuration is enough for most labs:

```yaml
topology:
  nodes:
    rbfs1:
      kind: rtbrick_crbfs
      startup-config: rbfs1.partial.cfg
```

```
set interface hostif-0/0/1 unit 0 address ipv4 192.0.2.1/24
```

A full configuration also has to contain the `host-if` line of each port, otherwise the port is not usable:

```
set interface hostif-0/0/1 host-if eth1
```

Both kinds of files can contain [templates](../nodes.md#startup-config), for example `{{ .ShortName }}` for the node name.

If a line contains an error, nothing is committed and the node becomes `unhealthy`. It can take a few minutes until this state is shown. The reason is in the log of the service that applies the file:

```bash
docker exec clab-<lab-name>-<node-name> journalctl -u clab-startup-config
```

The configuration is written to `clab-<lab-name>/<node-name>/config/startup.cfg` when the node is deployed for the first time. As for other kinds, this file is kept, so changes to the startup-config file take effect only after `containerlab destroy --cleanup`, with `containerlab deploy --reconfigure`, or with [`enforce-startup-config`](../nodes.md#enforce-startup-config) set for the node.

With [`suppress-startup-config`](../nodes.md#suppress-startup-config), the node starts without any configuration, also without the default one.

### Saving the configuration

[`containerlab save`](../../cmd/save.md), and "Save Config" in the containerlab VS Code extension, write the running configuration of each node to `clab-<lab-name>/<node-name>/config/startup.cfg`:

```bash
containerlab save -t <topology-file>
```

If a node does not answer, for example because it is still starting, its file is kept as it was.

The next deployment starts with the saved configuration. To return to the configuration of the topology, deploy with `--reconfigure`. This overwrites the saved file, so copy it with the `--copy` option of the save command first if it is still needed.

### Reloading the configuration

To apply a changed configuration to a running node without restarting it, edit `clab-<lab-name>/<node-name>/config/startup.cfg` and reload it:

```bash
containerlab exec -t <topology-file> --label clab-node-name=<node-name> \
  --cmd 'clab-startup-config.sh --reload'
```

The file replaces the running configuration, so lines removed from the file are removed from the node as well. If the file contains an error or the commit fails, the running configuration stays as it was and the command prints the error. The links stay up during the reload.

### Hostname

The hostname is the container name, `clab-<lab-name>-<node-name>`, unless the node has a `hostname` configured. RBFS derives the MAC addresses of the data ports from it, so nodes with the same name in different labs get different addresses. A container name with more than 64 characters is too long for a hostname; the node name is used instead, with a warning.

### API keys

If the host has the directory `/var/rtbrick/auth`, it is mounted read-only into every node, so that the nodes and RtBrick management software on the host share the same keys. Otherwise each node creates its own.

## Lab examples

* [Two RtBrick cRBFS nodes](../../lab-examples/crbfs01.md) - two nodes connected back to back.

## Contact

The kind is maintained by RtBrick.
