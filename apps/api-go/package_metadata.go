package main

import (
 "fmt"
 "reflect"

 "gorm.io/gorm"
)

func driverMetadataFields(row DriverPack)map[string]any{
 return map[string]any{"name":row.Name,"vendor":row.Vendor,"model":row.Model,"os_name":row.OSName,
  "os_version":row.OSVersion,"architecture":row.Architecture,"version":row.Version,"enabled":row.Enabled}
}
func softwareMetadataFields(row SoftwarePackage)map[string]any{
 return map[string]any{"name":row.Name,"version":row.Version,"silent_install":row.SilentInstall,
  "detection_rule":row.DetectionRule,"uninstall_command":row.UninstallCommand,"install_order":row.InstallOrder,
  "required_by_default":row.RequiredByDefault}
}
func (a *App) updateDriverMetadata(row DriverPack)*gorm.DB{
 return a.db.Model(&DriverPack{}).Where("id = ? AND COALESCE(package_path, '') = ? AND COALESCE(checksum, '') = ?",row.ID,row.PackagePath,row.Checksum).Updates(driverMetadataFields(row))
}
func (a *App) updateSoftwareMetadata(row SoftwarePackage)*gorm.DB{
 return a.db.Model(&SoftwarePackage{}).Where("id = ? AND COALESCE(installer_path, '') = ?",row.ID,row.InstallerPath).Updates(softwareMetadataFields(row))
}
// A PUT can never restore a previously uploaded file or recreate a deleted record.
func (a *App) saveDriverMetadata(row DriverPack)(DriverPack,error){
 result:=a.updateDriverMetadata(row)
 var current DriverPack
 if result.Error!=nil{return current,result.Error}
 if err:=a.db.First(&current,"id = ?",row.ID).Error;err!=nil{return current,err}
 if current.PackagePath!=row.PackagePath||current.Checksum!=row.Checksum||
  (result.RowsAffected!=1&&!reflect.DeepEqual(driverMetadataFields(current),driverMetadataFields(row))){
  return current,fmt.Errorf("driver reference changed")
 }
 return current,nil
}
func (a *App) saveSoftwareMetadata(row SoftwarePackage)(SoftwarePackage,error){
 result:=a.updateSoftwareMetadata(row)
 var current SoftwarePackage
 if result.Error!=nil{return current,result.Error}
 if err:=a.db.First(&current,"id = ?",row.ID).Error;err!=nil{return current,err}
 if current.InstallerPath!=row.InstallerPath||
  (result.RowsAffected!=1&&!reflect.DeepEqual(softwareMetadataFields(current),softwareMetadataFields(row))){
  return current,fmt.Errorf("software reference changed")
 }
 return current,nil
}
