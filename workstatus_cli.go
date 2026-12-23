package main

import (
	"encoding/json"
	"github.com/xpotato-dev/wkeep/workstatus"
	"io"
)

// Supplied only by an approved host at startup, never by stdin, a path, argv,
// an environment variable or an existing global status capability.
type trustedWorkRead func(string) (workstatus.Result, error)
type workReadOutput struct {
	Schema             string `json:"schema"`
	Command            string `json:"command"`
	State              string `json:"state"`
	WorkID             string `json:"work_id,omitempty"`
	Stage              string `json:"durable_stage,omitempty"`
	Preserve           bool   `json:"preserve"`
	Mutated            bool   `json:"mutated"`
	ApplyAvailable     bool   `json:"apply_available"`
	ExecutionPermitted bool   `json:"execution_permitted"`
}

func workReadCommand(a []string, out io.Writer, permitted string, lookup trustedWorkRead) int {
	o := workReadOutput{Schema: workstatus.Schema, Command: "status", State: "unknown", Preserve: true}
	emit := func(code int) int {
		if e := json.NewEncoder(out).Encode(o); e != nil {
			return 4
		}
		return code
	}
	var work string
	if len(a) == 4 && a[1] == "--work-id" && a[3] == "--json" {
		work = a[2]
	}
	if len(a) == 4 && a[1] == "--json" && a[2] == "--work-id" {
		work = a[3]
	}
	if !workstatus.ValidID(work) {
		return emit(2)
	}
	if lookup == nil || work != permitted {
		return emit(3)
	}
	r, e := readOnce(lookup, work)
	if e != nil || r.WorkID != work {
		return emit(3)
	}
	switch r.Stage {
	case workstatus.Absent:
		o.State = "not-recorded"
	case workstatus.Reserved, workstatus.Bound:
		o.State = "recorded"
		o.Stage = r.Stage
	default:
		return emit(3)
	}
	o.WorkID = work
	return emit(0)
}
func readOnce(fn trustedWorkRead, w string) (res workstatus.Result, err error) {
	complete := false
	defer func() {
		if !complete {
			_ = recover()
			res = workstatus.Result{}
			err = workstatus.ErrUnknown
		}
	}()
	res, err = fn(w)
	complete = true
	return
}
func workQuery(a []string) bool {
	if len(a) == 0 || a[0] != "status" {
		return false
	}
	var id, j bool
	for _, s := range a[1:] {
		if s == "--work-id" {
			id = true
		}
		if s == "--json" {
			j = true
		}
	}
	return id && j
}
