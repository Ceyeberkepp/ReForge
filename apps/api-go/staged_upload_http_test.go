package main

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strconv"
 "strings"
 "testing"

 "github.com/go-chi/chi/v5"
)

// Exercise real HTTP handlers and on-disk staging, including an interrupted
// chunk and a retransmitted acknowledged offset. No database or deployable
// image is created: the test cancels the deliberately synthetic staging file.
func TestStagedUploadHTTPRecovery(t *testing.T){
 app:=&App{cfg:Config{ContentRoot:t.TempDir()}}
 router:=chi.NewRouter()
 router.Use(func(next http.Handler)http.Handler{
  return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   next.ServeHTTP(w,r.WithContext(context.WithValue(r.Context(),userKey,&User{ID:"lab-test",Role:"admin"})))
  })
 })
 router.Post("/api/content-transfers",app.startContentTransfer)
 router.Get("/api/content-transfers/{id}",app.contentTransferStatus)
 router.Put("/api/content-transfers/{id}",app.appendContentTransfer)
 router.Get("/api/content-transfers/{id}/prefix",app.contentTransferPrefix)
 router.Delete("/api/content-transfers/{id}",app.cancelContentTransfer)
 do:=func(method,path string,body io.Reader,offset,length int64,want int)*httptest.ResponseRecorder{
  t.Helper()
  r:=httptest.NewRequest(method,path,body)
  if method==http.MethodPut{
   r.Header.Set("Upload-Offset",strconv.FormatInt(offset,10))
   r.Header.Set("Content-Type","application/octet-stream")
   r.ContentLength=length
  }
  w:=httptest.NewRecorder();router.ServeHTTP(w,r)
  if w.Code!=want{t.Fatalf("%s %s: %d want %d: %s",method,path,w.Code,want,w.Body)}
  return w
 }
 first:=bytes.Repeat([]byte{0x5a},int(transferChunkBytes))
 tail:=[]byte("final-test-bytes")
 size:=int64(len(first)+len(tail))
 root:="/api/content-transfers"
 created:=do(http.MethodPost,root,strings.NewReader(fmt.Sprintf(`{"kind":"iso","name":"qa-only.iso","size":%d,"metadata":{"name":"QA staging only","enabled":false}}`,size)),0,0,201)
 var session struct{ID string;Offset int64;ChunkSize int64 `json:"chunk_size"`}
 if err:=json.Unmarshal(created.Body.Bytes(),&session);err!=nil||!canonicalTransferID(session.ID)||session.Offset!=0||session.ChunkSize!=transferChunkBytes{t.Fatalf("invalid session: %+v %v",session,err)}
 path:=root+"/"+session.ID
 offsetOf:=func(w *httptest.ResponseRecorder)int64{
  t.Helper()
  var state struct{Offset int64}
  if err:=json.Unmarshal(w.Body.Bytes(),&state);err!=nil{t.Fatal(err)}
  return state.Offset
 }
 // Advertise a full chunk but disconnect after a small prefix.
 do(http.MethodPut,path,bytes.NewReader(first[:1024]),0,transferChunkBytes,400)
 if got:=offsetOf(do(http.MethodGet,path,nil,0,0,200));got!=0{t.Fatalf("partial chunk advanced offset: %d",got)}
 if got:=offsetOf(do(http.MethodPut,path,bytes.NewReader(first),0,transferChunkBytes,200));got!=transferChunkBytes{t.Fatalf("first chunk offset: %d",got)}
 // A lost response must not append the same chunk again.
 if got:=offsetOf(do(http.MethodPut,path,bytes.NewReader(first),0,transferChunkBytes,409));got!=transferChunkBytes{t.Fatalf("stale offset response: %d",got)}
 if got:=offsetOf(do(http.MethodPut,path,bytes.NewReader(tail),transferChunkBytes,int64(len(tail)),200));got!=size{t.Fatalf("final offset: %d",got)}
 var prefix struct{Offset int64;Digests []string}
 w:=do(http.MethodGet,path+"/prefix",nil,0,0,200)
 if err:=json.Unmarshal(w.Body.Bytes(),&prefix);err!=nil{t.Fatal(err)}
 a,b:=sha256.Sum256(first),sha256.Sum256(tail)
 if prefix.Offset!=size||len(prefix.Digests)!=2||prefix.Digests[0]!=hex.EncodeToString(a[:])||prefix.Digests[1]!=hex.EncodeToString(b[:]){t.Fatalf("staged digest mismatch: %+v",prefix)}
 info,err:=os.Stat(filepath.Join(app.transferRoot(),session.ID,"data"))
 if err!=nil||info.Size()!=size{t.Fatalf("staged file size: %v %v",info,err)}
 do(http.MethodDelete,path,nil,0,0,204)
 if _,err:=os.Stat(filepath.Join(app.transferRoot(),session.ID));!os.IsNotExist(err){t.Fatalf("staged files retained after cancellation: %v",err)}
 do(http.MethodGet,path,nil,0,0,404)
}
