//go:build linux || (windows && amd64)

package cooperative

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/xpotato-dev/wkeep/workstatus"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const format = "wkeep.cooperative.selection.v1"
const markerPrefix = "wkeep cooperative local v1\n"

type selected struct {
	Schema string
	Root   string
	Anchor boundary
}
type observedChild struct {
	Volume       string `json:"device"`
	Inode        string `json:"inode"`
	VolumeSerial string `json:"volume_serial,omitempty"`
	FileID       string `json:"file_id,omitempty"`
}
type output struct {
	Child              *observedChild `json:"observed_child,omitempty"`
	Schema             string         `json:"schema"`
	State              string         `json:"state"`
	WorkID             string         `json:"work_id,omitempty"`
	Stage              string         `json:"durable_stage,omitempty"`
	Replayed           bool           `json:"replayed,omitempty"`
	Preserve           bool           `json:"preserve"`
	HubBinding         string         `json:"hub_binding"`
	ExecutionPermitted bool           `json:"execution_permitted"`
	ApplyAvailable     bool           `json:"apply_available"`
}

func markerScope(f *os.File) string {
	b, e := io.ReadAll(io.NewSectionReader(f, 0, 128))
	if e != nil || !bytes.HasPrefix(b, []byte(markerPrefix)) || len(b) != len(markerPrefix)+33 || b[len(b)-1] != '\n' {
		return ""
	}
	s := string(b[len(markerPrefix) : len(b)-1])
	valid, e := hex.DecodeString(s)
	if e != nil || hex.EncodeToString(valid) != s {
		return ""
	}
	return s
}
func writeNew(p *os.File, n string, b []byte) error {
	f, e := fileAt(p, n, true)
	if e != nil {
		return e
	}
	if len(b) > 0 {
		var k int
		k, e = f.Write(b)
		if e == nil && k != len(b) {
			e = io.ErrShortWrite
		}
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return syncDir(p)
}
func makeSelection(loc, path string) error {
	if filepath.Clean(path) != path || !filepath.IsAbs(path) || !disjoint(loc, path) {
		return os.ErrInvalid
	}
	if e := probeNew(loc); e != nil {
		return e
	}
	if e := probeNew(path); e != nil {
		return e
	}
	var salt [16]byte
	if _, e := rand.Read(salt[:]); e != nil {
		return e
	}
	// Reserve the unique per-user selection. Interruption leaves the partial
	// setup intact. Never retry with an empty ledger or erase a preceding one.
	ctrl, e := rootDir(loc, true)
	if e != nil {
		return e
	}
	defer ctrl.Close()
	rt, e := rootDir(path, true)
	if e != nil {
		return e
	}
	defer rt.Close()
	d, e := subdir(rt, "control")
	if e != nil {
		return e
	}
	defer d.Close()
	p, e := subdir(rt, "pool")
	if e != nil {
		return e
	}
	p.Close()
	for _, n := range []string{"begin.journal", "begin.fence"} {
		if e = writeNew(d, n, nil); e != nil {
			return e
		}
	}
	if e = writeNew(d, "install.marker", []byte(markerPrefix+hex.EncodeToString(salt[:])+"\n")); e != nil {
		return e
	}
	m, e := manager(rt, false)
	if e != nil {
		return e
	}
	defer m.close()
	seeded, e := m.withFence(func(held) receipt {
		if x := m.appendIsolated(isolatedRecord{Schema: isolatedSchema, Anchor: m.authority, Requests: map[string]intent{}, Work: map[string]string{}, Children: map[string]binding{}}); x != nil {
			return hold("not-initialized")
		}
		if _, x := m.readIsolated(); x != nil {
			return hold("not-initialized")
		}
		return receipt{Status: "ready"}
	})
	if e != nil || seeded.Status != "ready" {
		return os.ErrInvalid
	}
	b, e := json.Marshal(selected{format, path, m.authority})
	if e != nil {
		return e
	}
	return writeNew(ctrl, "selection.json", b)
}
func disjoint(a, b string) bool {
	nested := func(p, q string) bool {
		r, e := filepath.Rel(p, q)
		return e == nil && (r == "." || r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)))
	}
	return !nested(a, b) && !nested(b, a)
}
func load(loc, expected string) (selected, error) {
	d, e := rootDir(loc, false)
	if e != nil {
		return selected{}, e
	}
	defer d.Close()
	f, e := fileAt(d, "selection.json", false)
	if e != nil {
		return selected{}, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 8193))
	if e != nil || len(b) == 0 || len(b) > 8192 {
		return selected{}, os.ErrInvalid
	}
	if expected != "" {
		got := sha256.Sum256(b)
		if hex.EncodeToString(got[:]) != expected {
			return selected{}, os.ErrPermission
		}
	}
	var sel selected
	if e = json.Unmarshal(b, &sel); e != nil {
		return selected{}, e
	}
	v, e := json.Marshal(sel)
	if e != nil || !bytes.Equal(b, v) || sel.Schema != format || !sel.Anchor.valid() || !filepath.IsAbs(sel.Root) || filepath.Clean(sel.Root) != sel.Root || !disjoint(loc, sel.Root) {
		return selected{}, os.ErrInvalid
	}
	return sel, nil
}

type snap struct{ r isolatedRecord }

