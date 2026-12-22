package main

import (
 "context"
 "database/sql"
 "errors"
 "net/http"

 "gorm.io/gorm"
)

var (
 errQueueHostMissing=errors.New("one or more selected hosts no longer exist")
 errQueueHostActive=errors.New("a selected host already has an active deployment")
 errQueueStateChanged=errors.New("deployment state changed; reload and retry")
)

// The absence check and insert/retry must share SERIALIZABLE isolation.
// Concurrent admin requests may result in a database serialization error;
// fail closed rather than retrying without repeating the active-job check.
func guardDeploymentHosts(tx *gorm.DB,ids []string,except string)error{
 if err:=validateBatchHosts(ids);err!=nil{return err}
 var count int64
 if err:=tx.Model(&Host{}).Where("id IN ?",ids).Count(&count).Error;err!=nil{return err}
 if count!=int64(len(ids)){return errQueueHostMissing}
 q:=tx.Model(&DeploymentJob{}).Where("host_id IN ? AND status IN ?",ids,[]string{"queued","waiting","running"})
 if except!=""{q=q.Where("id <> ?",except)}
 if err:=q.Count(&count).Error;err!=nil{return err}
 if count!=0{return errQueueHostActive}
 return nil
}
func (a *App) queueDeploymentJobs(ctx context.Context,rows []DeploymentJob)error{
 ids:=make([]string,0,len(rows))
 for _,row:=range rows{ids=append(ids,row.HostID)}
 return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
  if err:=guardDeploymentHosts(tx,ids,"");err!=nil{return err}
  return tx.Create(&rows).Error
 },&sql.TxOptions{Isolation:sql.LevelSerializable})
}
func (a *App) retryQueuedDeployment(ctx context.Context,row DeploymentJob,status,step string,progress int)error{
 return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
  if err:=guardDeploymentHosts(tx,[]string{row.HostID},row.ID);err!=nil{return err}
  result:=tx.Model(&DeploymentJob{}).Where("id = ? AND status = ?",row.ID,row.Status).
   Updates(map[string]any{"status":status,"progress":progress,"current_step":step,"remote_image_hash":"","remote_image_expires":nil})
  if result.Error!=nil{return result.Error}
  if result.RowsAffected!=1{return errQueueStateChanged}
  return nil
 },&sql.TxOptions{Isolation:sql.LevelSerializable})
}
func writeDeploymentQueueError(w http.ResponseWriter,err error){
 switch {
 case errors.Is(err,errQueueHostMissing):writeJSON(w,404,map[string]string{"detail":errQueueHostMissing.Error()})
 case errors.Is(err,errQueueHostActive),errors.Is(err,errQueueStateChanged):writeJSON(w,409,map[string]string{"detail":err.Error()})
 default:writeJSON(w,503,map[string]string{"detail":"deployment queue transaction failed; refresh before retrying"})
 }
}
