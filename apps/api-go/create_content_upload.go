package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A catalog record is published only after its file is completely written.
// Multipart clients send a small metadata field first, then the file.
func (a *App) createContentUpload(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter,r *http.Request) {
		if !a.requireAdminPermission(w,r,uploadPermission(kind)){return}
		r.Body=http.MaxBytesReader(w,r.Body,maxUploadBytes+(1<<20))
		mr,err:=r.MultipartReader()
		if err!=nil{writeJSON(w,400,map[string]string{"detail":"multipart upload required"});return}
		meta,err:=mr.NextPart()
		if err!=nil||meta.FormName()!="metadata"||meta.FileName()!=""{writeJSON(w,400,map[string]string{"detail":"upload metadata must be first"});return}
		b,err:=io.ReadAll(io.LimitReader(meta,65537))
		if err!=nil||len(b)>65536{writeJSON(w,400,map[string]string{"detail":"invalid upload metadata"});return}
		row,id,ok:=prepareUploadCatalog(w,kind,b);if !ok{return}
		part,err:=mr.NextPart()
		if err!=nil||part.FormName()!="file"||part.FileName()==""{writeJSON(w,400,map[string]string{"detail":"upload file is required"});return}
		if err:=a.ensureContentRoot();err!=nil{uploadStorageError(w,err);return}
		path,sum,size,ok:=a.storeUploadPart(w,r,kind,id,part)
		if !ok{return}
		if _,err:=mr.NextPart();err!=io.EOF{_ = os.Remove(path);writeJSON(w,400,map[string]string{"detail":"invalid multipart upload ending"});return}
		if r.Context().Err()!=nil{_ = os.Remove(path);return}
		a.publishUploadCatalog(w,r,kind,id,row,path,sum,size)
	}
}

// A catalog reference is not proof that its bytes are actually available.
func contentFileState(path string) string {
	if strings.TrimSpace(path)==""{return "missing"}
	info,err:=os.Stat(path)
	if err!=nil||!info.Mode().IsRegular()||info.Size()==0{return "missing"}
	return "stored"
}

// Generalization must be attested separately for the newly stored bytes.
func setUploadedGoldBytes(v *GoldImage,path,sum string) {
	v.ImagePath=path
	v.Checksum=sum
	v.SysprepReady=false
}

func prepareUploadCatalog(w http.ResponseWriter,kind string,b []byte)(any,string,bool){
		var row any
		switch kind {
		case "gold": row=&GoldImage{}
		case "iso": row=&ISOImage{}
		case "driver": row=&DriverPack{}
		case "software": row=&SoftwarePackage{}
		default: writeJSON(w,404,map[string]string{"detail":"unknown upload kind"});return nil,"",false
		}
		if err:=json.Unmarshal(b,row);err!=nil{writeJSON(w,400,map[string]string{"detail":"invalid upload metadata"});return nil,"",false}
		id:=uuid.NewString()
		now:=time.Now().UTC()
		var name string
		switch v:=row.(type){
		case *GoldImage:
			name=v.Name;v.ID=id;v.CreatedAt=now
			if v.Architecture==""{v.Architecture="x86_64"};if v.ImageVersion==""{v.ImageVersion="1.0"}
		case *ISOImage:
			name=v.Name;v.ID=id;v.CreatedAt=now;if v.Architecture==""{v.Architecture="x86_64"}
		case *DriverPack:
			name=v.Name;v.ID=id;v.CreatedAt=now;if v.Architecture==""{v.Architecture="x86_64"}
		case *SoftwarePackage:
			name=v.Name;v.ID=id
		}
		if strings.TrimSpace(name)==""||len(name)>160{writeJSON(w,400,map[string]string{"detail":"a valid catalog name is required"});return nil,"",false}
	return row,id,true
}
func (a *App) publishUploadCatalog(w http.ResponseWriter,r *http.Request,kind,id string,row any,path,sum string,size int64){
		switch v:=row.(type){
		case *GoldImage: setUploadedGoldBytes(v,path,sum)
		case *ISOImage: v.SourcePath=path;v.Checksum=sum
		case *DriverPack: v.PackagePath=path;v.Checksum=sum
		case *SoftwarePackage: v.InstallerPath=path
		}
		// A database failure can be ambiguous; retain the complete file rather
		// than risk deleting bytes referenced by a committed catalog row.
		if err:=a.db.Create(row).Error;err!=nil{
            // An earlier attempt may have committed despite losing its response.
            // Accept only the same primary key and exact published file identity.
            // Never overwrite existing records or reset their approvals on retry.
            if a.uploadCatalogMatches(kind,id,path,sum) {
                writeJSON(w,201,map[string]any{"path":path,"checksum":sum,"size":size,"id":id})
                return
            }
			a.log.Error("content catalog insert failed","kind",kind,"id",id,"error",err)
			writeJSON(w,409,map[string]string{"detail":"file received but catalog save failed; check for duplicate name or database error"})
			return
		}
		a.audit(r,"upload",kind,id,true,fmt.Sprintf("%d bytes",size))
		writeJSON(w,201,map[string]any{"path":path,"checksum":sum,"size":size,"id":id})
}

func (a *App) uploadCatalogMatches(kind,id,path,sum string) bool {
    switch kind {
    case "gold":
        var v GoldImage
        return a.db.First(&v,"id = ?",id).Error==nil && v.ImagePath==path && v.Checksum==sum
    case "iso":
        var v ISOImage
        return a.db.First(&v,"id = ?",id).Error==nil && v.SourcePath==path && v.Checksum==sum
    case "driver":
        var v DriverPack
        return a.db.First(&v,"id = ?",id).Error==nil && v.PackagePath==path && v.Checksum==sum
    case "software":
        var v SoftwarePackage
        return a.db.First(&v,"id = ?",id).Error==nil && v.InstallerPath==path
    default:
        return false
    }
}
