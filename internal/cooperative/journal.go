//go:build linux || (windows && amd64)

package cooperative

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

const isolatedSchema = "wkeep.cooperative.journal.v1"
const isolatedJournalLimit = 64 * 1024

type isolatedRecord struct {
	Schema   string
	Anchor   boundary
	Requests map[string]intent
	Work     map[string]string
	Children map[string]binding
}

func safeIsolatedName(name string) bool {
	return len(name) > 5 && name[:5] == "work-" && validLogical.MatchString(name[5:])
}

// The isolated record is on one stable held file. Only append complete,
// bounded, canonical snapshots within the common native fence. A corrupt
// tail never means absent. Each record is tied to the installed cooperative root IDs.
func (m *isolatedBegin) readIsolated() (isolatedRecord, error) {
	if !m.held {
		return isolatedRecord{}, os.ErrPermission
	}
	b, e := io.ReadAll(io.NewSectionReader(m.ledger.file, 0, isolatedJournalLimit+1))
	if e != nil {
		return isolatedRecord{}, e
	}
	if len(b) == 0 || len(b) > isolatedJournalLimit || b[len(b)-1] != '\n' {
		return isolatedRecord{}, os.ErrInvalid
	}
	var current isolatedRecord
	for _, line := range bytes.Split(b[:len(b)-1], []byte{'\n'}) {
		var next isolatedRecord
		if e = json.Unmarshal(line, &next); e != nil {
			return isolatedRecord{}, e
		}
		rendered, e := json.Marshal(next)
		if e != nil || !bytes.Equal(line, rendered) || !m.validRecord(next) {
			return isolatedRecord{}, os.ErrInvalid
		}
		if current.Requests == nil {
			if len(next.Requests) != 0 || len(next.Children) != 0 {
				return isolatedRecord{}, os.ErrInvalid
			}
		} else {
			for k, v := range current.Requests {
				if next.Requests[k] != v {
					return isolatedRecord{}, os.ErrInvalid
				}
			}
			for k, v := range current.Children {
				if next.Children[k] != v {
					return isolatedRecord{}, os.ErrInvalid
				}
			}
			reservations := len(next.Requests) - len(current.Requests)
			bindings := len(next.Children) - len(current.Children)
			if !(reservations == 1 && bindings == 0 || reservations == 0 && bindings == 1) {
				return isolatedRecord{}, os.ErrInvalid
			}
		}
		current = next
	}
	return current, nil
}
func (m *isolatedBegin) validRecord(s isolatedRecord) bool {
	if s.Schema != isolatedSchema || s.Anchor != m.authority || s.Requests == nil || s.Work == nil || s.Children == nil ||
		len(s.Requests) != len(s.Work) {
		return false
	}
	children := map[objectID]bool{}
	for id, in := range s.Requests {
		r := in.Request
		if in.Boundary != s.Anchor || r.Mode != begin || r.Scope != s.Anchor.Scope ||
			r.RequestID != id || !validLogical.MatchString(id) || !validLogical.MatchString(r.WorkID) ||
			s.Work[r.WorkID] != id {
			return false
		}
	}
	for id, b := range s.Children {
		in, ok := s.Requests[id]
		if !ok || b.Intent != in || !validChildID(s.Anchor, b.Child) ||
			b.Child == m.control.id || b.Child == m.marker.id || children[b.Child] {
			return false
		}
		children[b.Child] = true
	}
	return true
}
func (m *isolatedBegin) appendIsolated(s isolatedRecord) error {
	if !m.held || !m.check() || !m.validRecord(s) {
		return os.ErrPermission
	}
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	end, e := m.ledger.file.Seek(0, io.SeekEnd)
	if e != nil {
		return e
	}
	if end < 0 || end > isolatedJournalLimit-int64(len(b)+1) {
		return os.ErrInvalid
	}
	b = append(b, '\n')
	n, e := m.ledger.file.Write(b)
	if e != nil {
		return e
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return m.ledger.file.Sync()
}
func (m *isolatedBegin) readCommittedHistory(id string) (history, existence, error) {
	s, e := m.readIsolated()
	if e != nil {
		return history{}, unknown, e
	}
	in, ok := s.Requests[id]
	if !ok {
		return history{}, absent, nil
	}
	return history{Intent: in, Bound: s.Children[id]}, present, nil
}
func (m *isolatedBegin) reserveAndCommit(in intent) (reservation, error) {
	if in.Boundary != m.authority || in.Request.Mode != begin {
		return reservationUnknown, os.ErrPermission
	}
	s, e := m.readIsolated()
	if e != nil {
		return reservationUnknown, e
	}
	id := in.Request.RequestID
	if old, ok := s.Requests[id]; ok {
		if old == in {
			return replay, nil
		}
		return conflicting, nil
	}
	if _, ok := s.Work[in.Request.WorkID]; ok {
		return conflicting, nil
	}
	s.Requests[id] = in
	s.Work[in.Request.WorkID] = id
	if e = m.appendIsolated(s); e != nil {
		return reservationUnknown, e
	}
	return fresh, nil
}
func (m *isolatedBegin) readCommittedReservation(id string) (intent, error) {
	h, p, e := m.readCommittedHistory(id)
	if e != nil || p != present {
		return intent{}, os.ErrInvalid
	}
	return h.Intent, nil
}
func (m *isolatedBegin) bindAndCommit(b binding) error {
	s, e := m.readIsolated()
	if e != nil {
		return e
	}
	id := b.Intent.Request.RequestID
	if s.Requests[id] != b.Intent {
		return os.ErrInvalid
	}
	if _, ok := s.Children[id]; ok {
		return os.ErrPermission
	}
	s.Children[id] = b
	return m.appendIsolated(s)
}
func (m *isolatedBegin) readCommittedBinding(id string) (binding, error) {
	h, p, e := m.readCommittedHistory(id)
	if e != nil || p != present || h.Bound == (binding{}) {
		return binding{}, os.ErrInvalid
	}
	return h.Bound, nil
}
