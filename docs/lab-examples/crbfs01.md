# Two RtBrick cRBFS nodes

|                               |                                                                       |
| ----------------------------- | --------------------------------------------------------------------- |
| **Description**               | Two RtBrick cRBFS nodes connected back to back                        |
| **Components**                | [RtBrick cRBFS](../manual/kinds/rtbrick_crbfs.md)                     |
| **Resource requirements**[^1] | :fontawesome-solid-microchip: 2 <br/>:fontawesome-solid-memory: 2 GB  |
| **Topology file**             | [crbfs01.clab.yml][topofile]                                          |
| **Name**                      | crbfs01                                                               |

## Description

The lab consists of two cRBFS nodes, connected through their port `eth1`, which is `hostif-0/0/1` in RBFS.

-{{ clab_topology(file="lab-examples/crbfs01/crbfs01.clab.yml", title="Two cRBFS nodes connected back to back", height=240) }}-

Each node has a small [partial startup configuration](../manual/kinds/rtbrick_crbfs.md#startup-configuration), which adds an IPv4 and an IPv6 address to the default configuration:

| Node    | IPv4           | IPv6               |
| ------- | -------------- | ------------------ |
| `rbfs1` | `192.0.2.1/24` | `2001:db8::1/64`   |
| `rbfs2` | `192.0.2.2/24` | `2001:db8::2/64`   |

## Use cases

Wait until both nodes are `healthy`, then log in to the first one with the password `supervisor` and start the RBFS CLI:

```bash
ssh supervisor@clab-crbfs01-rbfs1
cli
```

Check the state of the port and ping the other node:

```
show interface summary
ping 192.0.2.2 count 3
ping 2001:db8::2 count 3
```

The lab is a starting point for your own tests: add protocols in the CLI, and keep the result with [`containerlab save`](../manual/kinds/rtbrick_crbfs.md#saving-the-configuration).

[topofile]: https://github.com/srl-labs/containerlab/tree/main/lab-examples/crbfs01/crbfs01.clab.yml

[^1]: Resource requirements are provisional. Consult with the installation guides for additional information.