func (s snap) RequestForWork(w string) (string, bool, error) { v, ok := s.r.Work[w]; return v, ok, nil }
func (s snap) EntryForRequest(id string) (workstatus.Entry, bool, error) {
	i, ok := s.r.Requests[id]
	if !ok {
		return workstatus.Entry{}, false, nil
	}
	b := s.r.Children[id]
	stage, v := classifyHistory(history{Intent: i, Bound: b}, i)
	if !v {
		return workstatus.Entry{}, false, workstatus.ErrUnknown
	}
	return workstatus.Entry{WorkID: i.Request.WorkID, RequestID: id, Stage: string(stage)}, true, nil
}
func operate(loc, verb, work, expected, requestID string, observeChild bool, o *output) error {
	sel, e := load(loc, expected)
	if e != nil {
		return e
	}
	rt, e := rootDir(sel.Root, false)
	if e != nil {
		return e
	}
	defer rt.Close()
	m, e := manager(rt, verb == "status")
	if e != nil {
		return e
	}
	defer m.close()
	if m.authority != sel.Anchor {
		return os.ErrPermission
	}
	if verb == "register" {
		id := requestID
		if id == "" {
			id = work
		}
		r := coordinate(m, sel.Anchor, request{sel.Anchor.Scope, work, id, begin})
		if r.Status != "begun" && r.Status != "recorded" {
			return errors.New("registration not confirmed")
		}
		o.State, o.WorkID, o.Stage, o.Replayed = "recorded", work, string(r.DurableStage), r.Replayed
		return nil
	}
	var w workstatus.Result
	var childProof observedChild
	cap, e := m.withFence(func(held) receipt {
		r, x := m.readIsolated()
		if x != nil || r.Anchor != sel.Anchor {
			return hold("unknown")
		}
		// A caller with a particular reservation may never observe another
		// request's history as its own. Check both directions in the same
		// authenticated local journal snapshot held by this fence.
		if requestID != "" {
			if prior, found := r.Work[work]; found && prior != requestID {
				return hold("foreign-work-history")
			}
			if prior, found := r.Requests[requestID]; found && prior.Request.WorkID != work {
				return hold("foreign-request-history")
			}
		}
		w, x = workstatus.Observe(snap{r}, work)
		if x != nil || w.WorkID != work || !m.check() {
			return hold("unknown")
		}
		if observeChild {
			if requestID == "" || w.Stage != workstatus.Bound {
				return hold("unbound-child")
			}
			b, ok := r.Children[requestID]
			child, matched := m.currentChild(targetName(work), b.Child)
			if !ok || !matched || !m.check() {
				return hold("different-child")
			}
			childProof = child
		}
		if w.Stage == workstatus.Absent {
			obs, x := m.observeTarget(targetName(work))
			if x != nil || obs != absent {
				return hold("unknown")
			}
		}
		return receipt{Status: "read"}
	})
	if e != nil || cap.Status != "read" {
		return errors.New("unknown")
	}
	o.WorkID = work
	if observeChild {
		o.Child = &childProof
	}
	if w.Stage == workstatus.Absent {
		o.State = "not-recorded"
	} else {
		o.State = "recorded"
		o.Stage = w.Stage
	}
	return nil
}

// No hooks, role overrides, protected-manager APIs, launch or removal methods.
func Command(a []string, out io.Writer) int {
	o := output{Schema: "wkeep.cooperative.result.v1", State: "unknown", Preserve: true, HubBinding: "unconfigured"}
	emit := func(n int) int {
		if e := json.NewEncoder(out).Encode(o); e != nil {
			return 4
		}
		return n
	}
	if len(a) < 1 {
		return emit(2)
	}
	home, e := os.UserHomeDir()
	if e != nil || !filepath.IsAbs(home) {
		return emit(3)
	}
	loc := filepath.Join(home, ".wkeep-cooperative-v1")
	switch a[0] {
	case "init", "plan":
		if len(a) != 4 || a[1] != "--root" || a[3] != "--json" || filepath.Clean(a[2]) != a[2] || !filepath.IsAbs(a[2]) || !disjoint(loc, a[2]) {
			return emit(2)
		}
		if a[0] == "plan" {
			if probeNew(loc) != nil || probeNew(a[2]) != nil {
				return emit(3)
			}
			o.State = "would-initialize"
			return emit(0)
		}
		if makeSelection(loc, a[2]) != nil {
			return emit(3)
		}
		o.State = "initialized"
		return emit(0)
	case "register", "status":
		expected := ""
		requestID := ""
		observeChild := false
		if a[0] == "status" && len(a) == 9 && a[7] == "--observe-child" && a[8] == "--json" {
			if !supportsChildObservation() {
				return emit(3)
			}
			observeChild = true
			a = append(a[:7], a[8])
		}
		if len(a) == 8 && a[3] == "--selection-sha256" && a[5] == "--request-id" && a[7] == "--json" {
			if !workstatus.ValidID(a[6]) || a[6] == a[2] {
				return emit(2)
			}
			requestID = a[6]
			a = []string{a[0], a[1], a[2], a[3], a[4], a[7]}
		}
		if len(a) == 6 && a[3] == "--selection-sha256" && a[5] == "--json" {
			decoded, er := hex.DecodeString(a[4])
			if er != nil || len(decoded) != sha256.Size || hex.EncodeToString(decoded) != a[4] {
				return emit(2)
			}
			expected = a[4]
			a = []string{a[0], a[1], a[2], a[5]}
		}
		if len(a) != 4 || a[1] != "--work-id" || !workstatus.ValidID(a[2]) || a[3] != "--json" {
			return emit(2)
		}
		if operate(loc, a[0], a[2], expected, requestID, observeChild, &o) != nil {
			return emit(3)
		}
		return emit(0)
	default:
		return emit(2)
	}
}
