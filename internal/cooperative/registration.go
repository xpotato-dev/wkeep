//go:build linux || (windows && amd64)

package cooperative

import (
	"github.com/xpotato-dev/wkeep/workstatus"
	"regexp"
)

type mode string

const (
	begin mode = "begin"
)

type objectID struct{ Volume, Low, High uint64 }
type principal struct{ Family, Namespace, ID string }

// Local current-user scope, not evidence of independent management.
type boundary struct {
	Principal                principal
	Scope                    string
	Generation               uint64
	Root, Pool, Ledger, Lock objectID
}
type request struct {
	Scope, WorkID, RequestID string
	Mode                     mode
}
type intent struct {
	Boundary boundary
	Request  request
}
type binding struct {
	Intent intent
	Child  objectID
}
type durableStage string

const (
	stageReserved durableStage = "reserved-unresolved"
	stageBound    durableStage = "bound-unresolved"
)

// A cold, atomic snapshot for one request. Bindings other than the zero
// value must form one contiguous chain rooted in the exact reserved intent.
type history struct {
	Intent intent
	Bound  binding
}
type receipt struct {
	Status               string
	Reason               string
	WorkID               string       `json:"work_id,omitempty"`
	DurableStage         durableStage `json:"durable_stage,omitempty"`
	Replayed             bool         `json:"replayed"`
	Retention            string       `json:"retention_state"`
	ApplyAvailable       bool         `json:"apply_available"`
	ProcessStartVerified bool         `json:"process_start_verified"`
	ChildTreeQuiescence  bool         `json:"child_tree_quiescence_verified"`
}
type existence int

const (
	unknown existence = iota
	absent
	present
)

type reservation int

const (
	reservationUnknown reservation = iota
	fresh
	replay
	conflicting
)

