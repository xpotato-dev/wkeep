package main

import (
	"bytes"
	"encoding/json"
	"github.com/xpotato-dev/wkeep/workstatus"
	"testing"
)

func TestScopedCLIContract(t *testing.T) {
	for _, c := range []struct {
		name  string
		in    []string
		f     trustedWorkRead
		rc    int
		state string
	}{
		{"default", []string{"status", "--json", "--work-id", "one"}, nil, 3, "unknown"},
		{"bad", []string{"status", "--work-id", "../one", "--json"}, nil, 2, "unknown"},
		{"no path injection", []string{"status", "--work-id", "one", "--json", "--config", "-"}, nil, 2, "unknown"},
		{"wrong correlation", []string{"status", "--work-id", "one", "--json"}, func(string) (workstatus.Result, error) {
			return workstatus.Result{WorkID: "two", Stage: workstatus.Absent}, nil
		}, 3, "unknown"},
		{"bad stage", []string{"status", "--work-id", "one", "--json"}, func(w string) (workstatus.Result, error) { return workstatus.Result{WorkID: w, Stage: "deleted"}, nil }, 3, "unknown"},
		{"provider stopped", []string{"status", "--work-id", "one", "--json"}, func(string) (workstatus.Result, error) { panic("fixture") }, 3, "unknown"},
		{"committed reservation", []string{"status", "--work-id", "one", "--json"}, func(w string) (workstatus.Result, error) {
			return workstatus.Result{WorkID: w, Stage: workstatus.Reserved}, nil
		}, 0, "recorded"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out, err bytes.Buffer
			rc := runWithBegin(c.in, cannotRead{}, &out, &err, beginStartup{workRead: c.f, permittedWorkID: "one"})
			if rc != c.rc || err.Len() != 0 {
				t.Fatal(rc, out.String(), err.String())
			}
			var r workReadOutput
			if e := json.Unmarshal(out.Bytes(), &r); e != nil || r.State != c.state || r.Mutated || r.ApplyAvailable || r.ExecutionPermitted || !r.Preserve {
				t.Fatal(r, e)
			}
			if rc != 0 && (r.Stage != "" || r.WorkID != "") {
				t.Fatal("unknown leaked claims")
			}
		})
	}
}
