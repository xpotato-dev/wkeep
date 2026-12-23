package main

import (
 "github.com/xpotato-dev/wkeep/internal/cooperative"
 "encoding/json"
 "errors"
 "io"
 "regexp"
)

const beginProtocol = "workspace-lifecycle.begin.v1"
const beginLauncherProtocol = "workspace-lifecycle.begin-launcher.v1"

type beginIntent struct {
 Protocol string // Fixed by this entry, not a caller flag.
 WorkID string
 RequestID string
}

// Typed adapter result from a future independently enrolled manager. It mirrors
// the established isolation receipt without importing its fixture module.
// No path or generation supplied by the caller is part of the contract. The
// provider must resolve actual authority and a protected local scope itself.
type beginAllocatorReceipt struct {
 Status string
 Reason string
 WorkID string
 DurableStage string
 Replayed bool
 Retention string
 ApplyAvailable bool
 ProcessStartVerified bool
 ChildTreeQuiescence bool
}
type beginLauncherReply struct {
 Protocol string
 For beginIntent // Reply correlation from the trusted call/transport, not unauthenticated stdin.
 Receipt beginAllocatorReceipt
}
type trustedBeginLauncher func(beginIntent)(beginLauncherReply,error)

type beginStartup struct{
 optedIn bool
 launcher trustedBeginLauncher
 workRead trustedWorkRead
 permittedWorkID string // Supplied independently by startup, never copied from the query.
}

// Only the application startup wiring can supply this function. An opt-in
// build, CLI arguments, environment, existing v1 config or received JSON is
// never accepted as evidence of a trusted launcher. Both built-in startups
// in this patch leave it nil. The fixture test can inject a typed implementation.
func runWithBegin(argv []string,in io.Reader,out,errw io.Writer,start beginStartup)int{
 if len(argv)>0 && argv[0]=="cooperative" {return cooperative.Command(argv[1:],out)}
 if workQuery(argv){return workReadCommand(argv,out,start.permittedWorkID,start.workRead)}
 if !start.optedIn||len(argv)==0||argv[0]!="begin"{
  return run(argv,in,out,errw)
 }
 return beginCommand(argv,out,start.launcher)
}

var beginLogicalID=regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,47}$")

func parseBeginIntent(a []string)(beginIntent,bool){
 if len(a)!=5||a[0]!="begin"{return beginIntent{},false}
 req:=beginIntent{Protocol:beginProtocol}
 seenWork,seenRequest:=false,false
 for i:=1;i<len(a);i+=2{
  if !beginLogicalID.MatchString(a[i+1]){return beginIntent{},false}
  switch {
  case a[i]=="--work-id"&&!seenWork:req.WorkID=a[i+1];seenWork=true
  case a[i]=="--request-id"&&!seenRequest:req.RequestID=a[i+1];seenRequest=true
  default:return beginIntent{},false
  }
 }
 return req,seenWork&&seenRequest
}

type beginOutput struct {
 Schema string `json:"schema"`
 Command string `json:"command"`
 Status string `json:"status"`
 Reason string `json:"reason"`
 WorkID string `json:"work_id,omitempty"`
 RequestID string `json:"request_id,omitempty"`
 DurableStage string `json:"durable_stage,omitempty"`
 Replayed bool `json:"replayed"`
 Retention string `json:"retention_state"`
 Preserve bool `json:"preserve"`
 ApplyAvailable bool `json:"apply_available"`
 ProcessStartVerified bool `json:"process_start_verified"`
 ChildTreeQuiescence bool `json:"child_tree_quiescence_verified"`
}

func beginHold(reason string)beginOutput{
 return beginOutput{Schema:beginProtocol,Command:"begin",Status:"hold",Reason:reason,
  Retention:"unresolved",Preserve:true}
}
func emitBegin(out io.Writer,reply beginOutput,code int)int{
 wire,e:=json.Marshal(reply)
 if e!=nil{return 4}
 wire=append(wire,'\n')
 n,e:=out.Write(wire)
 if e!=nil||n!=len(wire){return 4}
 return code
}

func beginCommand(argv []string,out io.Writer,launch trustedBeginLauncher)int{
 req,ok:=parseBeginIntent(argv)
 if !ok{return emitBegin(out,beginHold("invalid-begin-request"),2)}
 if launch==nil{return emitBegin(out,beginHold("trusted-launcher-unconfigured"),3)}
 raw,e:=callBeginOnce(launch,req)
 if e!=nil{return emitBegin(out,beginHold("trusted-launcher-outcome-unverified"),3)}
 reply,ok:=normalizeBeginReply(req,raw)
 if !ok{return emitBegin(out,beginHold("trusted-launcher-reply-unverified"),3)}
 if reply.Status=="hold"{return emitBegin(out,reply,3)}
 return emitBegin(out,reply,0)
}

var errUnverifiedBegin = errors.New("begin provider outcome not verified")

// Contain only the trusted provider boundary; do not log a recovered value
// or infer rollback. The call may have committed before it panicked.
func callBeginOnce(launch trustedBeginLauncher,req beginIntent)(reply beginLauncherReply,err error){
 completed:=false
 defer func(){
  if !completed{
   _=recover()
   reply=beginLauncherReply{}
   err=errUnverifiedBegin
  }
 }()
 reply,err=launch(req)
 completed=true
 return
}

func normalizeBeginReply(req beginIntent,raw beginLauncherReply)(beginOutput,bool){
 if raw.Protocol!=beginLauncherProtocol||raw.For!=req||raw.Receipt.Retention!="unresolved"||
    raw.Receipt.ApplyAvailable||raw.Receipt.ProcessStartVerified||raw.Receipt.ChildTreeQuiescence{
  return beginOutput{},false
 }
 r:=raw.Receipt
 o:=beginHold(r.Reason)
 switch r.Status{
 case "begun":
  if r.WorkID!=req.WorkID||r.DurableStage!="bound-unresolved"||r.Replayed||
     r.Reason!="allocated-unresolved"{return beginOutput{},false}
 case "recorded":
  if r.WorkID!=req.WorkID||
     (r.DurableStage!="reserved-unresolved"&&r.DurableStage!="bound-unresolved")||
     !r.Replayed||r.Reason!="durable-history-only"{return beginOutput{},false}
 case "hold":
  if r.WorkID!=""||r.DurableStage!=""||r.Replayed||!knownBeginHold(r.Reason){return beginOutput{},false}
  return o,true // Unresolved, never describe whether an earlier effect occurred.
 default:
  return beginOutput{},false // Never expose a run/launch/completed state from begin.
 }
 o.Status=r.Status
 o.WorkID,o.RequestID=req.WorkID,req.RequestID
 o.DurableStage,o.Replayed=r.DurableStage,r.Replayed
 return o,true
}

func knownBeginHold(s string)bool{
 switch s{
 case "protected-start-authority-unavailable","isolated-start-authority-unavailable",
  "exclusive-fence-unavailable","held-identity-or-owner-mismatch","request-history-unverified",
  "target-unverified","target-exists-no-adoption","reservation-outcome-unknown",
  "conflicting-reservation","reservation-not-reproved","exclusive-allocation-unconfirmed",
  "new-child-identity-unverified","binding-outcome-unknown","binding-not-reproved":
  return true
 }
 return false
}
