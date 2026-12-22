package main

import (
 "fmt"
 "io"
 "os"
 "path/filepath"
 "regexp"
 "runtime"
 "strings"
)

const version = "0.1.0-stage.3"
const schema = "workspace-lifecycle.cli.v1"
const capConfig = 8192

var commands = []string{"install-plan","doctor","uninstall-plan","status","legacy-import-plan","cleanup"}
type option struct{ name string; value bool }
var arguments = map[string][]option{
 "":{{"--help",false},{"--version",false}},
 "install-plan":{{"--help",false},{"--root",true},{"--scope",true},{"--state-root",true}},
 "doctor":{{"--help",false}},
 "uninstall-plan":{{"--help",false}},
 "status":{{"--help",false},{"--config",true},{"--json",false}},
 "legacy-import-plan":{{"--help",false},{"--root",true}},
 "cleanup":{{"--help",false},{"--config",true},{"--inspect-worktree",true},{"--apply",false}},
}
var required = map[string][]string{"install-plan":{"--root","--scope"},"legacy-import-plan":{"--root"}}
var negativeNumber = regexp.MustCompile(`^-([0-9]+|[0-9]*\.[0-9]+)$`)
var scopePattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

type platformWriter struct{ w io.Writer }
func (w platformWriter) Write(p []byte)(int,error){
 if runtime.GOOS!="windows" {return w.w.Write(p)}
 wire:=[]byte(strings.ReplaceAll(string(p),"\n","\r\n"))
 n,e:=w.w.Write(wire)
 if e!=nil{return 0,e}
 if n!=len(wire){return 0,io.ErrShortWrite}
 return len(p),nil
}
func main(){ os.Exit(runWithBegin(os.Args[1:],os.Stdin,platformWriter{os.Stdout},platformWriter{os.Stderr},configuredBeginStartup())) }

