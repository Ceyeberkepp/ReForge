package main

import (
 "net/http"

 "github.com/go-chi/chi/v5"
 "github.com/google/uuid"
)

const pxeTaskListLimit=100

// PXE tasks are separate from admin deployment jobs and do not expose
// execution progress until an authenticated imaging node reports it.
func(a *App) listPXETasks(w http.ResponseWriter,r *http.Request){
 if !a.requireAdminPermission(w,r,"deployments.read"){return}
 rows:=[]PXETask{}
 if err:=a.db.WithContext(r.Context()).Order("created_at desc, id desc").Limit(pxeTaskListLimit).Find(&rows).Error;err!=nil{
  writeJSON(w,503,map[string]string{"detail":"PXE task activity unavailable"});return
 }
 writeJSON(w,200,rows)
}

// Only unclaimed queued tasks can be canceled. Never imply that a running
// imaging operation was interrupted without an executor handshake.
func(a *App) cancelPXETask(w http.ResponseWriter,r *http.Request){
 if !a.requireAdminPermission(w,r,"deployments.control"){return}
 id:=chi.URLParam(r,"id")
 parsed,err:=uuid.Parse(id)
 if err!=nil||parsed.String()!=id{writeJSON(w,400,map[string]string{"detail":"invalid PXE task ID"});return}
 result:=a.db.WithContext(r.Context()).Model(&PXETask{}).Where("id = ? AND status = ?",id,"queued").Update("status","canceled")
 if result.Error!=nil{writeJSON(w,503,map[string]string{"detail":"PXE task cancellation failed"});return}
 if result.RowsAffected!=1{writeJSON(w,409,map[string]string{"detail":"task no longer queued; refresh activity"});return}
 a.audit(r,"cancel","pxe-task",id,true,"")
 w.WriteHeader(204)
}
