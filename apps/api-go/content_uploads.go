package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"syscall"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const maxUploadBytes int64 = 64 << 30 // 64 GiB

var safeFileName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func sanitizeUploadName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = safeFileName.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._")
	if name == "" { name = "upload.bin" }
	return name
}

func allowedUploadExt(kind, name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch kind {
	case "gold":
		return map[string]bool{".img":true,".wim":true,".esd":true,".gz":true,".zst":true,".zip":true}[ext]
	case "iso":
		return ext == ".iso"
	case "driver":
		return map[string]bool{".zip":true,".cab":true,".7z":true}[ext]
	case "software":
		return map[string]bool{".msi":true,".exe":true,".msix":true,".appx":true,".pkg":true,".zip":true,".ps1":true,".sh":true}[ext]
	}
	return false
}

func (a *App) ensureContentRoot() error {
	for _, d := range []string{"gold","iso","driver","drivers","software"} {
		if err := os.MkdirAll(filepath.Join(a.cfg.ContentRoot,d), 0o750); err != nil { return err }
	}
	return nil
}

func firstFilePart(r *http.Request) (*multipart.Part,error) {
	mr,err:=r.MultipartReader()
	if err!=nil{return nil,err}
	for {
		p,err:=mr.NextPart()
		if err!=nil{return nil,err}
		if p.FileName()!="" { return p,nil }
		p.Close()
	}
}

func (a *App) streamUpload(w http.ResponseWriter,r *http.Request,kind,id string) (string,string,int64,bool) {
	if !a.requireAdminPermission(w,r,uploadPermission(kind)){return "","",0,false}
	if err:=a.ensureContentRoot();err!=nil{uploadStorageError(w,err);return "","",0,false}
	r.Body=http.MaxBytesReader(w,r.Body,maxUploadBytes+(1<<20))
	part,err:=firstFilePart(r)
	if err!=nil{writeJSON(w,400,map[string]string{"detail":"multipart file upload required"});return "","",0,false}
	return a.storeUploadPart(w,r,kind,id,part)
}

func (a *App) storeUploadPart(w http.ResponseWriter,r *http.Request,kind,id string,part *multipart.Part) (string,string,int64,bool) {
	name:=sanitizeUploadName(part.FileName())
	if len(name)>160 {writeJSON(w,400,map[string]string{"detail":"file name is too long"});return "","",0,false}
	if !allowedUploadExt(kind,name){writeJSON(w,400,map[string]string{"detail":"unsupported file type for "+kind});return "","",0,false}
	dir:=filepath.Join(a.cfg.ContentRoot,kind)
	// A new upload must never replace the bytes of an earlier image version.
	finalName:=id+"-"+uuid.NewString()+"-"+name
	finalPath:=filepath.Join(dir,finalName)
	tmpPath:=finalPath+".part-"+uuid.NewString()
	out,err:=os.OpenFile(tmpPath,os.O_CREATE|os.O_WRONLY|os.O_EXCL,0o640)
	if err!=nil{uploadStorageError(w,err);return "","",0,false}
	hash:=sha256.New()
	n,copyErr:=io.Copy(io.MultiWriter(out,hash),io.LimitReader(part,maxUploadBytes+1))
	var syncErr error
	if copyErr==nil && n>0 && n<=maxUploadBytes { syncErr=out.Sync() }
	closeErr:=out.Close()
	if n>maxUploadBytes{_ = os.Remove(tmpPath);writeJSON(w,413,map[string]string{"detail":"file exceeds 64 GiB upload limit"});return "","",0,false}
	if copyErr!=nil||syncErr!=nil||closeErr!=nil{
		_ = os.Remove(tmpPath)
		for _,e:=range []error{copyErr,syncErr,closeErr}{if e!=nil{uploadStorageError(w,e);break}}
		return "","",0,false
	}
	if n==0{_ = os.Remove(tmpPath);writeJSON(w,400,map[string]string{"detail":"empty file"});return "","",0,false}
	if r.Context().Err()!=nil{_ = os.Remove(tmpPath);return "","",0,false}
	if err:=os.Rename(tmpPath,finalPath);err!=nil{_ = os.Remove(tmpPath);uploadStorageError(w,err);return "","",0,false}
	// Persist the directory entry before any caller commits the catalog reference.
	parent,err:=os.Open(dir)
	if err!=nil{_ = os.Remove(finalPath);uploadStorageError(w,err);return "","",0,false}
	err=parent.Sync()
	closeDirErr:=parent.Close()
	if err==nil{err=closeDirErr}
	if err!=nil{_ = os.Remove(finalPath);uploadStorageError(w,err);return "","",0,false}
	return finalPath,hex.EncodeToString(hash.Sum(nil)),n,true
}