var validLogical = struct{ MatchString func(string) bool }{workstatus.ValidID}
var validScope = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
var validPeerPart = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,96}$`)

func validObject(id objectID) bool { return id.Volume != 0 && (id.Low != 0 || id.High != 0) }
func (p boundary) valid() bool {
	if p.Generation == 0 || !validScope.MatchString(p.Scope) ||
		!(p.Principal.Family == "windows" || p.Principal.Family == "linux") ||
		!validPeerPart.MatchString(p.Principal.Namespace) || !validPeerPart.MatchString(p.Principal.ID) {
		return false
	}
	seen := map[objectID]bool{}
	for _, x := range []objectID{p.Root, p.Pool, p.Ledger, p.Lock} {
		if !validObject(x) || x.Volume != p.Pool.Volume || seen[x] {
			return false
		}
		seen[x] = true
	}
	return true
}

// No arbitrary path or command is accepted. The only derivable name is
// work-<validated-work-id>. Future arguments stay with the authorized launcher.
func targetName(w string) string { return "work-" + w }

// Narrow typed registration against one local ledger, held object identities and a common native fence.
type ledgerManager interface {
	withFence(func(held) receipt) (receipt, error)
}
type held interface {
	observeBoundary() (boundary, error)
	// Authenticated, no-write lookup through this same held authority. Zero
	// history plus explicit absent is the only result that permits reservation.
	readCommittedHistory(requestID string) (history, existence, error)
	observeTarget(name string) (existence, error)
	reserveAndCommit(intent) (reservation, error)
	readCommittedReservation(requestID string) (intent, error) // cold protected read
	createExclusive(name string) (child, error)                // new held object; never adopt existing
	bindAndCommit(binding) error                               // atomically reject reuse of a held child by a different claim
	readCommittedBinding(requestID string) (binding, error)    // cold protected read
}
type child interface {
	identity() (objectID, error) // same held object, current containment must be validated
	close()
}

func hold(reason string) receipt {
	return receipt{Status: "hold", Reason: reason, Retention: "unresolved"}
}

func validChildID(p boundary, id objectID) bool {
	return validObject(id) && id.Volume == p.Pool.Volume &&
		id != p.Root && id != p.Pool && id != p.Ledger && id != p.Lock
}

// This is deliberately not a status decision about the workspace path,
// process, or cleanup. It only classifies a valid exact durable history.
func classifyHistory(h history, in intent) (durableStage, bool) {
	if h.Intent != in {
		return "", false
	}
	zero := binding{}
	if h.Bound == zero {
		return stageReserved, true
	}
	if h.Bound.Intent != in || !validChildID(in.Boundary, h.Bound.Child) {
		return "", false
	}
	return stageBound, true
}

func coordinate(m ledgerManager, expected boundary, r request) receipt {
	if m == nil || !expected.valid() {
		return hold("cooperative-manager-unavailable")
	}
	if !validLogical.MatchString(r.WorkID) || !validLogical.MatchString(r.RequestID) ||
		!validScope.MatchString(r.Scope) || r.Scope != expected.Scope ||
		r.Mode != begin {
		return hold("invalid-start-request")
	}
	result, err := m.withFence(func(l held) receipt {
		if l == nil {
			return hold("exclusive-fence-unavailable")
		}
		check := func() bool { p, e := l.observeBoundary(); return e == nil && p == expected }
		if !check() {
			return hold("held-identity-or-owner-mismatch")
		}
		in := intent{Boundary: expected, Request: r}
		recordedHistory, found, e := l.readCommittedHistory(r.RequestID)
		if e != nil || (found != absent && found != present) ||
			(found == absent && recordedHistory != (history{})) {
			return hold("request-history-unverified")
		}
		if !check() {
			return hold("held-identity-or-owner-mismatch")
		}
		if found == present {
			if recordedHistory.Intent != in {
				return hold("conflicting-reservation")
			}
			stage, ok := classifyHistory(recordedHistory, in)
			if !ok {
				return hold("request-history-unverified")
			}
			return receipt{Status: "recorded", Reason: "durable-history-only", WorkID: r.WorkID,
				DurableStage: stage, Replayed: true, Retention: "unresolved"}
		}
		target := targetName(r.WorkID)
		state, e := l.observeTarget(target)
		if e != nil {
			return hold("target-unverified")
		}
		if state == present {
			return hold("target-exists-no-adoption")
		}
		if state != absent {
			return hold("target-unverified")
		}
		if !check() {
			return hold("held-identity-or-owner-mismatch")
		}
		got, e := l.reserveAndCommit(in)
		if e != nil || got == reservationUnknown {
			return hold("reservation-outcome-unknown")
		}
		// Replay after an explicitly absent read under the same fence is
		// inconsistent. It must not silently authorize allocation here.
		if got == replay {
			return hold("reservation-outcome-unknown")
		}
		if got != fresh {
			return hold("conflicting-reservation")
		}
		recorded, e := l.readCommittedReservation(r.RequestID)
		if e != nil || recorded != in || !check() {
			return hold("reservation-not-reproved")
		}
		c, e := l.createExclusive(target)
		// An uncertain post-Mkdir return can carry a real handle. Release the
		// local reference on every outcome, never remove or adopt its object.
		if c != nil {
			defer c.close()
		}
		if e != nil || c == nil {
			return hold("exclusive-allocation-unconfirmed")
		}
		id, e := c.identity()
		if e != nil || !validChildID(expected, id) || !check() {
			return hold("new-child-identity-unverified")
		}
		b := binding{Intent: in, Child: id}
		if e = l.bindAndCommit(b); e != nil {
			return hold("binding-outcome-unknown")
		}
		bound, e := l.readCommittedBinding(r.RequestID)
		current, childErr := c.identity()
		if e != nil || bound != b || childErr != nil || current != id || !check() {
			return hold("binding-not-reproved")
		}
		return receipt{Status: "begun", Reason: "allocated-unresolved", WorkID: r.WorkID,
			DurableStage: stageBound, Retention: "unresolved"}
	})
	if err != nil || result.Status == "" {
		return hold("exclusive-fence-unavailable")
	}
	return result
}
