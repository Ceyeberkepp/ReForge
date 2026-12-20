package main

import (
 "fmt"
 "net/http"
 "gorm.io/gorm"
)

// Capture only the reference that is being replaced. Other catalog metadata
// may change while an upload is staged and must not be overwritten by it.
func (a *App) replacementSource(kind,id string)(string,string,error){
 switch kind{
 case "gold":
  var row GoldImage;err:=a.db.First(&row,"id = ?",id).Error;return row.ImagePath,row.Checksum,err
 case "iso":
  var row ISOImage;err:=a.db.First(&row,"id = ?",id).Error;return row.SourcePath,row.Checksum,err
 case "driver":
  var row DriverPack;err:=a.db.First(&row,"id = ?",id).Error;return row.PackagePath,row.Checksum,err
 case "software":
  var row SoftwarePackage;err:=a.db.First(&row,"id = ?",id).Error;return row.InstallerPath,"",err
 }
 return "","",fmt.Errorf("invalid upload kind")
}

func replacementUpdate(kind,path,sum string)(model any,column string,values map[string]any,err error){
 switch kind{
 case "gold":return &GoldImage{},"image_path",map[string]any{"image_path":path,"checksum":sum,"sysprep_ready":false},nil
 case "iso":return &ISOImage{},"source_path",map[string]any{"source_path":path,"checksum":sum},nil
 case "driver":return &DriverPack{},"package_path",map[string]any{"package_path":path,"checksum":sum},nil
 case "software":return &SoftwarePackage{},"installer_path",map[string]any{"installer_path":path},nil
 default:return nil,"",nil,fmt.Errorf("invalid upload kind")
 }
}

func (a *App) publishReplacement(w http.ResponseWriter,r *http.Request,t contentTransfer,transferID,path,sum string,size int64){
 model,column,values,err:=replacementUpdate(t.Kind,path,sum)
 if err!=nil{transferError(w,400,"invalid replacement kind");return}
 var result *gorm.DB
 query:=a.db.Model(model).Where("id = ? AND COALESCE("+column+", '') = ?",t.TargetID,t.PreviousPath)
 if t.Kind!="software"{query=query.Where("COALESCE(checksum, '') = ?",t.PreviousChecksum)}
 result=query.Updates(values)
 if result.Error!=nil||result.RowsAffected!=1{
  // Recovery from an ambiguous commit is permitted only when the target
  // already points to this exact transfer's immutable file.
  if !a.uploadCatalogMatches(t.Kind,t.TargetID,path,sum){
   transferError(w,409,"catalog file changed or replacement could not be committed; review the current record");return
  }
 }else{
  a.audit(r,"replace",t.Kind,t.TargetID,true,fmt.Sprintf("%d bytes",size))
 }
 writeJSON(w,201,map[string]any{"id":transferID,"path":path,"checksum":sum,"size":size})
}
