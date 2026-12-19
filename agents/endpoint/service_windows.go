//go:build windows

package main

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"

 "golang.org/x/sys/windows/svc"
)

const serviceName = "ReForgeEndpoint"

type pendingEnrollment struct {
 Server string `json:"server"`
 Token string `json:"token"`
}

func loadPendingEnrollment(path string) (pendingEnrollment,error) {
 var pending pendingEnrollment
 info,err:=os.Lstat(path)
 if err!=nil||!info.Mode().IsRegular()||info.Size()>8192{return pending,fmt.Errorf("private pending enrollment file required")}
 f,err:=os.Open(path)
 if err!=nil{return pending,err}
 defer f.Close()
 actual,err:=f.Stat()
 if err!=nil||!os.SameFile(info,actual){return pending,fmt.Errorf("pending enrollment file changed")}
 data,err:=io.ReadAll(io.LimitReader(f,8193))
 if err!=nil||len(data)>8192{return pending,fmt.Errorf("invalid pending enrollment file")}
 defer clear(data)
 dec:=json.NewDecoder(bytes.NewReader(data))
 dec.DisallowUnknownFields()
 if dec.Decode(&pending)!=nil||dec.Decode(new(any))!=io.EOF||pending.Token==""{return pendingEnrollment{},fmt.Errorf("invalid pending enrollment")}
 if _,err=serverURL(pending.Server);err!=nil{return pendingEnrollment{},err}
 return pending,nil
}

func runWindowsAgent(ctx context.Context,path string)error{
 if _,err:=os.Lstat(path);errors.Is(err,os.ErrNotExist){
  pendingPath:=path+".enroll"
  pending,err:=loadPendingEnrollment(pendingPath)
  if err!=nil{return err}
  // The installer creates this file inside the restricted service directory.
  // Delete the one-use credential before using it; retries require a new token.
  if err=os.Remove(pendingPath);err!=nil{return err}
  if err=enrollConfig(ctx,path,pending.Server,pending.Token);err!=nil{return err}
 }else if err!=nil{return err}
 return runContext(ctx,[]string{"run",path})
}

type endpointService struct{path string}
func (s endpointService) Execute(args []string,requests <-chan svc.ChangeRequest,changes chan<- svc.Status)(bool,uint32){
 changes<-svc.Status{State:svc.StartPending}
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 done:=make(chan error,1)
 go func(){done<-runWindowsAgent(ctx,s.path)}()
 running:=svc.Status{State:svc.Running,Accepts:svc.AcceptStop|svc.AcceptShutdown}
 changes<-running
 for{
  select{
  case err:=<-done:
   if err==nil{return false,0}
   var status *responseError
   if errors.As(err,&status)&&(status.status==http.StatusUnauthorized||status.status==http.StatusForbidden){return true,3}
   return true,1
  case req,ok:=<-requests:
   if !ok{cancel();<-done;return false,0}
   switch req.Cmd{
   case svc.Interrogate:changes<-running
   case svc.Stop,svc.Shutdown:
    changes<-svc.Status{State:svc.StopPending,WaitHint:25000}
    cancel()
    <-done
    return false,0
   }
  }
 }
}

func runService(path string)error{
 isService,err:=svc.IsWindowsService()
 if err!=nil{return err}
 if !isService{return fmt.Errorf("service mode requires the Windows Service Control Manager")}
 return svc.Run(serviceName,endpointService{path:path})
}
