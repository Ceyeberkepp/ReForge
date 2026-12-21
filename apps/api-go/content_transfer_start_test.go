package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "testing"
)

func TestStartTransferValidatesCatalogBeforeStaging(t *testing.T){
 for _,kind:=range []string{"gold","iso","driver","software"}{
  ext:=map[string]string{"gold":".img","iso":".iso","driver":".zip","software":".msi"}[kind]
  for _,metadata:=range []string{"null","[]","{}",`{"name":" "}`,`{"name":123}`,`{"name":"`+strings.Repeat("x",161)+`"}`}{
   t.Run(kind+"/"+metadata[:min(len(metadata),12)],func(t *testing.T){
    app:=&App{cfg:Config{ContentRoot:t.TempDir()}}
    body,err:=json.Marshal(map[string]any{"kind":kind,"name":"test"+ext,"size":1,"metadata":json.RawMessage(metadata)})
    if err!=nil{t.Fatal(err)}
    r:=httptest.NewRequest(http.MethodPost,"/api/content-transfers",strings.NewReader(string(body)))
    r=r.WithContext(context.WithValue(r.Context(),userKey,&User{ID:"test-user",Role:"admin"}))
    w:=httptest.NewRecorder()
    app.startContentTransfer(w,r)
    if w.Code!=400{t.Fatalf("invalid metadata returned %d: %s",w.Code,w.Body)}
    if _,err:=os.Stat(app.transferRoot());!os.IsNotExist(err){t.Fatalf("invalid upload allocated staging: %v",err)}
   })
  }
 }
}
