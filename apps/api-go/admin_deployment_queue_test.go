package main

import (
 "context"
 "errors"
 "os"
 "testing"
 "time"

 "github.com/google/uuid"
 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

// Runs against the disposable PostgreSQL service in CI, not a production DB.
func TestAdminDeploymentQueuePostgres(t *testing.T){
 dsn:=os.Getenv("REFORGE_TEST_POSTGRES_DSN")
 if dsn==""{t.Skip("requires dedicated PostgreSQL test database")}
 db,err:=gorm.Open(postgres.Open(dsn),&gorm.Config{})
 if err!=nil{t.Fatal(err)}
 if err:=db.AutoMigrate(&Host{},&DeploymentJob{});err!=nil{t.Fatal(err)}
 app:=&App{db:db}
 h1,h2:=uuid.NewString(),uuid.NewString()
 ids:=[]string{h1,h2}
 t.Cleanup(func(){
  if err:=db.Where("host_id IN ?",ids).Delete(&DeploymentJob{}).Error;err!=nil{t.Error(err)}
  if err:=db.Where("id IN ?",ids).Delete(&Host{}).Error;err!=nil{t.Error(err)}
 })
 for _,id:=range ids{
  if err:=db.Create(&Host{ID:id,Hostname:"queue-test-"+id}).Error;err!=nil{t.Fatal(err)}
 }
 ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second);defer cancel()
 job:=func(host string)DeploymentJob{return DeploymentJob{ID:uuid.NewString(),HostID:host,ImageID:"test-image",Status:"queued",CurrentStep:"Queued",OptionalSoftware:list(nil),CreatedAt:time.Now().UTC()}}
 start:=make(chan struct{});results:=make(chan error,2)
 for i:=0;i<2;i++{
  go func(){<-start;results<-app.queueDeploymentJobs(ctx,[]DeploymentJob{job(h1)})}()
 }
 close(start)
 successes:=0
 for i:=0;i<2;i++{if err:=<-results;err==nil{successes++}}
 if successes!=1{t.Fatalf("concurrent enqueue successes: %d, expected exactly one",successes)}
 if err:=app.queueDeploymentJobs(ctx,[]DeploymentJob{job(h1),job(h2)});!errors.Is(err,errQueueHostActive){t.Fatalf("expected active-host rejection, got %v",err)}
 var count int64
 if err:=db.Model(&DeploymentJob{}).Where("host_id = ?",h2).Count(&count).Error;err!=nil||count!=0{t.Fatalf("failed batch partially queued: %d %v",count,err)}
 retry:=job(h1);retry.Status="canceled"
 if err:=db.Create(&retry).Error;err!=nil{t.Fatal(err)}
 if err:=app.retryQueuedDeployment(ctx,retry,"queued","Queued",0);!errors.Is(err,errQueueHostActive){t.Fatalf("retry did not reject another active job: %v",err)}
 if err:=db.Model(&DeploymentJob{}).Where("host_id = ? AND status = ?",h1,"queued").Update("status","canceled").Error;err!=nil{t.Fatal(err)}
 if err:=app.retryQueuedDeployment(ctx,retry,"queued","Queued",0);err!=nil{t.Fatalf("retry should now succeed: %v",err)}
 if err:=app.queueDeploymentJobs(ctx,[]DeploymentJob{job(h2)});err!=nil{t.Fatalf("independent host should be queueable: %v",err)}
}
