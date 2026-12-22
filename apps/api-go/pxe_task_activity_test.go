package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "testing"
 "time"

 "github.com/go-chi/chi/v5"
 "github.com/google/uuid"
 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

func TestPXEActivityPostgres(t *testing.T){
 dsn:=os.Getenv("REFORGE_TEST_POSTGRES_DSN");if dsn==""{t.Skip("requires dedicated PostgreSQL test database")}
 db,err:=gorm.Open(postgres.Open(dsn),&gorm.Config{});if err!=nil{t.Fatal(err)}
 if err:=db.AutoMigrate(&PXETask{},&AuditEvent{});err!=nil{t.Fatal(err)}
 app:=&App{db:db}
 ids:=[]string{uuid.NewString(),uuid.NewString()}
 actor:="pxe-test-"+uuid.NewString()
 t.Cleanup(func(){
  if err:=db.Where("id IN ?",ids).Delete(&PXETask{}).Error;err!=nil{t.Error(err)}
  if err:=db.Where("actor = ?",actor).Delete(&AuditEvent{}).Error;err!=nil{t.Error(err)}
 })
 for i,status:=range []string{"queued","running"}{
  if err:=db.Create(&PXETask{ID:ids[i],HostMAC:"02:00:00:00:00:01",Action:"install",SourceType:"gold",SourceID:"test-only",RequestedBy:actor,Status:status,CreatedAt:time.Now().UTC()}).Error;err!=nil{t.Fatal(err)}
 }
 router:=chi.NewRouter()
 router.Use(func(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  role:=r.Header.Get("Test-Role")
  next.ServeHTTP(w,r.WithContext(context.WithValue(r.Context(),userKey,&User{ID:actor,Username:actor,Role:role})))
 })})
 router.Get("/api/pxe/tasks",app.listPXETasks)
 router.Post("/api/pxe/tasks/{id}/cancel",app.cancelPXETask)
 do:=func(method,path,role string,want int)*httptest.ResponseRecorder{
  t.Helper()
  r:=httptest.NewRequest(method,path,nil);r.Header.Set("Test-Role",role)
  w:=httptest.NewRecorder();router.ServeHTTP(w,r)
  if w.Code!=want{t.Fatalf("%s %s returned %d want %d: %s",method,path,w.Code,want,w.Body)}
  return w
 }
 const root="/api/pxe/tasks"
 do(http.MethodGet,root,"user",403)
 do(http.MethodPost,root+"/"+ids[0]+"/cancel","user",403)
 var rows []PXETask
 w:=do(http.MethodGet,root,"admin",200)
 if err:=json.Unmarshal(w.Body.Bytes(),&rows);err!=nil{t.Fatal(err)}
 found:=map[string]string{}
 for _,row:=range rows{found[row.ID]=row.Status}
 if found[ids[0]]!="queued"||found[ids[1]]!="running"{t.Fatal("actual task statuses not returned")}
 do(http.MethodPost,root+"/not-a-uuid/cancel","admin",400)
 do(http.MethodPost,root+"/"+ids[1]+"/cancel","admin",409)
 do(http.MethodPost,root+"/"+ids[0]+"/cancel","admin",204)
 do(http.MethodPost,root+"/"+ids[0]+"/cancel","admin",409)
 var row PXETask
 if err:=db.First(&row,"id = ?",ids[0]).Error;err!=nil||row.Status!="canceled"{t.Fatalf("queued task not canceled: %+v %v",row,err)}
 row=PXETask{}
 if err:=db.First(&row,"id = ?",ids[1]).Error;err!=nil||row.Status!="running"{t.Fatalf("running task changed: %+v %v",row,err)}
}
