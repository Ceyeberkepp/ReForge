//go:build windows

package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestPendingEnrollmentRejectsTrailingData(t *testing.T){
 path:=filepath.Join(t.TempDir(),"config.enroll")
 if err:=os.WriteFile(path,[]byte(`{"server":"https://example.test","token":"token"} {}`),0600);err!=nil{t.Fatal(err)}
 if _,err:=loadPendingEnrollment(path);err==nil{t.Fatal("accepted trailing data")}
}

func TestWindowsServiceEnrollmentAndStop(t *testing.T){
 checked:=make(chan struct{},1)
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/api/agents/enroll":json.NewEncoder(w).Encode(map[string]string{"credential":"test-credential","host_id":"test-host"})
  case "/api/agents/check-in":
   if r.Header.Get("Authorization")!="Bearer test-credential"{t.Error("missing enrolled credential")}
   json.NewEncoder(w).Encode(map[string]any{"ok":true,"check_in_seconds":60})
   select{case checked<-struct{}{}:default:}
  default:t.Error("unexpected endpoint");w.WriteHeader(404)
  }
 }))
 defer server.Close()
 old:=client;client=server.Client();defer func(){client=old}()
 path:=filepath.Join(t.TempDir(),"config.dpapi")
 pending,_:=json.Marshal(pendingEnrollment{Server:server.URL,Token:"test-token"})
 if err:=os.WriteFile(path+".enroll",pending,0600);err!=nil{t.Fatal(err)}
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
 defer cancel()
 done:=make(chan error,1)
 go func(){done<-runWindowsAgent(ctx,path)}()
 select{case <-checked:cancel();case err:=<-done:t.Fatalf("agent exited before check-in: %v",err);case <-ctx.Done():t.Fatal("agent did not check in")}
 select{case err:=<-done:if err!=nil{t.Fatal(err)};case <-time.After(2*time.Second):t.Fatal("agent did not stop promptly")}
 if _,err:=os.Stat(path+".enroll");!os.IsNotExist(err){t.Fatal("pending enrollment file was not removed")}
 raw,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 if _,err=unprotectConfig(raw);err!=nil{t.Fatal("protected config cannot be read by same identity")}
}
