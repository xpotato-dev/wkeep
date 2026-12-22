package main

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "sort"
 "strconv"
 "strings"
 "unicode/utf16"
 "unicode/utf8"
)

var configKeys = []string{"schema","platform","opt_in","scope","epoch","root_id","allocator_sid","worker_sid","inspector_key_sha256"}
const installSchema = "xdg.workspace-install.v1"

func candidateDigest(in io.Reader)(string,string){
 b,e:=io.ReadAll(io.LimitReader(in,capConfig+1));if e!=nil{return "",e.Error()}
 if len(b)==0||len(b)>capConfig{return "","invalid size"}
 depth:=0;quoted,escaped:=false,false
 for _,c:=range b{
  if quoted{
   if escaped{escaped=false}else if c=='\\'{escaped=true}else if c=='"'{quoted=false}
  }else{
   switch c{
   case '"':quoted=true
   case '[','{': depth++;if depth>8{return "","excessive document depth"}
   case ']','}':depth--;if depth<0{return "","malformed document"}
   }
  }
 }
 if depth!=0||quoted||!utf8.Valid(b){return "","malformed document"}
 d:=json.NewDecoder(bytes.NewReader(b));d.UseNumber()
 v,e:=tokenValue(d)
 if e!=nil {
  if errors.Is(e,errDup){return "","duplicate field"}
  return "","malformed document"
 }
 if _,e=d.Token();!errors.Is(e,io.EOF){return "","malformed document"}
 o,ok:=v.(map[string]any)
 if !ok||len(o)!=len(configKeys){return "","invalid canonical document"}
 for _,k:=range configKeys{if _,ok:=o[k];!ok{return "","invalid canonical document"}}
 if canonical(o)!=string(b){return "","invalid canonical document"}
 actualSchema,ok:=o["schema"].(string); opt,okOpt:=o["opt_in"].(bool)
 if !ok||actualSchema!=installSchema||!okOpt||!opt{return "","install-contract-not-opted-in"}
 sum:=sha256.Sum256(b);return hex.EncodeToString(sum[:]),""
}
var errDup=errors.New("duplicate field")
var errInvalid=errors.New("malformed document")
func tokenValue(d *json.Decoder)(any,error){
 t,e:=d.Token();if e!=nil{return nil,e}
 switch t{
 case json.Delim('{'):
  obj:=map[string]any{}
  for d.More(){
   k,e:=d.Token();if e!=nil{return nil,e}
   key,ok:=k.(string);if !ok{return nil,errInvalid}
   v,e:=tokenValue(d);if e!=nil{return nil,e}
   if _,exists:=obj[key];exists{return nil,errDup}
   obj[key]=v
  }
  v,e:=d.Token();if e!=nil||v!=json.Delim('}'){return nil,errInvalid};return obj,nil
 case json.Delim('['):
  a:=[]any{}
  for d.More(){v,e:=tokenValue(d);if e!=nil{return nil,e};a=append(a,v)}
  v,e:=d.Token();if e!=nil||v!=json.Delim(']'){return nil,errInvalid};return a,nil
 default:
  if n,ok:=t.(json.Number);ok&& !strings.ContainsAny(string(n),".Ee")&&len(strings.TrimPrefix(string(n),"-"))>4300{return nil,errInvalid}
  return t,nil
 }
}

func canonical(v any)string{var s strings.Builder;writeValue(&s,v);return s.String()}
func writeValue(s *strings.Builder,v any){
 switch q:=v.(type){
 case nil:s.WriteString("null")
 case bool:s.WriteString(strconv.FormatBool(q))
 case string:asciiQuote(s,q)
 case json.Number:s.WriteString(canonNumber(string(q)))
 case []string:s.WriteByte('[');for i,n:=range q{if i>0{s.WriteByte(',')};asciiQuote(s,n)};s.WriteByte(']')
 case []any:s.WriteByte('[');for i,n:=range q{if i>0{s.WriteByte(',')};writeValue(s,n)};s.WriteByte(']')
 case map[string]any:
  keys:=make([]string,0,len(q));for k:=range q{keys=append(keys,k)};sort.Strings(keys)
  s.WriteByte('{');for i,k:=range keys{if i>0{s.WriteByte(',')};asciiQuote(s,k);s.WriteByte(':');writeValue(s,q[k])};s.WriteByte('}')
 default:panic("unsupported internal type")
 }
}

func canonNumber(n string)string{
 if !strings.ContainsAny(n,".Ee"){if n=="-0"{return "0"};return n}
 f,e:=strconv.ParseFloat(n,64)
 if e!=nil{return ""} // Nonfinite and invalid values cannot pass canonical comparison.
 exp:=strconv.FormatFloat(f,'e',-1,64)
 _,digits,_:=strings.Cut(exp,"e")
 i,e:=strconv.Atoi(digits);if e!=nil{return ""}
 if i < -4 || i >= 16{return exp}
 plain:=strconv.FormatFloat(f,'f',-1,64)
 if !strings.ContainsRune(plain,'.'){return plain+".0"}
 return plain
}

func asciiQuote(s *strings.Builder,v string){
 s.WriteByte('"')
 for _,r:=range v{
  switch r{
  case '"','\\':s.WriteByte('\\');s.WriteRune(r)
  case '\n':s.WriteString("\\n")
  case '\r':s.WriteString("\\r")
  case '\t':s.WriteString("\\t")
  case '\b':s.WriteString("\\b")
  case '\f':s.WriteString("\\f")
  default:
   switch{
   case r>=0x20&&r<=0x7e:s.WriteByte(byte(r))
   case r<=0xffff:fmt.Fprintf(s,"\\u%04x",r)
   default:h,l:=utf16.EncodeRune(r);fmt.Fprintf(s,"\\u%04x\\u%04x",h,l)
   }
  }
 }
 s.WriteByte('"')
}
