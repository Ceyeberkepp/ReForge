package main

import "testing"

func TestPXEInstallApprovalPinsFileAndIdentity(t *testing.T){
 host:="host-a";other:="host-b"
 iso:=ISOImage{ID:"iso",SourcePath:"old.iso",Checksum:"sum",Enabled:true,Name:"Original"}
 clone:=CloneImage{ID:"clone",ImagePath:"old.img",Checksum:"sum",SourceHostID:&host,Enabled:true}
 gold:=GoldImage{ID:"gold",ImagePath:"old.img",Checksum:"sum",SysprepReady:true}
 tests:=[]struct{kind,id,pin string;row,changed any}{
  {"iso",iso.ID,pxeISOApproval(iso),iso,func()ISOImage{v:=iso;v.SourcePath="new.iso";return v}()},
  {"clone",clone.ID,pxeCloneApproval(clone),clone,func()CloneImage{v:=clone;v.SourceHostID=&other;return v}()},
  {"gold",gold.ID,imageApproval(gold),gold,func()GoldImage{v:=gold;v.SysprepReady=false;return v}()},
 }
 for _,tc:=range tests{
  task:=PXETask{Action:"install",SourceType:tc.kind,SourceID:tc.id,SourceApproval:tc.pin}
  if err:=validatePXEInstallApproval(task,tc.row);err!=nil{t.Fatal(err)}
  if err:=validatePXEInstallApproval(task,tc.changed);err==nil{t.Fatal("changed artifact accepted: "+tc.kind)}
  task.SourceApproval=""
  if err:=validatePXEInstallApproval(task,tc.row);err==nil{t.Fatal("legacy unpinned artifact accepted")}
 }
 renamed:=iso;renamed.Name="Renamed"
 if pxeISOApproval(renamed)!=pxeISOApproval(iso){t.Fatal("cosmetic rename invalidated byte identity")}
}
