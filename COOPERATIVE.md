# Cooperative local workspaces (private preview)

This explicit opt-in is for **one person on one PC**, for new local directories only. It neither installs a service nor requires administrator privileges, other accounts, keys or a Hub. It does not authorize command execution, deletion, cleanup or Runner work. This is *not* protection from another program running as the same OS user. Use the independently managed mode if you need that security boundary; the two formats and permissions are not interchangeable.

With a currently nonexistent absolute folder in an existing suitable private parent:

```
wkeep cooperative plan --root <absolute-new-folder> --json
wkeep cooperative init --root <absolute-new-folder> --json
wkeep cooperative register --work-id trial-1 --json
wkeep cooperative status --work-id trial-1 --json
```

Plan does not write anything. Init creates the new folder and one small selection directory under your OS user home, `.wkeep-cooperative-v1`. The latter binds the folder to a random installation identity, generation 1, its root/pool/journal/fence file identities and the local user. No ID needs to be typed again. It refuses existing roots **even if empty** and existing selections; if interrupted, it leaves partial data in place instead of retrying or repairing it. The commands never update an existing installation or select a new one implicitly. The default Wkeep commands are unchanged.

Each work ID may be registered once. The workspace directory is created exclusively under the chosen pool by that registration, not by an observer or by Hub. On a complete replay the same durable history is returned. A reservation alone is unresolved; it cannot create a second child on replay. An unrecorded pre-existing directory cannot be adopted. A bound record proves only the recorded history, not that a process is running or the child is currently present. If the selected root/epoch or protected identities differ, or a tail is incomplete, the result is unknown; do not start a replacement. `execution_permitted` and `apply_available` are always false; `hub_binding` is `unconfigured`. A real Hub identity, the Hub start authorization and a verified same-directory handoff are separate and not implemented here.

Windows x64 requires local NTFS; private access is applied only to *new* directories at creation. Linux requires a supported local filesystem and a parent owned by the current user without group/other write permissions. macOS and other untested platforms do not activate this path. This initial format uses bounded full checkpoints with a 64 KiB total ledger cap; it is for small trials, not a long-running pool. Capacity errors may leave an unresolved reservation, not permission to clean up or retry blindly. No power-loss/reboot durability for Windows directory metadata or volatile Linux filesystems is claimed.

The selected files are not confidential from your own OS account. The internal anchor detects common substitutions but cannot defeat same-user tampering with the receipt and the ledger together. A corrupt or incomplete setup must be preserved for manual inspection. Do not point this preview at a real Wkeep store, existing Runner directory or home/config directory.

For reviewers, build the normal executable. `python testdata/cooperative/accept.py <executable> [private-scratch-parent]` performs black-box checks against temporary, separated homes and roots only. Python is not part of the product. Native local registration reuses the prior Go coordinator, append-journal and Windows/Linux object/fence checks, without importing its synthetic launch hooks, test supervisor or inherited fixture authority. The single-record read projection is shared with the previous Go status implementation, but this result is explicitly cooperative, not independently vouched for.

### Separate optional Windows arithmetic handoff

This private paired preview supports an additional `status` read with
`--selection-sha256 <digest> --request-id <id> --observe-child --json` under a
normal non-elevated Windows x64 token. It proves the exact existing bound
child under the NTFS native fence without granting permission to start.
It retains the existing 64-bit NTFS journal identity and also obtains the
full native FileIdInfo from that same open Windows object. No old journal
record is widened or rewritten.

The independently built sibling `wkeep-cooperative-arithmetic.exe` is used
by the explicitly enabled Hub arithmetic pilot only. Build it from
`./cmd/cooperative-arithmetic` on Windows using the same fixed Go SDK.
It retains the original object and every directory in its path with
delete sharing denied. After the authenticated Hub Runner has obtained its
fresh one-shot start acknowledgement, the enclosing same-user Runner sends
one bounded arithmetic list. The fixed helper launches only itself in
child mode with a specifically inherited directory handle; the child checks
the full NTFS identity of that handle and its actual current directory.
It performs no shell commands, writes no workspace files, holds no
independent approval keys and offers no cleanup operation. Normal Wkeep
registration and status never run a process. The helper's same-account
pipe is correlation, not an independent security or permission boundary.
Generic process execution, adversarial same-SID tampering and power-loss
durability are outside this preview.
