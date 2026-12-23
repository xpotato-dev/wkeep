# Reproducing the previews

Wkeep's inspection commands and its explicitly enabled cooperative mode are separate build references.
They require no Python runtime, administrator access, second computer, or management service for the
ordinary same-user preview. The cooperative mode does not confer independently authorized execution
or cleanup rights. See [README](README.md) and [cooperative limits](COOPERATIVE.md).

[SOURCE-BUILDS.json](SOURCE-BUILDS.json) records six retained artifacts and their actual byte
digests. They are references for release maintainers, not a list of available official downloads.
No release, signature, or exact rebuild of these existing bytes is claimed by this documentation.
An end user need not manually enter these hashes to use the source CLI. Do not infer a package's
identity solely from `wkeep --version`: both inspection and cooperative source lines use
`0.1.0-stage.3`.

| Variant | Build source | Target | Entry |
| --- | --- | --- | --- |
| Inspection | `974f26cbc769ef99349aa311ff60567ecb8a975a` | Linux/Windows amd64 | `.` |
| Cooperative CLI (Linux) | `7050c931a328eb647f26462d6c47152e14862571` | Linux amd64 | `.` |
| Cooperative CLI (Windows) | `e868b0cf0f82755d8728bd7be36a143ba4384f78` | Windows amd64 | `.` |
| Fixed arithmetic helper | `e868b0cf0f82755d8728bd7be36a143ba4384f78` | Windows amd64 | `./cmd/cooperative-arithmetic` |
| Fixed Git helper | `7050c931a328eb647f26462d6c47152e14862571` | Windows amd64 | `./cmd/cooperative-git` |

The cooperative pair rooted at `7050c931` retains the Windows CLI and arithmetic helper from
`e868b0cf` byte-for-byte; the added Git helper comes from `7050c931`. Do not replace the two
retained Windows files with a new build and claim the old hashes. The helpers accept only their
fixed, separately authorized recipes through the compatible caller. They are not general
command runners and are not installed or used by default.

## Release-build inputs

Use a clean checkout of the exact full build source above (not the revision containing this
documentation), the same source archive line endings and the official Go **1.26.8** toolchain.
The module itself declares Go 1.22.0. No external Go modules are needed. These reference artifacts
target amd64 GOAMD64=v1, CGO disabled, with no additional build tags. Native macOS operation and
other architectures are outside this reference set; a cross-build alone does not establish support.

From a POSIX shell on the build machine, with an official Go 1.26.8 installation already selected,
create an empty output directory outside the source checkout. Choose the row's checkout, OS, entry,
and file name; do not use the same output directory for different variants. Example for inspection
on Linux:

```sh
set -eu
export GOTOOLCHAIN=local GOENV=off
test "$(go version | cut -d ' ' -f 3)" = go1.26.8
test "$(git rev-parse HEAD)" = 974f26cbc769ef99349aa311ff60567ecb8a975a
test -z "$(git status --porcelain)"
OUT="$(mktemp -d)"
GOTOOLCHAIN=local GOENV=off GOWORK=off GOOS=linux GOARCH=amd64 GOAMD64=v1 \
  CGO_ENABLED=0 GOPROXY=off GOSUMDB=off GOTELEMETRY=off \
  go build -mod=readonly -trimpath -buildvcs=false -o "$OUT/wkeep" .
go version -m "$OUT/wkeep"
sha256sum "$OUT/wkeep"
```

For the inspection Windows artifact, use the same command with `GOOS=windows` and output
`"$OUT/wkeep.exe"`. These two inspection commands correspond to the existing release-build metadata.

For the cooperative Linux CLI, the retained recorded build used the selected `7050c931` source,
Go 1.26.8 Linux amd64, CGO=0, GOTOOLCHAIN=local, GOPROXY=off, GOSUMDB=off,
GOTELEMETRY=off, GOENV=off, GOFLAGS=-p=2 and:

```sh
go build -trimpath -buildvcs=false -o "$OUT/wkeep" .
```

For the cooperative Windows artifacts, take each exact build source and entry from the table;
the documented preview command is `go build -trimpath -buildvcs=false`, under Go 1.26.8 with
CGO=0 and the target settings above. For example, in PowerShell, use a clean checkout of the exact
Git helper revision and an empty output directory outside the checkout:

```powershell
$env:GOTOOLCHAIN = "local"
$env:GOENV = "off"
if ((go version) -notmatch '^go version go1\.26\.8 ' -or $LASTEXITCODE -ne 0) { throw "Wrong Go SDK" }
if ((git rev-parse HEAD) -ne "7050c931a328eb647f26462d6c47152e14862571" -or $LASTEXITCODE -ne 0) { throw "Wrong source" }
if (git status --porcelain) { throw "Checkout is not clean" }
if ($LASTEXITCODE -ne 0) { throw "Could not check checkout" }
$out = Join-Path ([System.IO.Path]::GetTempPath()) ([System.Guid]::NewGuid())
New-Item -ItemType Directory -ErrorAction Stop $out | Out-Null
$env:GOWORK = "off"
$env:GOPROXY = "off"
$env:GOSUMDB = "off"
$env:GOTELEMETRY = "off"
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:GOAMD64 = "v1"
go build -trimpath -buildvcs=false -o (Join-Path $out "wkeep-cooperative-git.exe") ./cmd/cooperative-git
if ($LASTEXITCODE -ne 0) { throw "Build failed" }
go version -m (Join-Path $out "wkeep-cooperative-git.exe")
Get-FileHash -Algorithm SHA256 (Join-Path $out "wkeep-cooperative-git.exe")
```

Run this in a disposable build shell. The prior Windows receipts identify these selected
source versions and the actual retained bytes; the full original compiler invocations have
not been preserved. The embedded Go build information independently confirms toolchain,
entry point, OS, architecture, CGO=0 and trimpath. It does not establish all build-time settings
or byte reproducibility. Record all build settings and compare the entire new binary against
the expected size and SHA-256 before reusing a reference. If it differs, do not relabel the old
artifact: retain the original, record a new variant/revision and obtain compatible-package
review and native acceptance before any release.

These commands reproduce build inputs, not a release or installation. Include the repository
[Apache-2.0 license](LICENSE), the license and patent notices of the official Go runtime used,
and a manifest tying the artifact to its source, OS, architecture, entry, toolchain and SHA-256.
An official release needs its own release identity and accepted provenance.
