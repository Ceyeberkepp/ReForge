package main

import (
 "encoding/json"
 "bytes"
 "fmt"
 "hash/fnv"
 "io"
 "crypto/sha256"
 "encoding/hex"
 "net/http"
 "os"
 "path/filepath"
 "strconv"
 "sync"
 "time"

 "github.com/go-chi/chi/v5"
 "github.com/google/uuid"
)

const transferChunkBytes int64 = 16 << 20
// Creation and quota accounting are serialized, but network IO is not.
var transferCreationLock sync.Mutex
var transferStripes [256]sync.Mutex

func canonicalTransferID(id string) bool {
 parsed,err:=uuid.Parse(id)
 return err==nil&&parsed.String()==id
}

func transferMutex(id string) *sync.Mutex {
 h:=fnv.New32a()
 _,_=h.Write([]byte(id))
 return &transferStripes[h.Sum32()%uint32(len(transferStripes))]
}

type contentTransfer struct {
 Owner string
 Kind string
 Name string
 Size int64
 Metadata json.RawMessage
 TargetID string `json:"target_id,omitempty"`
 PreviousPath string `json:"previous_path,omitempty"`
 PreviousChecksum string `json:"previous_checksum,omitempty"`
}

func transferError(w http.ResponseWriter, status int, detail string) {
 writeJSON(w,status,map[string]string{"detail":detail})
}
func (a *App) transferRoot() string { return filepath.Join(a.cfg.ContentRoot,".transfers") }
func (a *App) startContentTransfer(w http.ResponseWriter,r *http.Request) {
 var t contentTransfer
 decoder:=json.NewDecoder(http.MaxBytesReader(w,r.Body,128<<10))
 if decoder.Decode(&t)!=nil || decoder.Decode(new(any))!=io.EOF || len(t.Metadata)==0 || len(t.Metadata)>65536 || !json.Valid(t.Metadata) || t.Size<=0 || t.Size>maxUploadBytes || len(t.Name)>160 || !allowedUploadExt(t.Kind,sanitizeUploadName(t.Name)) || uploadPermission(t.Kind)=="" {
  transferError(w,400,"invalid content transfer metadata, file type or size");return
 }
 if !a.requireAdminPermission(w,r,uploadPermission(t.Kind)){return}
 u:=a.currentUser(r);if u==nil{transferError(w,401,"authentication required");return};t.Owner=u.ID
 // Snapshot fields are server-owned, never accepted from a client.
 t.PreviousPath="";t.PreviousChecksum=""
 if t.TargetID!=""{
  if !canonicalTransferID(t.TargetID){transferError(w,400,"invalid replacement target");return}
  var err error
  t.PreviousPath,t.PreviousChecksum,err=a.replacementSource(t.Kind,t.TargetID)
  if err!=nil{transferError(w,404,"replacement target not found");return}
 }else{
  // Reject invalid new-catalog metadata before allocating staging or receiving bytes.
  // Replacements use existing catalog metadata and deliberately accept an empty object.
  if _,_,ok:=prepareUploadCatalog(w,t.Kind,t.Metadata);!ok{return}
 }
 transferCreationLock.Lock();defer transferCreationLock.Unlock()
 root:=a.transferRoot()
 if err:=os.MkdirAll(root,0700);err!=nil{uploadStorageError(w,err);return}
 entries,err:=os.ReadDir(root);if err!=nil{uploadStorageError(w,err);return}
 // Limit staging sessions globally; expire abandoned sessions after seven days.
 count:=0
 for _,e:=range entries{
  if _,err:=uuid.Parse(e.Name());err!=nil||!e.IsDir(){continue}
  dir:=filepath.Join(root,e.Name())
  lock:=transferMutex(e.Name())
  // Never wait for or remove an active transfer during quota accounting.
  if lock.TryLock(){
   expired:=transferExpired(dir,time.Now())
   removed:=expired&&os.RemoveAll(dir)==nil
   receipt,_:=readTransferReceipt(dir,0)
   lock.Unlock()
   if removed||receipt!=nil{continue}
  }
  count++
 }
 if count>=32{transferError(w,429,"too many pending uploads; cancel unused transfers");return}
 id:=uuid.NewString();dir:=filepath.Join(root,id)
 if err:=os.Mkdir(dir,0700);err!=nil{uploadStorageError(w,err);return}
 b,err:=json.Marshal(t);if err==nil{err=writeNewTransferFile(filepath.Join(dir,"metadata"),b)}
 if err==nil{err=writeNewTransferFile(filepath.Join(dir,"data"),nil)}
 if err==nil{err=syncTransferDir(dir)}
 if err==nil{err=syncTransferDir(root)}
 if err==nil{err=syncTransferDir(filepath.Dir(root))}
 if err!=nil{_ = os.RemoveAll(dir);uploadStorageError(w,err);return}
 writeJSON(w,201,map[string]any{"id":id,"offset":0,"chunk_size":transferChunkBytes})
}
// Persist session files before acknowledging creation so a restart can resume them.
func writeNewTransferFile(path string, data []byte) error {
 f,err:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
 if err!=nil{return err}
 _,err=f.Write(data)
 if err==nil{err=f.Sync()}
 closeErr:=f.Close()
 if err==nil{err=closeErr}
 return err
}
func (a *App) openContentTransfer(w http.ResponseWriter,r *http.Request)(contentTransfer,string,bool){
 var t contentTransfer
 id:=chi.URLParam(r,"id");parsed,err:=uuid.Parse(id);if err!=nil||parsed.String()!=id{transferError(w,404,"transfer not found");return t,"",false}
 dir:=filepath.Join(a.transferRoot(),id)
 b,err:=os.ReadFile(filepath.Join(dir,"metadata"))
 if err!=nil||json.Unmarshal(b,&t)!=nil{transferError(w,404,"transfer not found");return t,"",false}
 u:=a.currentUser(r);if u==nil||u.ID!=t.Owner{transferError(w,404,"transfer not found");return t,"",false}
 if uploadPermission(t.Kind)==""||!a.requireAdminPermission(w,r,uploadPermission(t.Kind)){return t,"",false}
 return t,dir,true
}
// A partial non-final chunk cannot be a committed resume boundary.
func validTransferOffset(offset, size int64) bool {
 return offset >= 0 && offset <= size && (offset == size || offset%transferChunkBytes == 0)
}
// A durable intent precedes every chunk write. Recovery discards only bytes
// beyond the last acknowledged offset, never a published image.
func syncTransferDir(dir string) error {
 d,err:=os.Open(dir);if err!=nil{return err};defer d.Close()
 return d.Sync()
}
func recoverPendingChunk(dir string,size int64) error {
 marker:=filepath.Join(dir,"pending")
 b,err:=os.ReadFile(marker)
 if os.IsNotExist(err){return syncTransferDir(dir)}
 if err!=nil{return err}
 offset,err:=strconv.ParseInt(string(b),10,64)
 if err!=nil||!validTransferOffset(offset,size)||offset==size{return fmt.Errorf("invalid pending chunk journal")}
 f,err:=os.OpenFile(filepath.Join(dir,"data"),os.O_WRONLY,0600);if err!=nil{return err};defer f.Close()
 info,err:=f.Stat();if err!=nil{return err}
 if info.Size()<offset||info.Size()>offset+min(transferChunkBytes,size-offset){return fmt.Errorf("invalid pending chunk size")}
 if err=f.Truncate(offset);err!=nil{return err}
 if err=f.Sync();err!=nil{return err}
 if err=os.Remove(marker);err!=nil{return err}
 return syncTransferDir(dir)
}
func beginPendingChunk(dir string,offset int64) error {
 tmp:=filepath.Join(dir,"pending.tmp")
 f,err:=os.OpenFile(tmp,os.O_WRONLY|os.O_CREATE|os.O_TRUNC,0600);if err!=nil{return err}
 _,err=f.WriteString(strconv.FormatInt(offset,10))
 if err==nil{err=f.Sync()}
 closeErr:=f.Close();if err==nil{err=closeErr};if err!=nil{return err}
 if err=os.Rename(tmp,filepath.Join(dir,"pending"));err!=nil{return err}
 return syncTransferDir(dir)
}
type transferReceipt struct {
 ID string `json:"id"`
 Path string `json:"path"`
 Checksum string `json:"checksum"`
 Size int64 `json:"size"`
}
func readTransferReceipt(dir string,size int64)(*transferReceipt,error){
 b,err:=os.ReadFile(filepath.Join(dir,"receipt"))
 if os.IsNotExist(err){return nil,nil}
 if err!=nil{return nil,err}
 var receipt transferReceipt
 if json.Unmarshal(b,&receipt)!=nil||receipt.ID!=filepath.Base(dir)||receipt.Path==""||receipt.Size<=0||(size>0&&receipt.Size!=size)||len(receipt.Checksum)!=64{return nil,fmt.Errorf("invalid transfer completion receipt")}
 if _,err=hex.DecodeString(receipt.Checksum);err!=nil{return nil,err}
 return &receipt,nil
}
func saveTransferReceipt(dir string,receipt transferReceipt)error{
 tmp:=filepath.Join(dir,"receipt.tmp")
 if err:=os.Remove(tmp);err!=nil&&!os.IsNotExist(err){return err}
 b,err:=json.Marshal(receipt);if err!=nil{return err}
 if err=writeNewTransferFile(tmp,b);err!=nil{return err}
 if err=os.Rename(tmp,filepath.Join(dir,"receipt"));err!=nil{return err}
 return syncTransferDir(dir)
}

