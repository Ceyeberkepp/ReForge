package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/go-chi/chi/v5"
)

func TestTransferRequestsDoNotBlockOrRevealAnotherOwnersBusyTransfer(t *testing.T){
 app:=&App{cfg:Config{ContentRoot:t.TempDir()}}
 id:="4b6d39f2-02c5-44b4-b3e4-f8f1bd3358fd"
 dir:=filepath.Join(app.transferRoot(),id)
 if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
 raw,err:=json.Marshal(contentTransfer{Owner:"owner-a",Kind:"iso",Name:"image.iso",Size:1})
 if err!=nil{t.Fatal(err)}
 if err=os.WriteFile(filepath.Join(dir,"metadata"),raw,0600);err!=nil{t.Fatal(err)}
 lock:=transferMutex(id);lock.Lock();defer lock.Unlock()
 for _,handler:=range []http.HandlerFunc{app.contentTransferStatus,app.appendContentTransfer,app.finishContentTransfer}{
  for _,tc:=range []struct{owner string;want int}{{"owner-a",409},{"owner-b",404}}{
   r:=httptest.NewRequest(http.MethodGet,"/api/content-transfers/"+id,nil)
   route:=chi.NewRouteContext();route.URLParams.Add("id",id)
   ctx:=context.WithValue(r.Context(),chi.RouteCtxKey,route)
   r=r.WithContext(context.WithValue(ctx,userKey,&User{ID:tc.owner,Role:"admin"}))
   w:=httptest.NewRecorder()
   done:=make(chan struct{})
   go func(){handler(w,r);close(done)}()
   select{
   case <-done:
    if w.Code!=tc.want{t.Fatalf("owner %s: status %d, want %d",tc.owner,w.Code,tc.want)}
    if strings.Contains(w.Body.String(),"busy")!=(tc.want==409){t.Fatalf("wrong contention disclosure: %s",w.Body)}
   case <-time.After(time.Second):
    t.Fatal("transfer handler blocked on a busy stripe")
   }
  }
 }
}
