# Build the Linux x86-64 server

Build from a reviewed Git checkout with Go 1.27.4, Python 3.11+ and Git on PATH. The Go modules include their dependencies. The manager uses the Node.js and Python runtimes installed on the Linux host. See [Linux operations](linux.md) for first launch and configuration.

## Build the shared console

With Node.js 24 and npm installed, run `npm ci --ignore-scripts` and `npm run build` in the desktop directory. Both package scripts use the same renderer. The Linux package includes its own authenticated browser bridge and a separate player page.

## Cross-build from Windows

Run in PowerShell at the repository root. Place Go and temporary caches on a writable development volume. Use the scripts in this checkout and build both binaries from the same source revision.

~~~powershell
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$env:GOAMD64 = 'v1'
$env:CGO_ENABLED = '0'
New-Item -ItemType Directory -Force build/linux/bin | Out-Null
go -C engine build -trimpath -buildvcs=false -mod=vendor -ldflags '-s -w -buildid=' -o ../build/linux/bin/Lolo .
if ($LASTEXITCODE) { throw 'Game engine build failed' }
go -C gateway build -trimpath -buildvcs=false -mod=vendor -ldflags '-s -w -buildid=' -o ../build/linux/bin/overfield-server ./cmd/overfield-server
if ($LASTEXITCODE) { throw 'Session gateway build failed' }
python -I -B -X utf8 scripts/package-linux.py --out build/linux/dist
~~~

## Build from Linux

~~~sh
set -eu
export GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0
mkdir -p build/linux/bin
go -C engine build -trimpath -buildvcs=false -mod=vendor -ldflags '-s -w -buildid=' -o ../build/linux/bin/Lolo .
go -C gateway build -trimpath -buildvcs=false -mod=vendor -ldflags '-s -w -buildid=' -o ../build/linux/bin/overfield-server ./cmd/overfield-server
python3 -I -B -X utf8 scripts/package-linux.py --out build/linux/dist
(cd build/linux/dist && sha256sum -c *.tar.gz.sha256)
~~~

The packager reads executables from `build/linux/bin` by default. Use `--bin` to specify another input folder. Each run needs a new output file name or directory. The tarball includes default game tables, the web manager, the player registration page, executable modes, a SHA-256 inventory, Go module sources and license notices. The companion checksum verifies file integrity. This command does not sign or publish a release.

## Test the archive

Extract it into a new writable directory on a Linux x86-64 test host. Use an unprivileged account with Node.js 24, Python 3.11+ with SQLite and util-linux flock. Run `./start.sh --init`, then `./start.sh --check`, then `./start.sh`. Protect any generated administrative credential. While the supervisor runs, a second invocation of any mode should exit with code 73. Always enter through `start.sh` so the same instance lock covers startup and maintenance. Stop the first process cleanly before moving or replacing its directory.

An optional systemd example, `journey-server.service`, expects a dedicated `journey` account and a writable installation in `/opt/journey-server`. First initialize under that same account. The unit sends termination to the manager first so the gateway can wait for the game to save. Increase the timeout for large worlds. Keep world data, state, credentials and backups private.
