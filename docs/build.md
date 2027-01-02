# Build on Windows x64

Use Go 1.27.4, Node.js 24 with its built-in SQLite module, Python 3.11 or later for packaging, and Visual Studio C++ Build Tools with a Windows SDK. The managed runtime uses WebView2. The vendored Go modules allow both services to build offline. Set `GOCACHE`, `GOMODCACHE`, `GOTMPDIR`, `TEMP` and the npm cache to a writable development volume with adequate space.

```powershell
New-Item -Type Directory -Force build | Out-Null
$env:CGO_ENABLED = '0'
Push-Location engine
go build -trimpath -buildvcs=false -mod=vendor -ldflags "-s -w -buildid=" -o ../build/Lolo.exe .
Pop-Location
Push-Location gateway
go build -trimpath -buildvcs=false -mod=vendor -ldflags "-s -w" -o ../build/overfield-server.exe ./cmd/overfield-server
Pop-Location
Push-Location desktop
npm ci --ignore-scripts
npm run build
Pop-Location
```

Build the WebView2 host using the **Windows GUI host** workflow, or use its pinned SDK/header preparation steps and run `desktop/native/build.ps1 -Product server` on Windows. This creates `build/native/DesktopHost.server.exe`. The workflow validates the WebView2 SDK and JSON header digests before compiling.

For packaging, supply a redistributable Node x64 executable and an embeddable Python runtime with sqlite3, protobuf and cramjam. Their licenses must accompany them. The corresponding runtime files in the published server release can be reused to rebuild the same version. These directories contain only the redistributables.

```powershell
py -3.14 scripts/package.py --engine build/Lolo.exe --gateway build/overfield-server.exe --host build/native/DesktopHost.server.exe --node <runtime/node.exe> --python <resources/dependencies/tools/python> --renderer desktop/rendered --out build/distribution
```

For a fork, set its repository and Ed25519 public key in `desktop/server-update.json` before packaging, then sign the completed package using `node scripts/sign-release.mjs <package.zip> <private-key-file>`. Store the signing key outside the checkout. The installed manager verifies the signature, repository, product role, version and archive digest before staging an upgrade.

Engine and gateway sources are in separate Go modules. Game configuration tables and first-launch defaults are under `defaults`. The instance database and signing material are generated when the manager starts.


The 1.2.5 package retains the ordinary vendor helpers required for an offline rebuild and excludes Go test files and fixture directories. For a byte comparison with 1.2.4, build each executable from the corresponding source archive shipped beside it. The release archives omit tests, including the vendor helper files github.com/gin-gonic/gin/test_helpers.go and modernc.org/mathutil/test_deps.go. The repository retains the test suite for development. To reproduce the bundled UI, use the pinned desktop dependencies and build a standalone copy of desktop/ui alongside capturelib outside the desktop package scope, with a relative base URL.
