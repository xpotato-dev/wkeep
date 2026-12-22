# Wkeep Go preview

Wkeep inspects local workspaces without changing them. Use it to see what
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
