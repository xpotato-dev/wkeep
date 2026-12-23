// Package workstatus projects ONE registration in a verified, held ledger.
// It never resolves a path, scans workspaces, starts a process or authorizes deletion.
package workstatus

import (
	"errors"
	"regexp"
)

const Schema = "workspace-lifecycle.work-observation.v1"
const (
	Absent   = "not-recorded"
	Reserved = "reserved-unresolved"
	Bound    = "bound-unresolved"
)

var logical = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,47}$")

func ValidID(s string) bool { return logical.MatchString(s) }

type Entry struct{ WorkID, RequestID, Stage string }

// View is for an independently authenticated manager only. Both lookups MUST
// use the same, already validated immutable snapshot under its read lease.
// Not found with nil error means a complete, valid snapshot proves absence.
// If the epoch changes, the snapshot is incomplete or a read fails, the
// manager MUST discard the result (including absence) and return an error.
type View interface {
	RequestForWork(string) (string, bool, error)
	EntryForRequest(string) (Entry, bool, error)
}

// Result describes durable history only, never current workspace identity,
// liveness, acceptability, a valid launch permit or a cleanup verdict.
type Result struct{ WorkID, Stage string }

var ErrUnknown = errors.New("work registration unavailable")

func Observe(v View, work string) (Result, error) {
	if v == nil || !ValidID(work) {
		return Result{}, ErrUnknown
	}
	req, ok, e := v.RequestForWork(work)
	if e != nil {
		return Result{}, ErrUnknown
	}
	if !ok {
		if req != "" {
			return Result{}, ErrUnknown
		}
		return Result{work, Absent}, nil
	}
	if !ValidID(req) {
		return Result{}, ErrUnknown
	}
	ent, found, e := v.EntryForRequest(req)
	if e != nil || !found || ent.WorkID != work || ent.RequestID != req || (ent.Stage != Reserved && ent.Stage != Bound) {
		return Result{}, ErrUnknown
	}
	return Result{work, ent.Stage}, nil
}
