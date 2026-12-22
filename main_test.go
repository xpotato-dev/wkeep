package main

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "fmt"
 "strings"
 "testing"
)

type cannotRead struct{}
func (cannotRead) Read([]byte)(int,error){panic("stdin must remain unread")}

func TestReadOnlyDefault(t *testing.T){
 const expected = "{\"apply_available\":false,\"command\":\"status\",\"mutated\":false,\"platforms\":{\"linux\":\"inspection-only\",\"macos\":\"not-tested\",\"windows\":\"isolated-native-evidence\"},\"schema\":\"workspace-lifecycle.cli.v1\",\"status\":\"available\",\"version\":\"0.1.0-stage.3\"}\n"
 var out,err bytes.Buffer
 if code:=run([]string{"status","--json"},cannotRead{},&out,&err);code!=0||out.String()!=expected||err.Len()!=0{
  t.Fatalf("exit=%d output=%q error=%q",code,out.String(),err.String())
 }
}
func TestApplyUnconditionallyRefused(t *testing.T){
 for _,a:=range [][]string{{"cleanup","--apply"},{"cleanup","--apply","--inspect-worktree","invalid"},{"cleanup","--apply","--config","-"},{"cleanup","--app"}}{
  var out,err bytes.Buffer
  if code:=run(a,cannotRead{},&out,&err);code!=3||err.Len()!=0||!strings.Contains(out.String(),"\"reason\":\"protected-native-adapter-not-enabled\""){
   t.Fatalf("args=%v exit=%d output=%q error=%q",a,code,out.String(),err.String())
  }
 }
}
func TestFixtureCommandsUnrecognized(t *testing.T){
 for _,a:=range [][]string{{"run","--","not-executed"},{"begin"},{"status","--work-id","one"},{"status","--conf","-"}}{
  var out,err bytes.Buffer
  if code:=run(a,cannotRead{},&out,&err);code!=2||out.Len()!=0||!strings.HasPrefix(err.String(),usage("")){
   t.Fatalf("args=%v exit=%d output=%q error=%q",a,code,out.String(),err.String())
  }
 }
}
func TestCanonicalConfig(t *testing.T){
 const c = `{"allocator_sid":"placeholder","epoch":1,"inspector_key_sha256":"","opt_in":true,"platform":"test","root_id":"\u3042","schema":"xdg.workspace-install.v1","scope":"example","worker_sid":""}`
 table:=[]struct{desc,input,why string}{
  {"valid",c,""},
  {"newline",c+"\n","invalid canonical document"},
  {"duplicate",strings.Replace(c,`"epoch":1`,`"epoch":1,"epoch":1`,1),"duplicate field"},
  {"too many bytes",strings.Repeat("x",capConfig+1),"invalid size"},
  {"not opted in",strings.Replace(c,`"opt_in":true`,`"opt_in":1`,1),"install-contract-not-opted-in"},
  {"depth",strings.Replace(c,`"epoch":1`,`"epoch":[[[[[[[[0]]]]]]]]`,1),"excessive document depth"},
  {"nonstandard number",strings.Replace(c,`"epoch":1`,`"epoch":NaN`,1),"malformed document"},
 }
 for _,x:=range table {t.Run(x.desc,func(t *testing.T){
  got,why:=candidateDigest(strings.NewReader(x.input))
  if why!=x.why{t.Fatalf("got %q; want %q",why,x.why)}
  if x.why!=""&&got!=""{t.Fatal("refusal returned digest")}
  if x.why==""{sum:=sha256.Sum256([]byte(x.input));if got!=hex.EncodeToString(sum[:]){t.Fatal(fmt.Sprintf("digest %q",got))}}
 })}
}
func TestMissingGitAlwaysPreserves(t *testing.T){
 t.Setenv("GIT_DIR","override-for-test")
 ok,m:=inspectWorktree(t.TempDir())
 if ok||m["reason"]!="git-environment"||m["preserve"]!=true||m["staged_changes"]!=nil||m["head_state"]!=nil||m["detached_reachable_from_named_refs"]!=nil {
  t.Fatalf("got %#v",m)
 }
}
