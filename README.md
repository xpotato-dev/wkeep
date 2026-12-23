# Wkeep Go preview

By default Wkeep inspects local workspaces without changing them. Use it to see what
the inspection mode can report before deciding what to keep. For a Git
worktree you name explicitly, it can report staged changes and HEAD state,
but it always advises keeping the worktree.

## Try the source preview

The standard build was tested on x86-64 Windows and Linux. Native macOS
behavior has not been verified. The module declares Go 1.22.0; the native
checks used Go 1.26.8. The executable does not require Python or a management
service. Git is needed only for an explicit worktree inspection.

Build from the directory containing `go.mod`. This is a source preview, not an
installer or a packaged release.

Linux:

```sh
go build -trimpath -buildvcs=false -o ./wkeep .
./wkeep status --json
./wkeep cleanup
```

Windows (PowerShell):

```powershell
go build -trimpath -buildvcs=false -o .\wkeep.exe .
.\wkeep.exe status --json
.\wkeep.exe cleanup
```

`status` reports inspection capability, not workspace enrollment. `cleanup`
without arguments reports `dry-run-only`; it does not search for files to
delete. Both report `apply_available: false` and `mutated: false`.

## Inspection and limits

- `cleanup --inspect-worktree` takes the absolute path of one local Git
  worktree. If Git or the observations are unavailable, Wkeep blocks the
  inspection and still advises keeping the worktree.
- `status --config -` and `cleanup --config -` check the syntax of a JSON
  candidate read from standard input. They do not verify permissions or
  install any configuration.
- `doctor`, `install-plan`, `uninstall-plan`, and `legacy-import-plan` report
  diagnostics or plans. They do not register or scan existing workspaces.
- The standard build does not recognize `begin` or `run`.
  `cleanup --apply` refuses to delete anything.

The separate `wkeep_begin_contract` build tag enables only the `begin`
request parser. This source has no trusted launcher wired in: a valid request
returns `hold` with reason `trusted-launcher-unconfigured`. It does not record
the request, create a directory, or start a process. The tag does not enable
`run` or deletion.

Run `wkeep --help` for command arguments. See [LICENSE](LICENSE) for the
license text.

## Read the registration history for one work ID

`wkeep status --work-id ID --json` is a separate, read-only query. The existing
`wkeep status --json` still reports inspection capability, not an enrollment.
A manager bound to this Wkeep process must already have authenticated the caller
and scoped its read capability to the selected ledger and permitted work ID. No
file path, environment variable or JSON input supplies that authority. The stock
CLI has no manager installed: its answer is `unknown` (exit 3), never “absent”.

Only a successful lookup under the same verified scope can report
`not-recorded`, or `recorded` with `reserved-unresolved` or `bound-unresolved`.
A bound record describes prior registration. It does not establish that a path
still exists, that a process started or stopped, or that cleanup is safe. The
query never changes the ledger and has no execution or cleanup authority.

Optional preview: [cooperative local workspaces](COOPERATIVE.md) (single-user registration/inspection; no execution or cleanup authority).

The source revisions, build variants and checksums for the retained preview
artifacts are documented in [Reproducing the previews](REPRODUCING.md) and
[SOURCE-BUILDS.json](SOURCE-BUILDS.json). The inspection and cooperative
artifacts are not interchangeable, even when their CLI version strings match.
These are unreleased reference artifacts, not published downloads.
