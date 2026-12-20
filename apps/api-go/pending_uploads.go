package main

import (
 "encoding/json"
 "net/http"
 "os"
 "path/filepath"
 "sort"
 "strconv"
 "time"
)

type pendingUpload struct{
 ID string `json:"id"`
 Name string `json:"name"`
 Kind string `json:"kind"`
 TargetID string `json:"target_id,omitempty"`
 Size int64 `json:"size"`
 Offset *int64 `json:"offset"`
 State string `json:"state"`
 LastModified *time.Time `json:"last_modified,omitempty"`
}

// Metadata is immutable after creation; it is safe to read while a chunk
// holds the transfer stripe. Never expose a different owner's name or ID.
func inspectPendingUpload(root,id,owner,kind string)*pendingUpload{
 if !canonicalTransferID(id){return nil}
 dir:=filepath.Join(root,id)
 var t contentTransfer
 raw,err:=os.ReadFile(filepath.Join(dir,"metadata"))
 if err!=nil||json.Unmarshal(raw,&t)!=nil||t.Owner!=owner||t.Kind!=kind||t.Size<=0||t.Size>maxUploadBytes{return nil}
 row:=&pendingUpload{ID:id,Name:t.Name,Kind:t.Kind,TargetID:t.TargetID,Size:t.Size,State:"busy"}
 lock:=transferMutex(id)
 if !lock.TryLock(){return row}
 defer lock.Unlock()
 // Cancellation may have removed the directory while the lock was acquired.
 if _,err=os.Stat(filepath.Join(dir,"metadata"));err!=nil{return nil}
 receipt,err:=readTransferReceipt(dir,t.Size)
 if receipt!=nil{return nil}
 row.State="unavailable"
 if err!=nil{return row}
 info,err:=os.Lstat(filepath.Join(dir,"data"))
 if err!=nil||!info.Mode().IsRegular(){return row}
 modified:=info.ModTime().UTC();row.LastModified=&modified
 offset:=info.Size()
 // An interrupted write may have bytes beyond the last durable boundary.
 // Listing is read-only; the status/append operation performs recovery.
 marker,err:=os.ReadFile(filepath.Join(dir,"pending"))
 if err==nil{
  offset,err=strconv.ParseInt(string(marker),10,64)
  if err!=nil||!validTransferOffset(offset,t.Size)||offset==t.Size||info.Size()<offset||info.Size()>offset+min(transferChunkBytes,t.Size-offset){return row}
 }else if !os.IsNotExist(err){return row}
 if !validTransferOffset(offset,t.Size){return row}
 row.Offset=&offset
 row.State="paused"
 if offset==t.Size{row.State="ready"}
 return row
}

func (a *App) listPendingUploads(w http.ResponseWriter,r *http.Request){
 kind:=r.URL.Query().Get("kind")
 permission:=uploadPermission(kind)
 if permission==""{transferError(w,400,"invalid upload kind");return}
 if !a.requireAdminPermission(w,r,permission){return}
 u:=a.currentUser(r)
 if u==nil{transferError(w,401,"authentication required");return}
 rows:=[]pendingUpload{}
 w.Header().Set("Cache-Control","no-store")
 entries,err:=os.ReadDir(a.transferRoot())
 if os.IsNotExist(err){writeJSON(w,200,rows);return}
 if err!=nil{uploadStorageError(w,err);return}
 for _,entry:=range entries{
  if !entry.IsDir(){continue}
  if row:=inspectPendingUpload(a.transferRoot(),entry.Name(),u.ID,kind);row!=nil{rows=append(rows,*row)}
 }
 sort.Slice(rows,func(i,j int)bool{return rows[i].ID<rows[j].ID})
 writeJSON(w,200,rows)
}
