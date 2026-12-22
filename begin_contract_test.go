package main

import (
 "bytes"
 "encoding/json"
 "errors"
 "strings"
 "testing"
)

func beginTestArgs()[]string{return []string{"begin","--work-id","alpha","--request-id","once-1"}}

func runBeginTest(t *testing.T,args []string,start beginStartup)(beginOutput,int,string,string){
 t.Helper()
 var out,err bytes.Buffer
 code:=runWithBegin(args,cannotRead{},&out,&err,start)
 var o beginOutput
 if out.Len()>0{
  if e:=json.Unmarshal(out.Bytes(),&o);e!=nil{t.Fatalf("new command response: %v (%q)",e,out.String())}
 }
 return o,code,out.String(),err.String()
}

func TestBeginIntegrationOrdinaryOutputIsUnchanged(t *testing.T){
 arguments:=[][]string{
  {"--help"},{"--version"},{"doctor"},{"uninstall-plan"},{"status","--json"},
  {"cleanup","--apply"},{"cleanup","--apply","--config","-"},{"install-plan"},{"legacy-import-plan"},
  {"run","--","must-not-execute"},{"status","--work-id","alpha"},
  {"--","begin","--work-id","alpha","--request-id","one"},
  {},
 }
 for _,start:=range []beginStartup{{},configuredBeginStartup(),{optedIn:true}}{
  for _,a:=range arguments{
   var wantOut,wantErr,out,err bytes.Buffer
   direct:=run(a,cannotRead{},&wantOut,&wantErr)
   combined:=runWithBegin(a,cannotRead{},&out,&err,start)
   if direct!=combined||!bytes.Equal(out.Bytes(),wantOut.Bytes())||!bytes.Equal(err.Bytes(),wantErr.Bytes()){
    t.Fatalf("old args %v changed: direct %d %q %q; combined %d %q %q",
     a,direct,&wantOut,&wantErr,combined,&out,&err)
   }
  }
 }
}
func TestBeginIntegrationBothConsentAndBoundLauncherRequired(t *testing.T){
 launchCalls:=0
 fake:=func(in beginIntent)(beginLauncherReply,error){
  launchCalls++;return beginLauncherReply{},errors.New("fixture must not be used without consent")
 }
 a:=beginTestArgs()
 var wantOut,wantErr bytes.Buffer
 wantCode:=run(a,cannotRead{},&wantOut,&wantErr)
 if got,code,out,err:=runBeginTest(t,a,beginStartup{launcher:fake});got.Schema!=""||
    code!=wantCode||out!=wantOut.String()||err!=wantErr.String()||launchCalls!=0{
  t.Fatalf("no consent should retain old unsupported command: %+v exit=%d out=%q err=%q calls=%d",got,code,out,err,launchCalls)
 }
 o,code,_,err:=runBeginTest(t,a,beginStartup{optedIn:true})
 if code!=3||err!=""||o.Schema!=beginProtocol||o.Status!="hold"||
    o.Reason!="trusted-launcher-unconfigured"||!o.Preserve||launchCalls!=0{
  t.Fatalf("opted-in but no launcher: %+v exit=%d err=%q calls=%d",o,code,err,launchCalls)
 }
 configured:=configuredBeginStartup()
 if configured.launcher!=nil{t.Fatal("shipped integration must not register an OS or fixture launcher")}
 o,code,out,err:=runBeginTest(t,a,configured)
 if configured.optedIn {
  if code!=3||o.Reason!="trusted-launcher-unconfigured"||err!=""{t.Fatalf("tagged built-in startup: %d %s %s",code,out,err)}
 }else if code!=wantCode||out!=wantOut.String()||err!=wantErr.String(){
  t.Fatalf("default built-in startup changed behavior: %d %s %s",code,out,err)
 }
}

func TestBeginIntegrationDoesNotAcceptInputsThatSupplyAuthority(t *testing.T){
 for _,a:=range [][]string{
  {"begin","--work-id","alpha","--root","private"},
  {"begin","--work-id","alpha","--request-id","once-1","--opt-in"},
  {"begin","--work-id","alpha","--request-id","../outside"},
  {"begin","--work-id","alpha","--request-id","owner:claimed"},
  {"begin","--work-id","a","--work-id","b"},
  {"begin","--work-i","a","--request-id","one"},
 }{
  fake:=func(beginIntent)(beginLauncherReply,error){t.Fatalf("invalid CLI args invoked launcher: %v",a);return beginLauncherReply{},nil}
  got,code,_,err:=runBeginTest(t,a,beginStartup{optedIn:true,launcher:fake})
  if code!=2||err!=""||got.Reason!="invalid-begin-request"||!got.Preserve{t.Fatalf("invalid args=%v got=%+v code=%d",a,got,code)}
 }
}

