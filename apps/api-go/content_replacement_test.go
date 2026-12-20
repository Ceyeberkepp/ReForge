package main

import "testing"

func TestReplacementUpdatePreservesMetadataAndClearsAttestation(t *testing.T){
 for _,tc:=range []struct{kind,column string;count int}{
  {"gold","image_path",3},{"iso","source_path",2},{"driver","package_path",2},{"software","installer_path",1},
 }{
  model,column,values,err:=replacementUpdate(tc.kind,"new-file","new-checksum")
  if err!=nil||model==nil||column!=tc.column||len(values)!=tc.count||values[column]!="new-file"{t.Fatalf("invalid replacement update for %s: %v %v",tc.kind,values,err)}
  if tc.kind!="software"&&values["checksum"]!="new-checksum"{t.Fatal("missing checksum")}
  if tc.kind=="gold"&&values["sysprep_ready"]!=false{t.Fatal("replacement retained old generalization approval")}
  if _,ok:=values["name"];ok{t.Fatal("replacement changed unrelated metadata")}
 }
 if _,_,_,err:=replacementUpdate("unknown","x","y");err==nil{t.Fatal("accepted invalid replacement kind")}
}