func (a *App) contentTransferStatus(w http.ResponseWriter,r *http.Request){
 // Check ownership before revealing contention; a long hash or chunk must
 // not leave competing requests waiting indefinitely on a shared stripe.
 if _,_,ok:=a.openContentTransfer(w,r);!ok{return}
 lock:=transferMutex(chi.URLParam(r,"id"))
 if !lock.TryLock(){transferError(w,409,"transfer is busy; retry later");return}
 defer lock.Unlock()
 t,dir,ok:=a.openContentTransfer(w,r);if !ok{return}
 if receipt,err:=readTransferReceipt(dir,t.Size);err!=nil{uploadStorageError(w,err);return}else if receipt!=nil{writeJSON(w,200,map[string]any{"offset":receipt.Size,"size":receipt.Size,"completed":true,"result":receipt});return}
 if err:=recoverPendingChunk(dir,t.Size);err!=nil{uploadStorageError(w,err);return}
 info,err:=os.Stat(filepath.Join(dir,"data"));if err!=nil{uploadStorageError(w,err);return}
 if !validTransferOffset(info.Size(),t.Size){transferError(w,409,"staged upload has an incomplete chunk; cancel and restart");return}
 writeJSON(w,200,map[string]any{"offset":info.Size(),"size":t.Size})
}
func (a *App) appendContentTransfer(w http.ResponseWriter,r *http.Request){
 // Check ownership before revealing contention; a long hash or chunk must
 // not leave competing requests waiting indefinitely on a shared stripe.
 if _,_,ok:=a.openContentTransfer(w,r);!ok{return}
 lock:=transferMutex(chi.URLParam(r,"id"))
 if !lock.TryLock(){transferError(w,409,"transfer is busy; retry later");return}
 defer lock.Unlock()
 t,dir,ok:=a.openContentTransfer(w,r);if !ok{return}
 if receipt,err:=readTransferReceipt(dir,t.Size);err!=nil{uploadStorageError(w,err);return}else if receipt!=nil{transferError(w,409,"transfer already completed");return}
 if err:=recoverPendingChunk(dir,t.Size);err!=nil{uploadStorageError(w,err);return}
 offset,err:=strconv.ParseInt(r.Header.Get("Upload-Offset"),10,64)
 if err!=nil||offset<0{transferError(w,400,"invalid upload offset");return}
 f,err:=os.OpenFile(filepath.Join(dir,"data"),os.O_WRONLY,0600);if err!=nil{uploadStorageError(w,err);return};defer f.Close()
 info,err:=f.Stat();if err!=nil{uploadStorageError(w,err);return}
 if !validTransferOffset(info.Size(),t.Size){transferError(w,409,"staged upload has an incomplete chunk; cancel and restart");return}
 if offset!=info.Size(){writeJSON(w,409,map[string]any{"detail":"upload offset changed","offset":info.Size()});return}
 expected:=min(transferChunkBytes,t.Size-offset)
 if expected<=0||r.ContentLength!=expected{transferError(w,400,"invalid chunk length");return}
 if _,err=f.Seek(offset,io.SeekStart);err!=nil{uploadStorageError(w,err);return}
 if err:=beginPendingChunk(dir,offset);err!=nil{uploadStorageError(w,err);return}
 r.Body=http.MaxBytesReader(w,r.Body,expected)
 n,err:=io.Copy(f,r.Body)
 if err==nil&&n==expected{err=f.Sync()}
 if err!=nil||n!=expected||r.Context().Err()!=nil{
  if rollback:=f.Truncate(offset);rollback!=nil{uploadStorageError(w,rollback);return}
  if rollback:=f.Sync();rollback!=nil{uploadStorageError(w,rollback);return}
  if err!=nil{uploadStorageError(w,err)}else{transferError(w,400,"incomplete chunk")};return
 }
 if err:=os.Remove(filepath.Join(dir,"pending"));err!=nil{uploadStorageError(w,err);return}
 if err:=syncTransferDir(dir);err!=nil{uploadStorageError(w,err);return}
 writeJSON(w,200,map[string]any{"offset":offset+n})
}
// Stop hashing large staged images promptly when the finalization request is canceled.
type transferContextReader struct {
 r *http.Request
 reader io.Reader
}
func (c transferContextReader) Read(p []byte)(int,error){
 if err:=c.r.Context().Err();err!=nil{return 0,err}
 return c.reader.Read(p)
}
// Buffer the small catalog response until its completion receipt is durable.
type transferResponse struct{header http.Header;status int;body bytes.Buffer}
func (w *transferResponse) Header()http.Header{return w.header}
func (w *transferResponse) WriteHeader(s int){w.status=s}
func (w *transferResponse) Write(b []byte)(int,error){if w.status==0{w.status=200};return w.body.Write(b)}
func (a *App) finishContentTransfer(w http.ResponseWriter,r *http.Request){
 // Check ownership before revealing contention; a long hash or chunk must
 // not leave competing requests waiting indefinitely on a shared stripe.
 if _,_,ok:=a.openContentTransfer(w,r);!ok{return}
 lock:=transferMutex(chi.URLParam(r,"id"))
 if !lock.TryLock(){transferError(w,409,"transfer is busy; retry later");return}
 defer lock.Unlock()
 t,dir,ok:=a.openContentTransfer(w,r);if !ok{return}
 if receipt,err:=readTransferReceipt(dir,t.Size);err!=nil{uploadStorageError(w,err);return}else if receipt!=nil{writeJSON(w,201,receipt);return}
 if err:=recoverPendingChunk(dir,t.Size);err!=nil{uploadStorageError(w,err);return}
 f,err:=os.Open(filepath.Join(dir,"data"));if err!=nil{uploadStorageError(w,err);return};defer f.Close()
 info,err:=f.Stat();if err!=nil{uploadStorageError(w,err);return}
 if !info.Mode().IsRegular(){transferError(w,409,"staged image is not a regular file");return}
 if info.Size()!=t.Size{transferError(w,409,"transfer is not complete");return}
 // A new catalog record uses the transfer ID; a replacement preserves its
 // existing record ID but uses a transfer-specific immutable file name.
 id:=filepath.Base(dir)
 catalogID:=id
 var row any
 if t.TargetID!=""{
  if !canonicalTransferID(t.TargetID){transferError(w,400,"invalid replacement target");return}
  catalogID=t.TargetID
 }else{
  var ok bool
  row,_,ok=prepareUploadCatalog(w,t.Kind,t.Metadata);if !ok{return}
  switch v:=row.(type){
  case *GoldImage: v.ID=id
  case *ISOImage: v.ID=id
  case *DriverPack: v.ID=id
  case *SoftwarePackage: v.ID=id
  }
 }
 if err:=a.ensureContentRoot();err!=nil{uploadStorageError(w,err);return}
 hash:=sha256.New()
 n,err:=io.Copy(hash,transferContextReader{r:r,reader:f})
 if r.Context().Err()!=nil{return}
 if err!=nil{uploadStorageError(w,err);return}
 if n!=t.Size{transferError(w,409,"staged file size changed");return}
 if r.Context().Err()!=nil{return}
 // Link the verified staged inode instead of copying the entire image.
 // Keep staging until catalog publication succeeds, including ambiguous DB errors.
 // The transfer UUID is stable even when catalog preparation generates a new ID.
 fileID:=id
 if t.TargetID!=""{fileID=catalogID+"-"+id}
 path:=filepath.Join(a.cfg.ContentRoot,t.Kind,fileID+"-transfer-"+sanitizeUploadName(t.Name))
 if err:=linkTransferImage(filepath.Join(dir,"data"),path);err!=nil{uploadStorageError(w,err);return}
 // Persist the new directory entry before publishing a catalog reference.
 // A successful link alone does not guarantee survival of a power loss.
 parent,err:=os.Open(filepath.Dir(path))
 if err!=nil{uploadStorageError(w,err);return}
 err=parent.Sync()
 closeErr:=parent.Close()
 if err==nil{err=closeErr}
 // A previous attempt may already have published this inode. Never unlink it here.
 if err!=nil{uploadStorageError(w,err);return}
 sum:=hex.EncodeToString(hash.Sum(nil))
 response:=&transferResponse{header:make(http.Header)}
 if t.TargetID!=""{a.publishReplacement(response,r,t,id,path,sum,n)}else{a.publishUploadCatalog(response,r,t.Kind,id,row,path,sum,n)}
 if response.status==201{
  receipt:=transferReceipt{ID:id,Path:path,Checksum:sum,Size:n}
  if err:=saveTransferReceipt(dir,receipt);err!=nil{uploadStorageError(w,err);return}
  // Keep the small owner-bound receipt, but release the staged hard link.
  if err:=f.Close();err!=nil{a.log.Error("completed transfer close failed","error",fmt.Sprint(err))}
  if err:=os.Remove(filepath.Join(dir,"data"));err!=nil{a.log.Error("completed transfer cleanup failed","error",fmt.Sprint(err))}
  if err:=syncTransferDir(dir);err!=nil{a.log.Error("completed transfer directory sync failed","error",fmt.Sprint(err))}
 }
 for key,values:=range response.header{for _,value:=range values{w.Header().Add(key,value)}}
 w.WriteHeader(response.status)
 _,_=w.Write(response.body.Bytes())
}
func (a *App) cancelContentTransfer(w http.ResponseWriter,r *http.Request){
 if !canonicalTransferID(chi.URLParam(r,"id")){transferError(w,404,"transfer not found");return}
 if _,_,ok:=a.openContentTransfer(w,r);!ok{return}
 lock:=transferMutex(chi.URLParam(r,"id"));if !lock.TryLock(){transferError(w,409,"transfer is busy; retry cancellation later");return};defer lock.Unlock()
 t,dir,ok:=a.openContentTransfer(w,r);if !ok{return}
 if receipt,err:=readTransferReceipt(dir,t.Size);err!=nil{uploadStorageError(w,err);return}else if receipt!=nil{transferError(w,409,"transfer already completed");return}
 if err:=os.RemoveAll(dir);err!=nil{uploadStorageError(w,err);return};w.WriteHeader(204)
}

// Incomplete session creation can leave a directory without a data file.
// Only expire it after the normal retention period; other stat failures
// are not evidence that a session is abandoned.
func transferExpired(dir string, now time.Time) bool {
 info,err:=os.Stat(filepath.Join(dir,"data"))
 if os.IsNotExist(err){info,err=os.Stat(dir)}
 return err==nil && now.Sub(info.ModTime())>7*24*time.Hour
}

// A retry may reuse only the exact staged inode, never an unrelated file.
func linkTransferImage(source, destination string) error {
 info,err:=os.Lstat(source);if err!=nil{return err}
 if !info.Mode().IsRegular(){return fmt.Errorf("staged image is not a regular file")}
 if err:=os.Link(source,destination);err!=nil {
  if !os.IsExist(err){return err}
  src,srcErr:=os.Lstat(source);if srcErr!=nil{return srcErr}
  dst,dstErr:=os.Lstat(destination);if dstErr!=nil{return dstErr}
  if !src.Mode().IsRegular()||!dst.Mode().IsRegular()||!os.SameFile(src,dst){return err}
 }
 return nil
}
