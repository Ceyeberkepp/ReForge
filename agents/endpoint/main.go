package main

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "runtime"
 "strings"
 "time"
)
type config struct{Server string `json:"server"`;Credential string `json:"credential"`;HostID string `json:"host_id"`}
var client=&http.Client{Timeout:20*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
func serverURL(raw string)(string,error){
 u,e:=url.Parse(raw);if e!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.ForceQuery||u.Fragment!=""||u.RawPath!=""||(u.Path!=""&&u.Path!="/"){return "",fmt.Errorf("HTTPS server origin required")};return strings.TrimRight(u.String(),"/"),nil
}
type responseError struct{status int}
func (e *responseError) Error() string{return fmt.Sprintf("server returned HTTP %d",e.status)}
func post(server,path,credential string,payload,out any)error{return postContext(context.Background(),server,path,credential,payload,out)}
func postContext(ctx context.Context,server,path,credential string,payload,out any)error{
 b,e:=json.Marshal(payload);if e!=nil{return e};r,e:=http.NewRequestWithContext(ctx,"POST",server+path,bytes.NewReader(b));if e!=nil{return e};r.Header.Set("Content-Type","application/json");if credential!=""{r.Header.Set("Authorization","Bearer "+credential)}
 res,e:=client.Do(r);if e!=nil{return e};defer res.Body.Close();if res.StatusCode<200||res.StatusCode>=300{return &responseError{status:res.StatusCode}}
 body,e:=io.ReadAll(io.LimitReader(res.Body,65537));if e!=nil{return e}
 if len(body)>65536{return fmt.Errorf("agent response exceeds size limit")}
 return json.Unmarshal(body,out)
}
type checkInResponse struct {
 Ok bool `json:"ok"`
 CheckInSeconds int `json:"check_in_seconds"`
}
func checkIn(server,credential string,payload any) (time.Duration,error) {
 return checkInContext(context.Background(),server,credential,payload)
}
func checkInContext(ctx context.Context,server,credential string,payload any) (time.Duration,error) {
 var out checkInResponse
 if err:=postContext(ctx,server,"/api/agents/check-in",credential,payload,&out);err!=nil{return 0,err}
 if !out.Ok{return 0,fmt.Errorf("server did not acknowledge check-in")}
 // Bound server-controlled intervals to prevent excessive polling or indefinite silence.
 if out.CheckInSeconds<30||out.CheckInSeconds>300{return time.Minute,nil}
 return time.Duration(out.CheckInSeconds)*time.Second,nil
}
func enrollConfig(ctx context.Context,path,origin,token string)error{
 server,e:=serverURL(origin);if e!=nil{return e}
 if token==""{return fmt.Errorf("enrollment token required")}
  f,e:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if e!=nil{return e};defer f.Close()
  var c config;c.Server=server
  complete:=false
  defer func(){if !complete{f.Close();os.Remove(path)}}()
  if e=postContext(ctx,server,"/api/agents/enroll","",map[string]string{"token":token},&c);e!=nil{return e}
  if c.Credential==""||c.HostID==""{return fmt.Errorf("incomplete enrollment response")}
  c.Server=server
  plain,e:=json.Marshal(c);if e!=nil{return e}
  protected,e:=protectConfig(plain);if e!=nil{return e}
  if _,e=f.Write(protected);e!=nil{return e}
  if e=f.Sync();e!=nil{return e}
  if e=f.Close();e!=nil{return e}
  complete=true;return nil
}
func runContext(ctx context.Context,args []string)error{
 if len(args)!=2{return fmt.Errorf("usage: reforge-agent enroll|run|service CONFIG_PATH")}
 mode,path:=args[0],args[1]
 if mode=="enroll"{return enrollConfig(ctx,path,os.Getenv("REFORGE_SERVER"),os.Getenv("REFORGE_ENROLLMENT_TOKEN"))}
 if mode=="service"{return runService(path)}
 if mode!="run"{return fmt.Errorf("unknown mode")}
 f,e:=os.Open(path);if e!=nil{return e};info,e:=f.Stat();if e!=nil{f.Close();return e};if !info.Mode().IsRegular()||(runtime.GOOS!="windows"&&info.Mode().Perm()&0077!=0){f.Close();return fmt.Errorf("agent configuration must be private")}
 if info.Size()>8192{f.Close();return fmt.Errorf("agent configuration exceeds size limit")}
 raw,e:=io.ReadAll(io.LimitReader(f,8193));f.Close();if e!=nil{return e}
 if len(raw)>8192{return fmt.Errorf("agent configuration exceeds size limit")}
 plain,e:=unprotectConfig(raw);if e!=nil{return e}
 var c config
 decoder:=json.NewDecoder(bytes.NewReader(plain));decoder.DisallowUnknownFields()
 e=decoder.Decode(&c)
 if e==nil&&decoder.Decode(new(any))!=io.EOF{e=fmt.Errorf("unexpected trailing configuration data")}
 if e!=nil{return e}
 server,e:=serverURL(c.Server);if e!=nil{return e};if c.Credential==""||c.HostID==""{return fmt.Errorf("incomplete agent configuration")}
 for{if ctx.Err()!=nil{return nil};hostname,e:=os.Hostname();if e!=nil{return e};delay,e:=checkInContext(ctx,server,c.Credential,map[string]any{"os":runtime.GOOS,"architecture":runtime.GOARCH,"hostname":hostname,"cpu_count":runtime.NumCPU(),"version":"0.1.0"})
 if e!=nil{
  if ctx.Err()!=nil{return nil}
  var status *responseError
  if errors.As(e,&status)&&(status.status==http.StatusUnauthorized||status.status==http.StatusForbidden){return fmt.Errorf("agent credential rejected; administrator must verify enrollment: %w",e)}
  fmt.Fprintln(os.Stderr,"check-in failed:",e);delay=time.Minute
 }else{fmt.Println("inventory check-in accepted")};timer:=time.NewTimer(delay);select{case <-ctx.Done():timer.Stop();return nil;case <-timer.C:}}
}
func main(){
 if e:=runContext(context.Background(),os.Args[1:]);e!=nil{
  fmt.Fprintln(os.Stderr,e)
  var status *responseError
  if errors.As(e,&status)&&(status.status==http.StatusUnauthorized||status.status==http.StatusForbidden){os.Exit(3)}
  os.Exit(1)
 }
}
