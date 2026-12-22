package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeRepeatedObservationsFailClosed(t *testing.T) {
	const oid = "0123456789012345678901234567890123456789"
	for _, tt := range []struct {
		name, why                                       string
		detached, indexChanges, reachableChanges        bool
		finalRoot, secondIndexUnknown, secondRefUnknown bool
	}{
		{name: "stable-staged", finalRoot: true},
		{name: "stable-detached-named", detached: true, finalRoot: true},
		{name: "index-change", indexChanges: true, finalRoot: true, why: "index-changed"},
		{name: "index-unknown", secondIndexUnknown: true, finalRoot: true, why: "read-index"},
		{name: "refs-change", detached: true, reachableChanges: true, finalRoot: true, why: "named-refs-changed"},
		{name: "refs-unknown", detached: true, secondRefUnknown: true, finalRoot: true, why: "read-named-refs"},
		{name: "root-change", why: "worktree-root-changed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var indices, refs, heads, roots int
			got, m := collectWorktreeFacts(func(allowOne bool, args ...string) (int, string, bool) {
				switch args[0] {
				case "rev-parse":
					if args[1] == "--is-shallow-repository" {
						return 0, "false\n", true
					}
					heads++
					return 0, oid + "\n", true
				case "rev-list":
					return 0, "", true
				case "symbolic-ref":
					if tt.detached {
						return 1, "", allowOne
					}
					return 0, "refs/heads/main\n", true
				case "diff-index":
					indices++
					if indices == 2 && tt.secondIndexUnknown {
						return 0, "", false
					}
					if indices == 2 && tt.indexChanges {
						return 0, "", true
					}
					return 1, "", allowOne
				case "for-each-ref":
					refs++
					if refs == 2 && tt.secondRefUnknown {
						return 0, "", false
					}
					if refs == 2 && tt.reachableChanges {
						return 0, "", true
					}
					return 0, "reachable\n", true
				default:
					t.Fatalf("unexpected Git subcommand %q", args[0])
					return 0, "", false
				}
			}, func() bool { roots++; return tt.finalRoot })
			if m["preserve"] != true || indices != 2 {
				t.Fatalf("report=%#v index calls=%d", m, indices)
			}
			if tt.why != "" {
				if got || m["reason"] != tt.why || m["staged_changes"] != nil ||
					m["head_state"] != nil || m["detached_reachable_from_named_refs"] != nil {
					t.Fatalf("unsafe partial facts: %#v", m)
				}
				return
			}
			if !got || m["staged_changes"] != true || heads != 2 || roots != 1 {
				t.Fatalf("stable observed result %#v (head/root=%d/%d)", m, heads, roots)
			}
			if tt.detached && (m["head_state"] != "detached" || m["detached_reachable_from_named_refs"] != true || refs != 2) {
				t.Fatalf("detached facts %#v (refs=%d)", m, refs)
			}
		})
	}
}

func TestWorktreeNativeStagedThenDetachedCLI(t *testing.T) {
	root := t.TempDir()
	git := executablePath(root)
	if git == "" {
		t.Skip("approved fixture Git binary is absent")
	}
	testGit := func(args ...string) {
		t.Helper()
		flags := []string{"-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=Wkeep fixture", "-c", "user.email=wkeep-fixture@example.invalid", "-C", root}
		c := exec.Command(git, append(flags, args...)...)
		c.Dir = filepath.Dir(git)
		c.Env = gitInspectionEnvironment()
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatalf("local fixture git %s: %v %s", args[0], e, b)
		}
	}
	testGit("init", "--template=")
	f := filepath.Join(root, "synthetic.txt")
	if e := os.WriteFile(f, []byte("baseline\n"), 0600); e != nil {
		t.Fatal(e)
	}
	testGit("add", "--", "synthetic.txt")
	testGit("commit", "--no-verify", "-m", "fixture baseline")
	if e := os.WriteFile(f, []byte("staged only\n"), 0600); e != nil {
		t.Fatal(e)
	}
	testGit("add", "--", "synthetic.txt")
	check := func(head string, named any) {
		t.Helper()
		var out, stderr bytes.Buffer
		if rc := run([]string{"cleanup", "--inspect-worktree", root}, cannotRead{}, &out, &stderr); rc != 0 || stderr.Len() != 0 {
			t.Fatalf("exit=%d out=%s stderr=%s", rc, &out, &stderr)
		}
		var m map[string]any
		if e := json.Unmarshal(out.Bytes(), &m); e != nil {
			t.Fatal(e)
		}
		if m["head_state"] != head || m["staged_changes"] != true || m["detached_reachable_from_named_refs"] != named ||
			m["preserve"] != true || m["mutated"] != false || m["apply_available"] != false {
			t.Fatalf("unexpected fixture facts: %#v", m)
		}
		if b, e := os.ReadFile(f); e != nil || string(b) != "staged only\n" {
			t.Fatalf("fixture was not preserved: %v %q", e, b)
		}
	}
	check("attached", nil)
	testGit("checkout", "--detach", "HEAD")
	check("detached", true)
}

type beginShortWriter struct{}

func (beginShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

var _ io.Writer = beginShortWriter{}

func TestReceiptInterruptedReportsFailure(t *testing.T) {
	for _, w := range []io.Writer{beginShortWriter{}, platformWriter{beginShortWriter{}}} {
		if rc := beginCommand([]string{"begin", "--work-id", "fixture", "--request-id", "r1"}, w, nil); rc != 4 {
			t.Fatalf("accepted incomplete receipt through %T: %d", w, rc)
		}
	}
}

func TestBeginProviderPanicPreservesWithoutRetryOrDetails(t *testing.T) {
	calls := 0
	var out bytes.Buffer
	rc := beginCommand([]string{"begin", "--work-id", "fixture", "--request-id", "r1"}, &out, func(req beginIntent) (beginLauncherReply, error) {
		calls++
		panic(errors.New("do not disclose this fixture provider detail"))
	})
	if rc != 3 || calls != 1 || strings.Contains(out.String(), "fixture") || strings.Contains(out.String(), "disclose") {
		t.Fatalf("rc=%d calls=%d out=%q", rc, calls, out.String())
	}
	var r beginOutput
	if e := json.Unmarshal(out.Bytes(), &r); e != nil || r.Status != "hold" || r.Reason != "trusted-launcher-outcome-unverified" || !r.Preserve ||
		r.ApplyAvailable || r.ProcessStartVerified || r.ChildTreeQuiescence {
		t.Fatalf("out=%q err=%v", out.String(), e)
	}
}
