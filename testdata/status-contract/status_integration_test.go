//go:build wkeep_begin_contract && wkeep_isolated_begin && wkeep_begin_e2e_fixture && (linux || (windows && amd64))

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/xpotato-dev/wkeep/workstatus"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"wkeep-start-contract-fixture/startcontract"
)

func TestScopedWorkReadChild(t *testing.T) {
	var a []string
	for i, v := range os.Args {
		if v == "--" {
			a = os.Args[i+1:]
			break
		}
	}
	if len(a) == 0 {
		t.Skip("explicit disposable child only")
	}
	if !workQuery(a) {
		t.Fatal("read only")
	}
	root, done := e2eInheritedRoot()
	start := configuredBeginStartup()
	if root != nil {
		start.permittedWorkID = "e2ework"
		start.workRead = func(w string) (workstatus.Result, error) { return startcontract.WorkStatusFromInheritedRoot(root, w) }
	}
	c := runWithBegin(a, nil, platformWriter{os.Stdout}, platformWriter{os.Stderr}, start)
	done()
	os.Exit(c)
}
func readScoped(t *testing.T, root *os.File, dir, w string, want int) workReadOutput {
	t.Helper()
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestScopedWorkReadChild$", "--", "status", "--work-id", w, "--json")
	cmd.Env = []string{}
	cmd.Dir = dir
	e2eDeliverRoot(cmd, root)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	e = cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || errb.Len() != 0 {
		t.Fatalf("read rc=%v stdout=%q stderr=%q", e, &out, &errb)
	}
	var r workReadOutput
	if e = json.Unmarshal(out.Bytes(), &r); e != nil {
		t.Fatal(e)
	}
	if r.Schema != workstatus.Schema || r.Command != "status" || r.Mutated || r.ApplyAvailable || r.ExecutionPermitted || !r.Preserve {
		t.Fatalf("scope widened: %+v", r)
	}
	if bytes.Contains(out.Bytes(), []byte("e2eonce")) || bytes.Contains(out.Bytes(), []byte(dir)) {
		t.Fatal("private contract leaked")
	}
	return r
}
func TestScopedStatusAroundActualIsolatedRegistration(t *testing.T) {
	dir, h := startcontract.E2EProvisionBeginFixture(t)
	cwd := t.TempDir()
	before, id0 := e2eLedger(t, dir)
	e2eJournalFacts(t, before, false)
	denied := readScoped(t, nil, cwd, "e2ework", 3)
	if denied.State != "unknown" || denied.WorkID != "" {
		t.Fatal(denied)
	}
	absent := readScoped(t, h, cwd, "e2ework", 0)
	if absent.State != "not-recorded" || absent.WorkID != "e2ework" || absent.Stage != "" {
		t.Fatal(absent)
	}
	again, id1 := e2eLedger(t, dir)
	if !bytes.Equal(before, again) || !os.SameFile(id0, id1) {
		t.Fatal("absent query wrote")
	}
	first := runE2EIsolationCLI(t, cwd, h, 0)
	if first.Status != "begun" || first.Replayed {
		t.Fatal(first)
	}
	records, id2 := e2eLedger(t, dir)
	e2eJournalFacts(t, records, true)
	result := readScoped(t, h, cwd, "e2ework", 0)
	if result.State != "recorded" || result.WorkID != first.WorkID || result.Stage != first.DurableStage || result.Stage != "bound-unresolved" {
		t.Fatal(result)
	}
	other := readScoped(t, h, cwd, "other", 3)
	if other.State != "unknown" || other.WorkID != "" {
		t.Fatal(other)
	}
	replay := runE2EIsolationCLI(t, cwd, h, 0)
	if !replay.Replayed || replay.Status != "recorded" {
		t.Fatal(replay)
	}
	after := readScoped(t, h, cwd, "e2ework", 0)
	if after != result {
		t.Fatal(after)
	}
	unchanged, id3 := e2eLedger(t, dir)
	if !bytes.Equal(unchanged, records) || !os.SameFile(id2, id3) {
		t.Fatal("lookup or cold replay changed original")
	}
	// Corruption of a disposable test-only tail cannot become an absent/unknown-id claim.
	jf, e := os.OpenFile(filepath.Join(dir, "control", "begin.journal"), os.O_WRONLY|os.O_APPEND, 0)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = jf.WriteString("partial"); e != nil {
		t.Fatal(e)
	}
	if e = jf.Close(); e != nil {
		t.Fatal(e)
	}
	damaged := readScoped(t, h, cwd, "e2ework", 3)
	if damaged.State != "unknown" || damaged.WorkID != "" {
		t.Fatal(damaged)
	}
	snap, _ := e2eLedger(t, dir)
	if !bytes.Equal(snap, append(append([]byte{}, records...), []byte("partial")...)) {
		t.Fatal("query repaired or recreated the ledger")
	}
}
