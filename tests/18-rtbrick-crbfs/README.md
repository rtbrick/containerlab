# Tests for the `rtbrick_crbfs` kind

Run all commands from the root of the repository. For testing containerlab in
general, see [Testing Containerlab](../../docs/manual/dev/test.md).

## One-time setup

`tests/rf-run.sh` needs `uv`. This downloads it to `bin/`:

```bash
make install-uv
```

## Build containerlab and run all five suites

```bash
make build
export PATH=$PWD/bin:$PATH
CRBFS_IMAGE=dkr.rtbrick.net:5000/rbfs-r2cp-virtual-containerlab:DO-3313 \
CLAB_BIN=$PWD/bin/containerlab \
./tests/rf-run.sh docker tests/18-rtbrick-crbfs
```

- `CRBFS_IMAGE` selects the image under test. Without it, the topologies use the
  `development` tag. The kind needs an image whose `clab-startup-config.sh` reads
  `/var/config/clab/` and has `--reload`. As of 2026-12-22 `development` in the
  registry is older than that, and the `DO-3313` tag isn't in the registry: it has
  to be built or loaded on the machine that runs the tests.
- `CLAB_BIN` selects the containerlab binary. Without it, the installed
  `containerlab` is tested instead of your build.

To run one suite, give its file (with the `PATH` from above):

```bash
CRBFS_IMAGE=dkr.rtbrick.net:5000/rbfs-r2cp-virtual-containerlab:DO-3313 \
CLAB_BIN=$PWD/bin/containerlab \
./tests/rf-run.sh docker tests/18-rtbrick-crbfs/02-links.robot
```

The reports are written to `tests/out/`.
