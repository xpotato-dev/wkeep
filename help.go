package main

var help = map[string]string{
	"": "usage: wkeep [-h] [--version]\n             {install-plan,doctor,uninstall-plan,status,legacy-import-plan,cleanup}\n             ...\n\npositional arguments:\n  {install-plan,doctor,uninstall-plan,status,legacy-import-plan,cleanup}\n    install-plan        describe one-time opt-in for a single new managed root\n    doctor              list missing enablement prerequisites without\n                        enrollment\n    uninstall-plan      plan disarming future authority without deleting\n                        evidence\n    status              report inspection capability\n    legacy-import-plan  report a legacy path, never enroll or scan it\n    cleanup             headless dry-run; apply is disabled in this package\n\noptions:\n  -h, --help            show this help message and exit\n  --version             show program's version number and exit\n",
	"install-plan": "usage: wkeep install-plan [-h] --root ROOT --scope SCOPE\n                          [--state-root STATE_ROOT]\n\noptions:\n  -h, --help            show this help message and exit\n  --root ROOT\n  --scope SCOPE\n  --state-root STATE_ROOT\n                        absolute separate root for protected authority state\n",
	"doctor": "usage: wkeep doctor [-h]\n\noptions:\n  -h, --help  show this help message and exit\n",
	"uninstall-plan": "usage: wkeep uninstall-plan [-h]\n\noptions:\n  -h, --help  show this help message and exit\n",
	"status": "usage: wkeep status [-h] [--config {-}] [--json]\n\noptions:\n  -h, --help    show this help message and exit\n  --config {-}\n  --json        use JSON (also the default)\n",
	"legacy-import-plan": "usage: wkeep legacy-import-plan [-h] --root ROOT\n\noptions:\n  -h, --help   show this help message and exit\n  --root ROOT\n",
	"cleanup": "usage: wkeep cleanup [-h] [--config {-} | --inspect-worktree ABSOLUTE_PATH]\n                     [--apply]\n\noptions:\n  -h, --help            show this help message and exit\n  --config {-}\n  --inspect-worktree ABSOLUTE_PATH\n                        read staged and HEAD facts for one explicit Git\n                        worktree; always preserve\n  --apply\n",
}