func beginAccepted(in beginIntent,status,stage string,replay bool)beginLauncherReply{
 why:="allocated-unresolved"
 if replay{why="durable-history-only"}
 return beginLauncherReply{Protocol:beginLauncherProtocol,For:in,Receipt:beginAllocatorReceipt{
  Status:status,Reason:why,WorkID:in.WorkID,DurableStage:stage,Replayed:replay,Retention:"unresolved",
 }}
}
func TestBeginIntegrationTypedReceiptMapsAcceptedAndReplay(t *testing.T){
 for _,one:=range []struct{status,stage string;replay bool}{
  {"begun","bound-unresolved",false},
  {"recorded","bound-unresolved",true},
  {"recorded","reserved-unresolved",true},
 }{
  t.Run(one.status+"-"+one.stage,func(t *testing.T){
   calls:=0
   fake:=func(req beginIntent)(beginLauncherReply,error){
    calls++
    if req!=(beginIntent{Protocol:beginProtocol,WorkID:"alpha",RequestID:"once-1"}){t.Fatalf("wrong exact intent: %+v",req)}
    return beginAccepted(req,one.status,one.stage,one.replay),nil
   }
   out,code,_,err:=runBeginTest(t,beginTestArgs(),beginStartup{optedIn:true,launcher:fake})
   if code!=0||err!=""||calls!=1||out.WorkID!="alpha"||out.RequestID!="once-1"||
      out.Schema!=beginProtocol||out.Command!="begin"||out.Status!=one.status||
      out.DurableStage!=one.stage||out.Replayed!=one.replay||
      out.ApplyAvailable||out.ProcessStartVerified||out.ChildTreeQuiescence||
      !out.Preserve||out.Retention!="unresolved"{
    t.Fatalf("valid reply: %+v exit=%d err=%q calls=%d",out,code,err,calls)
   }
  })
 }
}
func TestBeginIntegrationRejectsUnboundOrImpossibleReplies(t *testing.T){
 for _,q:=range []struct{name string; mutate func(*beginLauncherReply)}{
  {"wrong-protocol",func(x *beginLauncherReply){x.Protocol="other"}},
  {"wrong-request",func(x *beginLauncherReply){x.For.RequestID="another"}},
  {"wrong-work",func(x *beginLauncherReply){x.Receipt.WorkID="another"}},
  {"wrong-mode-stage",func(x *beginLauncherReply){x.Receipt.DurableStage="run-consumed-activation-unverified"}},
  {"false-freshness",func(x *beginLauncherReply){x.Receipt.Replayed=true}},
  {"process-claim",func(x *beginLauncherReply){x.Receipt.ProcessStartVerified=true}},
  {"removal-claim",func(x *beginLauncherReply){x.Receipt.ApplyAvailable=true}},
  {"release-claim",func(x *beginLauncherReply){x.Receipt.Retention="approved-for-removal"}},
  {"private-detail",func(x *beginLauncherReply){x.Receipt.Reason="unrecognized-provider-detail"}},
  {"hold-leaks-binding",func(x *beginLauncherReply){x.Receipt.Status="hold";x.Receipt.Reason="conflicting-reservation"}},
 }{t.Run(q.name,func(t *testing.T){
  fake:=func(req beginIntent)(beginLauncherReply,error){r:=beginAccepted(req,"begun","bound-unresolved",false);q.mutate(&r);return r,nil}
  out,code,stdout,err:=runBeginTest(t,beginTestArgs(),beginStartup{optedIn:true,launcher:fake})
  if code!=3||err!=""||out.Status!="hold"||out.Reason!="trusted-launcher-reply-unverified"||
     out.WorkID!=""||out.RequestID!=""||out.DurableStage!=""||!out.Preserve||
     strings.Contains(stdout,"unrecognized-provider-detail"){
   t.Fatalf("unsafe/mismatched reply: %+v exit=%d stdout=%q err=%q",out,code,stdout,err)
  }
 })}
}
func TestBeginIntegrationHoldAndAmbiguousErrorRemainDistinct(t *testing.T){
 for _,q:=range []struct{name,why string; fail bool}{
  {"hold","exclusive-allocation-unconfirmed",false},
  {"unknown","trusted-launcher-outcome-unverified",true},
 }{t.Run(q.name,func(t *testing.T){
  calls:=0
  launch:=func(req beginIntent)(beginLauncherReply,error){
   calls++
   if q.fail{return beginLauncherReply{},errors.New("unreported-provider-value")}
   return beginLauncherReply{Protocol:beginLauncherProtocol,For:req,Receipt:beginAllocatorReceipt{
    Status:"hold",Reason:q.why,Retention:"unresolved",
   }},nil
  }
  o,code,stdout,err:=runBeginTest(t,beginTestArgs(),beginStartup{optedIn:true,launcher:launch})
  if code!=3||err!=""||o.Status!="hold"||o.Reason!=q.why||!o.Preserve||
     o.WorkID!=""||o.RequestID!=""||o.DurableStage!=""||calls!=1||
     strings.Contains(stdout,"unreported-provider-value"){
   t.Fatalf("uncertain operation: %+v exit=%d calls=%d",o,code,calls)
  }
 })}
}
