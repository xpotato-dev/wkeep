package workstatus

import (
	"errors"
	"testing"
)

type view struct {
	req     string
	indexed bool
	e       Entry
	found   bool
	err     error
}

func (v view) RequestForWork(string) (string, bool, error) { return v.req, v.indexed, v.err }
func (v view) EntryForRequest(string) (Entry, bool, error) { return v.e, v.found, nil }
func TestObservedOrUnknown(t *testing.T) {
	good := Entry{"one", "req", "bound-unresolved"}
	for _, s := range []string{Reserved, Bound} {
		x := good
		x.Stage = s
		r, e := Observe(view{"req", true, x, true, nil}, "one")
		if e != nil || r.WorkID != "one" || r.Stage != s {
			t.Fatal(r, e)
		}
	}
	if r, e := Observe(view{}, "one"); e != nil || r.Stage != Absent {
		t.Fatal(r, e)
	}
	for _, v := range []view{{err: errors.New("storage")}, {req: "req"}, {req: "?", indexed: true}, {req: "req", indexed: true}, {req: "req", indexed: true, e: Entry{"two", "req", Bound}, found: true}, {req: "req", indexed: true, e: Entry{"one", "wrong", Bound}, found: true}, {req: "req", indexed: true, e: Entry{"one", "req", "complete"}, found: true}} {
		r, e := Observe(v, "one")
		if e == nil || r != (Result{}) {
			t.Fatal(v, r, e)
		}
	}
	for _, id := range []string{"", "../a", "a/b", "ALL"} {
		if _, e := Observe(view{}, id); e == nil {
			t.Fatal(id)
		}
	}
}
