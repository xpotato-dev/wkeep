package main

import (
 "bytes"
 "context"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "runtime"
 "strings"
 "time"
)

const gitMax = 65536
const worktreeTimeout = 10*time.Second
var oidPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})\n$`)

type capped struct { bytes.Buffer; overflow bool }
func (b *capped) Write(p []byte)(int,error){
 available:=gitMax-b.Len()
 if len(p)>available {b.overflow=true;b.Buffer.Write(p[:available]);return len(p),nil}
 return b.Buffer.Write(p)
}
func inside(root,target string)bool{
 rel,e:=filepath.Rel(root,target)
 if e!=nil{return false}
 return rel=="."||(rel!=".."&&!strings.HasPrefix(rel,".."+string(filepath.Separator))&&!filepath.IsAbs(rel))
}
func executablePath(root string)string{
 path,ok:=os.LookupEnv("PATH");if !ok&&runtime.GOOS!="windows"{path="/bin:/usr/bin"}
 exe:="git";if runtime.GOOS=="windows"{exe+=".exe"}
 for _,d:=range filepath.SplitList(path){
  if !filepath.IsAbs(d){continue}
  full,e:=filepath.EvalSymlinks(filepath.Join(d,exe));if e!=nil||inside(root,full){continue}
  st,e:=os.Stat(full);if e!=nil||!st.Mode().IsRegular()||!mayExecute(full){continue}
  return full
 }
 return ""
}

type worktreeGit func(bool,...string)(int,string,bool)

func blockedWorktree(reason string)(bool,map[string]any){
 return false,map[string]any{"preserve":true,"reason":reason,"staged_changes":nil,"head_state":nil,"detached_reachable_from_named_refs":nil}
}

func collectWorktreeFacts(runGit worktreeGit, sameRoot func()bool)(bool,map[string]any){
 head:=func()(string,string,bool){
  _,oid,ok:=runGit(false,"rev-parse","--verify","HEAD^{commit}")
  if !ok||!oidPattern.MatchString(oid){return "","",false}
  rc,ref,ok:=runGit(true,"symbolic-ref","--quiet","HEAD")
  if !ok||!(rc==1&&ref==""||rc==0&&strings.HasPrefix(ref,"refs/heads/")&&strings.HasSuffix(ref,"\n")){return "","",false}
  return strings.TrimSuffix(oid,"\n"),ref,true
 }
 index:=func(oid string)(bool,bool){
  rc,s,ok:=runGit(true,"diff-index","--cached","--quiet","--no-ext-diff","--no-textconv","--no-renames","--ignore-submodules=none",oid,"--")
  return rc==1,ok&&s==""
 }
 namedReachable:=func(oid string)(bool,bool){
  _,s,ok:=runGit(false,"for-each-ref","--count=1","--contains="+oid,"--format=reachable","refs/heads","refs/remotes","refs/tags")
  if !ok||s!=""&&s!="reachable\n"{return false,false}
  if s==""{
   _,shallow,ok:=runGit(false,"rev-parse","--is-shallow-repository");if !ok||shallow!="false\n"{return false,false}
   _,walk,ok:=runGit(false,"rev-list","--quiet","--branches","--remotes","--tags");if !ok||walk!=""{return false,false}
  }
  return s!="",true
 }
 oid,ref,ok:=head();if !ok{return blockedWorktree("read-head")}
 state:="attached";if ref==""{state="detached"}
 staged,ok:=index(oid);if !ok{return blockedWorktree("read-index")}
 var reachable any
 if ref==""{
  got,ok:=namedReachable(oid);if !ok{return blockedWorktree("read-named-refs")}
  reachable=got
 }
 // Compare the facts, not the contents of mutable Git internals. Matching
 // samples are advisory only and do not prove an atomic or quiescent state.
 finalIndex,ok:=index(oid);if !ok{return blockedWorktree("read-index")}
 if finalIndex!=staged{return blockedWorktree("index-changed")}
 if ref==""{
  got,ok:=namedReachable(oid);if !ok{return blockedWorktree("read-named-refs")}
  if got!=reachable{return blockedWorktree("named-refs-changed")}
 }
 finalOID,finalRef,ok:=head()
 if !ok||finalOID!=oid||finalRef!=ref{return blockedWorktree("head-changed")}
 if !sameRoot(){return blockedWorktree("worktree-root-changed")}
 return true,map[string]any{"preserve":true,"staged_changes":staged,"head_state":state,"detached_reachable_from_named_refs":reachable}
}


func gitInspectionEnvironment() []string {
 env:=[]string{}
 for _,pair:=range os.Environ(){
  key,_,_:=strings.Cut(pair,"=")
  if !strings.HasPrefix(strings.ToUpper(key),"GIT_"){env=append(env,pair)}
 }
 return append(env,"GIT_CONFIG_NOSYSTEM=1","GIT_CONFIG_GLOBAL="+os.DevNull,"GIT_TERMINAL_PROMPT=0","GIT_ALLOW_PROTOCOL=","GIT_NO_LAZY_FETCH=1")
}

func inspectWorktree(raw string)(bool,map[string]any){
 for _,pair:=range os.Environ(){
  key,_,_:=strings.Cut(pair,"=")
  key=strings.ToUpper(key)
  if key=="GIT_DIR"||key=="GIT_WORK_TREE"{return blockedWorktree("git-environment")}
 }
 env:=gitInspectionEnvironment()
 root,e:=filepath.EvalSymlinks(raw)
 if e!=nil||root==filepath.Dir(root)||(runtime.GOOS=="windows"&&strings.HasPrefix(filepath.VolumeName(root),"\\\\")){return blockedWorktree("worktree-root")}
 original,e:=os.Stat(root)
 if e!=nil||!original.IsDir(){return blockedWorktree("worktree-root")}
 if _,e=os.Stat(filepath.Join(root,".git"));e!=nil{return blockedWorktree("worktree-root")}
 git:=executablePath(root);if git==""{return blockedWorktree("git-unavailable")}

 ctx,cancel:=context.WithTimeout(context.Background(),worktreeTimeout);defer cancel()
 runGit:=func(allowOne bool,args ...string)(int,string,bool){
  if ctx.Err()!=nil{return 0,"",false}
  flags:=[]string{"--no-optional-locks","--no-pager","--no-replace-objects","-c","core.fsmonitor=false","-c","core.hooksPath="+os.DevNull,"-C",root}
  c:=exec.CommandContext(ctx,git,append(flags,args...)...)
  c.Dir=filepath.Dir(git);c.Env=env
  c.WaitDelay=250*time.Millisecond
  var stdout,stderr capped;c.Stdout=&stdout;c.Stderr=&stderr
  e:=c.Run();code:=0
  if e!=nil{
   ex,ok:=e.(*exec.ExitError);if !ok{return 0,"",false};code=ex.ExitCode()
  }
  if ctx.Err()!=nil||stdout.overflow||stderr.overflow||stderr.Len()!=0||code!=0&&!(allowOne&&code==1){return 0,"",false}
  return code,stdout.String(),true
 }
 sameRoot:=func() bool {
  _,rawTop,ok:=runGit(false,"rev-parse","--show-toplevel")
  if !ok||!strings.HasSuffix(rawTop,"\n"){return false}
  top,topErr:=os.Stat(strings.TrimSuffix(rawTop,"\n"))
  // Re-resolve the caller path too, so a moved target or changed alias
  // cannot keep using the previous canonical path.
  current,e:=os.Stat(raw)
  return e==nil&&topErr==nil&&current.IsDir()&&top.IsDir()&&os.SameFile(top,original)&&os.SameFile(current,original)&&ctx.Err()==nil
 }
 if !sameRoot(){return blockedWorktree("worktree-root")}
 return collectWorktreeFacts(runGit,sameRoot)
}