func repr(s string) string {
 var q rune='\''
 if strings.ContainsRune(s,'\'') && !strings.ContainsRune(s,'"') {q='"'}
 var b strings.Builder; b.WriteRune(q)
 for _,c:=range s {
  switch c {
  case q,'\\': b.WriteRune('\\');b.WriteRune(c)
  case '\t':b.WriteString("\\t")
  case '\n':b.WriteString("\\n")
  case '\r':b.WriteString("\\r")
  default: if c<32||c==127 {fmt.Fprintf(&b,"\\x%02x",c)} else {b.WriteRune(c)}
  }
 }
 b.WriteRune(q); return b.String()
}
func usage(cmd string) string { return strings.SplitN(help[cmd],"\n\n",2)[0]+"\n" }
func usageError(errw io.Writer, cmd, msg string) int {
 name:="wkeep";if cmd!="" {name+=" "+cmd}
 fmt.Fprint(errw,usage(cmd),name,": error: ",msg,"\n");return 2
}
func startsOption(s string) bool {
 return s!="-" && strings.HasPrefix(s,"-") && !negativeNumber.MatchString(s)
}
func findOption(cmd,name string)(option,[]string) {
 if name=="-h" {return option{"--help",false},nil}
 for _,o:=range arguments[cmd] {if name==o.name {return o,nil}}
 if cmd=="status"||!strings.HasPrefix(name,"--")||name=="--" {return option{},nil}
 var matches []string;var match option
 for _,o:=range arguments[cmd] {if strings.HasPrefix(o.name,name){matches=append(matches,o.name);match=o}}
 if len(matches)==1 {return match,nil};return option{},matches
}
func run(argv []string,in io.Reader,out,errw io.Writer) int {
 cmd:=""; flags:=map[string]string{}; unknown:=[]string{}
 for i:=0;i<len(argv);i++ {
  a:=argv[i]
  if a=="--"&&cmd!="" {unknown=append(unknown,argv[i:]...);break}
  if a=="--"&&cmd=="" && i+1<len(argv) {i++;a=argv[i]}
  if startsOption(a) {
   n,v,has:=strings.Cut(a,"=");o,m:=findOption(cmd,n)
   if len(m)>1 {return usageError(errw,cmd,"ambiguous option: "+a+" could match "+strings.Join(m,", "))}
   if o.name=="" {unknown=append(unknown,a);continue}
   label:=o.name; if o.name=="--help" {label="-h/--help"}
   if !o.value {
    if has {return usageError(errw,cmd,"argument "+label+": ignored explicit argument "+repr(v))}
    if o.name=="--help" {fmt.Fprint(out,help[cmd]);return 0}
    if o.name=="--version" {fmt.Fprintln(out,version);return 0}
    flags[o.name]="true";continue
   }
   if !has {
    if i+1>=len(argv)||startsOption(argv[i+1]) {return usageError(errw,cmd,"argument "+o.name+": expected one argument")}
    i++;v=argv[i]
   }
   if o.name=="--config"&&v!="-" {return usageError(errw,cmd,"argument --config: invalid choice: "+repr(v)+" (choose from -)")}
   if cmd=="cleanup" {
    other:="";if o.name=="--config"{other="--inspect-worktree"};if o.name=="--inspect-worktree"{other="--config"}
    if _,ok:=flags[other]; other!=""&&ok {return usageError(errw,cmd,"argument "+o.name+": not allowed with argument "+other)}
   }
   flags[o.name]=v;continue
  }
  if cmd=="" {
   if _,ok:=arguments[a];!ok||a=="" {return usageError(errw,"","argument command: invalid choice: "+repr(a)+" (choose from "+strings.Join(commands,", ")+")")}
   cmd=a
  } else { unknown=append(unknown,a) }
 }
 if cmd=="" {return usageError(errw,"","the following arguments are required: command")}
 var missing []string
 for _,o:=range required[cmd] {if _,ok:=flags[o];!ok {missing=append(missing,o)}}
 if len(missing)>0 {return usageError(errw,cmd,"the following arguments are required: "+strings.Join(missing,", "))}
 if len(unknown)>0 {return usageError(errw,"","unrecognized arguments: "+strings.Join(unknown," "))}
 return execute(cmd,flags,in,out)
}
func emit(out io.Writer,cmd,status string, values map[string]any) {
 base:=map[string]any{"schema":schema,"version":version,"command":cmd,"status":status,"apply_available":false,"mutated":false}
 for k,v:=range values {base[k]=v}
 fmt.Fprintln(out, canonical(base))
}
func describeRoot(raw string) (string,string) {
 const invalid="absolute-non-root-path-required"
 if runtime.GOOS=="windows" {raw=strings.ReplaceAll(raw,"/","\\")}
 if !filepath.IsAbs(raw) {return "",invalid}
 sep:=string(filepath.Separator);vol:=filepath.VolumeName(raw);tail:=strings.TrimPrefix(raw,vol)
 anchor:=vol+sep
 if runtime.GOOS!="windows"&&strings.HasPrefix(raw,"//")&&!strings.HasPrefix(raw,"///") {anchor="//"}
 parts:=[]string{}
 for _,p:=range strings.Split(tail,sep) {
  if p==".." {return "",invalid};if p!=""&&p!="." {parts=append(parts,p)}
 }
 if len(parts)==0 {return "",invalid}
 p:=anchor+strings.Join(parts,sep)
 if runtime.GOOS=="windows"&&(strings.HasPrefix(vol,"\\\\")||strings.Contains(p[len(vol):],":")) {return "","remote-or-stream-path-unsupported"}
 return p,""
}
func pathOverlap(a,b string)bool {
 if runtime.GOOS=="windows" {a=strings.ToLower(a);b=strings.ToLower(b)}
 sep:=string(filepath.Separator)
 if runtime.GOOS!="windows"&&strings.HasPrefix(a,"//")!=strings.HasPrefix(b,"//"){return false}
 return a==b||strings.HasPrefix(a,b+sep)||strings.HasPrefix(b,a+sep)
}
func execute(cmd string,flags map[string]string,in io.Reader,out io.Writer) int {
 blocked:=func(reason string,preserve bool)int {m:=map[string]any{"reason":reason};if preserve {m["preserve"]=true};emit(out,cmd,"blocked",m);return 2}
 switch cmd {
 case "install-plan":
  if !scopePattern.MatchString(flags["--scope"]) {return blocked("invalid-scope",false)}
  root,e:=describeRoot(flags["--root"]);if e!="" {return blocked(e,false)}
  m:=map[string]any{"scope":flags["--scope"],"root":root,"enrollment_created":false,"prerequisites":[]string{"preauthorized-unused-root","native-held-identity","separate-worker-and-allocator","independent-permission-witness","protected-generation-store"}}
  if raw,ok:=flags["--state-root"];ok {
   path,e:=describeRoot(raw);if e!="" {return blocked(e,false)}
   if pathOverlap(root,path) {return blocked("pool-and-state-paths-must-be-disjoint",false)}
   m["protected_state_root"]=path;m["layout_verified"]=false
  }
  emit(out,cmd,"plan-only",m)
 case "legacy-import-plan":
  root,e:=describeRoot(flags["--root"]);if e!="" {return blocked(e,false)}
  emit(out,cmd,"not-managed",map[string]any{"root":root,"scanned":false,"enrolled":false,"reason":"existing-data-is-never-adopted-by-path"})
 case "doctor":
  // Historical compatibility key only: this executable has no Python dependency.
  emit(out,cmd,"diagnostic-only",map[string]any{"python_supported":true,"os_adapter_loaded":false,"installed_contract":false,"root_scanned":false})
 case "uninstall-plan":
  emit(out,cmd,"plan-only",map[string]any{"authority_changed":false,"archive_kept":true,"audit_kept":true,"steps":[]string{"stop-new-allocation","disable-local-opt-in","retain-protected-audit-and-archive"}})
 case "status","cleanup":
  if _,ok:=flags["--apply"];ok {
   emit(out,cmd,"blocked",map[string]any{"reason":"protected-native-adapter-not-enabled"});return 3
  }
  if raw,ok:=flags["--inspect-worktree"];ok {
   root,e:=describeRoot(raw);if e!="" {return blocked(e,true)}
   passed,m:=inspectWorktree(root)
   if passed {emit(out,cmd,"preserve",m);return 0}
   emit(out,cmd,"blocked",m);return 2
  }
  if _,ok:=flags["--config"];ok {
   digest,e:=candidateDigest(in);if e!="" {return blocked(e,false)}
   emit(out,cmd,"syntax-only",map[string]any{"config_sha256":digest,"witness_checked":false,"no_removal":true})
  }else{
   state:="available";if cmd=="cleanup" {state="dry-run-only"}
   emit(out,cmd,state,map[string]any{"platforms":map[string]any{"windows":"isolated-native-evidence","linux":"inspection-only","macos":"not-tested"}})
  }
 }
 return 0
}
