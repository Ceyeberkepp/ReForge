package main

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "log/slog"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "testing"

 "github.com/go-chi/chi/v5"
 "github.com/google/uuid"
 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

// Real DB publication and real temporary disk bytes; no bootable image,
// physical device, or production server is touched.
func TestUploadFinalizationPostgres(t *testing.T){
 dsn:=os.Getenv("REFORGE_TEST_POSTGRES_DSN")
 if dsn==""{t.Skip("requires dedicated PostgreSQL test database")}
 db,err:=gorm.Open(postgres.Open(dsn),&gorm.Config{})
 if err!=nil{t.Fatal(err)}
 if err:=db.AutoMigrate(&GoldImage{},&AuditEvent{});err!=nil{t.Fatal(err)}
 app:=&App{db:db,cfg:Config{ContentRoot:t.TempDir()},log:slog.Default()}
 actor:="upload-test-"+uuid.NewString()
 t.Cleanup(func(){
  if err:=db.Where("name = ?",actor).Delete(&GoldImage{}).Error;err!=nil{t.Error(err)}
  if err:=db.Where("actor = ?",actor).Delete(&AuditEvent{}).Error;err!=nil{t.Error(err)}
 })
 router:=chi.NewRouter()
 router.Use(func(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  next.ServeHTTP(w,r.WithContext(context.WithValue(r.Context(),userKey,&User{ID:actor,Username:actor,Role:"admin"})))
 })})
 router.Post("/api/content-transfers",app.startContentTransfer)
 router.Put("/api/content-transfers/{id}",app.appendContentTransfer)
 router.Get("/api/content-transfers/{id}",app.contentTransferStatus)
 router.Post("/api/content-transfers/{id}/finish",app.finishContentTransfer)
 const root="/api/content-transfers"
 do:=func(method,path string,body []byte,want int)*httptest.ResponseRecorder{
  t.Helper()
  req:=httptest.NewRequest(method,path,bytes.NewReader(body))
  if method==http.MethodPut{req.Header.Set("Upload-Offset","0");req.Header.Set("Content-Type","application/octet-stream")}
  w:=httptest.NewRecorder();router.ServeHTTP(w,req)
  if w.Code!=want{t.Fatalf("%s %s: got %d want %d: %s",method,path,w.Code,want,w.Body)}
  return w
 }
 stage:=func(target string,data []byte)string{
  t.Helper()
  meta:=map[string]any{"name":actor,"os_name":"Windows test","sysprep_ready":true}
  if target!=""{meta=map[string]any{}}
  raw,err:=json.Marshal(map[string]any{"kind":"gold","name":"test-only.img","size":len(data),"metadata":meta,"target_id":target})
  if err!=nil{t.Fatal(err)}
  w:=do(http.MethodPost,root,raw,201)
  var session struct{ID string}
  if err:=json.Unmarshal(w.Body.Bytes(),&session);err!=nil||!canonicalTransferID(session.ID){t.Fatalf("bad session: %+v %v",session,err)}
  do(http.MethodPut,root+"/"+session.ID,data,200)
  return session.ID
 }
 finish:=func(id string,data []byte)transferReceipt{
  t.Helper()
  w:=do(http.MethodPost,root+"/"+id+"/finish",nil,201)
  var got transferReceipt
  if err:=json.Unmarshal(w.Body.Bytes(),&got);err!=nil{t.Fatal(err)}
  sum:=sha256.Sum256(data)
  if got.ID!=id||got.Size!=int64(len(data))||got.Checksum!=hex.EncodeToString(sum[:]){t.Fatalf("incorrect receipt: %+v",got)}
  actual,err:=os.ReadFile(got.Path)
  if err!=nil||!bytes.Equal(actual,data){t.Fatalf("published bytes differ: %v",err)}
  if _,err:=os.Stat(filepath.Join(app.transferRoot(),id,"data"));!os.IsNotExist(err){t.Fatalf("staging link still exists: %v",err)}
  return got
 }
 original:=[]byte("test original bytes")
 id:=stage("",original)
 first:=finish(id,original)
 if replay:=finish(id,original);replay!=first{t.Fatal("finish replay changed receipt")}
 var row GoldImage
 if err:=db.First(&row,"id = ?",id).Error;err!=nil||row.SysprepReady||row.ImagePath!=first.Path||row.Checksum!=first.Checksum{t.Fatalf("incorrect original catalog row: %+v %v",row,err)}
 if err:=db.Model(&row).Updates(map[string]any{"sysprep_ready":true,"notes":"keep unrelated metadata"}).Error;err!=nil{t.Fatal(err)}
 staleData,newData:=[]byte("stale replacement bytes"),[]byte("winning replacement bytes")
 stale,winner:=stage(id,staleData),stage(id,newData)
 replacement:=finish(winner,newData)
 do(http.MethodPost,root+"/"+stale+"/finish",nil,409)
 if replay:=finish(winner,newData);replay!=replacement{t.Fatal("replacement replay changed receipt")}
 if err:=db.First(&row,"id = ?",id).Error;err!=nil||row.ImagePath!=replacement.Path||row.Checksum!=replacement.Checksum||row.SysprepReady||row.Notes!="keep unrelated metadata"{t.Fatalf("replacement corrupted catalog: %+v %v",row,err)}
 if old,err:=os.ReadFile(first.Path);err!=nil||!bytes.Equal(old,original){t.Fatalf("original immutable bytes changed: %v",err)}
 var count int64
 if err:=db.Model(&GoldImage{}).Where("name = ?",actor).Count(&count).Error;err!=nil||count!=1{t.Fatalf("duplicate catalog rows: %d %v",count,err)}
}
