package main

import (
 "crypto/sha256"
 "encoding/hex"
 "fmt"
 "io"
 "net/http"
 "os"
 "path/filepath"

 "github.com/go-chi/chi/v5"
)

// Hash committed chunks without buffering the complete image. The caller
// must hold the transfer stripe and recover any incomplete journal first.
func transferPrefixDigests(reader io.Reader,offset,size int64)([]string,error){
 if !validTransferOffset(offset,size)||size<=0||size>maxUploadBytes{return nil,fmt.Errorf("invalid transfer prefix")}
 digests:=[]string{}
 for remaining:=offset;remaining>0;{
  length:=min(remaining,transferChunkBytes)
  hash:=sha256.New()
  if _,err:=io.CopyN(hash,reader,length);err!=nil{return nil,err}
  digests=append(digests,hex.EncodeToString(hash.Sum(nil)))
  remaining-=length
 }
 return digests,nil
}

func (a *App) contentTransferPrefix(w http.ResponseWriter,r *http.Request){
 // Authorize before exposing contention or any digest.
 if _,_,ok:=a.openContentTransfer(w,r);!ok{return}
 id:=chi.URLParam(r,"id")
 lock:=transferMutex(id)
 if !lock.TryLock(){transferError(w,409,"transfer is busy; retry verification later");return}
 defer lock.Unlock()
 t,dir,ok:=a.openContentTransfer(w,r);if !ok{return}
 if receipt,err:=readTransferReceipt(dir,t.Size);err!=nil{uploadStorageError(w,err);return}else if receipt!=nil{transferError(w,409,"transfer already completed; refresh the catalog");return}
 if err:=recoverPendingChunk(dir,t.Size);err!=nil{uploadStorageError(w,err);return}
 f,err:=os.Open(filepath.Join(dir,"data"));if err!=nil{uploadStorageError(w,err);return};defer f.Close()
 info,err:=f.Stat()
 if err!=nil||!info.Mode().IsRegular()||!validTransferOffset(info.Size(),t.Size){transferError(w,409,"staged upload is unavailable");return}
 digests,err:=transferPrefixDigests(transferContextReader{r:r,reader:f},info.Size(),t.Size)
 if r.Context().Err()!=nil{return}
 if err!=nil{uploadStorageError(w,err);return}
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,200,map[string]any{"id":id,"name":t.Name,"size":t.Size,"offset":info.Size(),"chunk_size":transferChunkBytes,"digests":digests})
}
