# Tests for the `rtbrick_crbfs` kind

Run all commands from the root of the repository. For testing containerlab in
general, see [Testing Containerlab](../../docs/manual/dev/test.md).

CI does not run these suites, because the image needs a login. Run them by hand
with the image on the host; without it, all tests are skipped:

```bash
docker login artifacts.rtbrick.com
docker pull artifacts.rtbrick.com/rtbrick-containerlabs/crbfs:latest
```

## One-time setup

`tests/rf-run.sh` needs `uv`. This downloads it to `bin/`:

```bash
make install-uv
```

## Build containerlab and run all five suites

```bash
make build
export PATH=$PWD/bin:$PATH
CLAB_BIN=$PWD/bin/containerlab \
./tests/rf-run.sh docker tests/18-rtbrick-crbfs
```

- `CRBFS_IMAGE` selects another image to test, for example a local build:
  `CRBFS_IMAGE=crbfs:my-build`.
  Without it, the topologies use the kind's default,
  `artifacts.rtbrick.com/rtbrick-containerlabs/crbfs:latest`. The kind needs an
  image whose `clab-startup-config.sh` reads `/var/config/clab/` and has
  `--reload`.
- `CLAB_BIN` selects the containerlab binary. Without it, the installed
  `containerlab` is tested instead of your build.

To run one suite, give its file (with the `PATH` from above):

```bash
CLAB_BIN=$PWD/bin/containerlab \
./tests/rf-run.sh docker tests/18-rtbrick-crbfs/02-links.robot
```

The reports are written to `tests/out/`.
