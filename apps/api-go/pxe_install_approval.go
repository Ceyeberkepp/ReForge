package main

import (
 "crypto/sha256"
 "encoding/json"
 "fmt"
 "strings"
)

func pxeISOApproval(row ISOImage)string{
 fields:=struct{ID,Path,Checksum,OSFamily,Version,Architecture string;Enabled bool}{
  row.ID,row.SourcePath,strings.ToLower(row.Checksum),row.OSFamily,row.Version,row.Architecture,row.Enabled,
 }
 b,_:=json.Marshal(fields);return fmt.Sprintf("%x",sha256.Sum256(b))
}
func pxeCloneApproval(row CloneImage)string{
 fields:=struct{ID,Path,Checksum,OSFamily,Architecture,HardwareFamily string;SourceHostID *string;Enabled bool}{
  row.ID,row.ImagePath,strings.ToLower(row.Checksum),row.OSFamily,row.Architecture,row.HardwareFamily,row.SourceHostID,row.Enabled,
 }
 b,_:=json.Marshal(fields);return fmt.Sprintf("%x",sha256.Sum256(b))
}

// Executor-facing precondition for future handoff. Existing queued install
// tasks lacking a pin must be canceled/requeued rather than silently adopting
// the current file. This is not a disk-write authorization or digest check.
func validatePXEInstallApproval(task PXETask,row any)error{
 if task.Action!="install"||task.SourceApproval==""{return fmt.Errorf("PXE install artifact was not approved")}
 id,approval,kind:="","",""
 switch v:=row.(type){
 case GoldImage:id,approval,kind=v.ID,imageApproval(v),"gold"
 case ISOImage:id,approval,kind=v.ID,pxeISOApproval(v),"iso"
 case CloneImage:id,approval,kind=v.ID,pxeCloneApproval(v),"clone"
 }
 if id==""||id!=task.SourceID||kind!=task.SourceType||approval!=task.SourceApproval{
  return fmt.Errorf("PXE install artifact changed; cancel and requeue")
 }
 return nil
}
