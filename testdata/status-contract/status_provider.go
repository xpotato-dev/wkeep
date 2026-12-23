//go:build wkeep_begin_e2e_fixture && wkeep_isolated_begin && (linux || (windows && amd64))

// Overlay for the EXISTING isolated manager, not a production authority.
// Validates the same on-disk history and held scope as registration under one fence.
package startcontract

import (
	"github.com/xpotato-dev/wkeep/workstatus"
	"os"
)

type workReadView struct{ s isolatedRecord }

func (v workReadView) RequestForWork(w string) (string, bool, error) {
	r, ok := v.s.Work[w]
	return r, ok, nil
}
func (v workReadView) EntryForRequest(req string) (workstatus.Entry, bool, error) {
	in, found := v.s.Requests[req]
	if !found {
		return workstatus.Entry{}, false, nil
	}
	stage, ok := classifyHistory(history{Intent: in, Bound: v.s.Children[req]}, in)
	if !ok {
		return workstatus.Entry{}, false, workstatus.ErrUnknown
	}
	return workstatus.Entry{WorkID: in.Request.WorkID, RequestID: in.Request.RequestID, Stage: string(stage)}, true, nil
}
func WorkStatusFromInheritedRoot(root *os.File, work string) (workstatus.Result, error) {
	if root == nil || !workstatus.ValidID(work) {
		return workstatus.Result{}, workstatus.ErrUnknown
	}
	m, e := e2eOpenRoot(root)
	if e != nil {
		return workstatus.Result{}, workstatus.ErrUnknown
	}
	defer m.close()
	var answer workstatus.Result
	out, e := m.withFence(func(l held) receipt {
		b, e := l.observeBoundary()
		if e != nil || b != m.authority {
			return hold("boundary")
		}
		snap, e := m.readIsolated()
		if e != nil {
			return hold("history")
		}
		result, e := workstatus.Observe(workReadView{snap}, work)
		if e != nil {
			return hold("index")
		}
		b, e = l.observeBoundary()
		if e != nil || b != m.authority {
			return hold("boundary")
		}
		answer = result
		return receipt{Status: "completed-work-read"}
	})
	if e != nil || out.Status != "completed-work-read" {
		return workstatus.Result{}, workstatus.ErrUnknown
	}
	return answer, nil
}
