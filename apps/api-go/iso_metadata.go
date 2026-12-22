package main

import (
 "fmt"
 "reflect"

 "gorm.io/gorm"
)

func isoMetadataFields(row ISOImage)map[string]any{
 return map[string]any{"name":row.Name,"os_family":row.OSFamily,"version":row.Version,"architecture":row.Architecture,"enabled":row.Enabled}
}
func (a *App) updateISOMetadata(row ISOImage)*gorm.DB{
 return a.db.Model(&ISOImage{}).Where("id = ? AND COALESCE(source_path, '') = ? AND COALESCE(checksum, '') = ?",row.ID,row.SourcePath,row.Checksum).Updates(isoMetadataFields(row))
}
func (a *App) saveISOMetadata(row ISOImage)(ISOImage,error){
 result:=a.updateISOMetadata(row)
 var current ISOImage
 if result.Error!=nil{return current,result.Error}
 if err:=a.db.First(&current,"id = ?",row.ID).Error;err!=nil{return current,err}
 if current.SourcePath!=row.SourcePath||current.Checksum!=row.Checksum||
  (result.RowsAffected!=1&&!reflect.DeepEqual(isoMetadataFields(current),isoMetadataFields(row))){
  return current,fmt.Errorf("ISO reference changed")
 }
 return current,nil
}