// The legacy multipart endpoints remain compatible with existing clients,
// but share the resumable protocol's stale-reference guard.
func (a *App) replaceMultipart(w http.ResponseWriter,r *http.Request,kind,key,auditKind string){
 if !a.requireAdminPermission(w,r,uploadPermission(kind)){return}
 id:=chi.URLParam(r,"id")
 previousPath,previousChecksum,err:=a.replacementSource(kind,id)
 if err!=nil{writeJSON(w,404,map[string]string{"detail":"catalog record not found"});return}
 path,sum,size,ok:=a.streamUpload(w,r,kind,id)
 if !ok{return}
 result,err:=a.updateReplacement(kind,id,previousPath,previousChecksum,path,sum)
 if err!=nil{writeJSON(w,500,map[string]string{"detail":"invalid catalog replacement"});return}
 if result.Error!=nil||result.RowsAffected!=1{
  // Do not remove bytes when the outcome of a database commit is uncertain.
  if !a.uploadCatalogMatches(kind,id,path,sum){
   writeJSON(w,409,map[string]string{"detail":"catalog file changed or replacement could not be committed; reload the current record"});return
  }
 }else{
  a.audit(r,"upload",auditKind,id,true,fmt.Sprintf("%d bytes sha256=%s",size,sum))
 }
 model,_,_,err:=replacementUpdate(kind,path,sum)
 if err!=nil||a.db.First(model,"id = ?",id).Error!=nil{
  writeJSON(w,409,map[string]string{"detail":"catalog record unavailable; reload the current record"});return
 }
 writeJSON(w,200,map[string]any{"path":path,"checksum":sum,"size":size,key:model})
}

func (a *App) uploadGoldImage(w http.ResponseWriter,r *http.Request){
 a.replaceMultipart(w,r,"gold","image","gold-image")
}

func (a *App) uploadISO(w http.ResponseWriter,r *http.Request){
 a.replaceMultipart(w,r,"iso","iso","iso")
}

func (a *App) listDrivers(w http.ResponseWriter,r *http.Request){var rows []DriverPack;if err:=a.db.Order("vendor,model,name").Find(&rows).Error;err!=nil{writeJSON(w,503,map[string]string{"detail":"driver catalog unavailable"});return};for i:=range rows{rows[i].FileStatus=contentFileState(rows[i].PackagePath)};writeJSON(w,200,rows)}
func (a *App) saveDriver(w http.ResponseWriter,r *http.Request){
	if !a.requireAdminPermission(w,r,"drivers.write"){return}
	var row DriverPack
	if decodeJSON(r,&row)!=nil||strings.TrimSpace(row.Name)==""{writeJSON(w,400,map[string]string{"detail":"name is required"});return}
	if row.Architecture==""{row.Architecture="x86_64"}
	if id:=chi.URLParam(r,"id");id!=""{
		row.ID=id
		current,err:=a.saveDriverMetadata(row)
		if err!=nil{writeJSON(w,409,map[string]string{"detail":"driver file or catalog record changed; reload before saving"});return}
		row=current
	}else{
		row.ID=uuid.NewString();row.CreatedAt=time.Now().UTC()
		if a.db.Create(&row).Error!=nil{writeJSON(w,409,map[string]string{"detail":"driver pack could not be created"});return}
	}
	a.audit(r,"save","driver-pack",row.ID,true,"")
	writeJSON(w,200,row)
}
func (a *App) deleteDriver(w http.ResponseWriter,r *http.Request){
	if !a.requireAdminPermission(w,r,"admin.pxe"){return}
	id:=chi.URLParam(r,"id");err:=a.db.Delete(&DriverPack{},"id = ?",id).Error
	a.audit(r,"delete","driver-pack",id,err==nil,"");if err!=nil{writeJSON(w,400,map[string]string{"detail":"delete failed"});return};w.WriteHeader(204)
}
func (a *App) uploadDriver(w http.ResponseWriter,r *http.Request){
 a.replaceMultipart(w,r,"driver","driver","driver-pack")
}

func (a *App) uploadSoftware(w http.ResponseWriter,r *http.Request){
 a.replaceMultipart(w,r,"software","software","software")
}

func uploadStorageError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err,&maxErr):
		writeJSON(w,413,map[string]string{"detail":"file exceeds 64 GiB upload limit"})
	case errors.Is(err,syscall.ENOSPC),errors.Is(err,syscall.EDQUOT):
		writeJSON(w,507,map[string]string{"detail":"image storage is full or quota exceeded"})
	case errors.Is(err,os.ErrPermission),errors.Is(err,syscall.EROFS):
		writeJSON(w,500,map[string]string{"detail":"image storage is not writable by the API service"})
	case errors.Is(err,io.ErrUnexpectedEOF):
		writeJSON(w,400,map[string]string{"detail":"upload interrupted before the entire file arrived"})
	default:
		writeJSON(w,500,map[string]string{"detail":"could not store upload; check connection and server storage"})
	}
}
