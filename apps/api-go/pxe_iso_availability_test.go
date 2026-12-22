package main

import (
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestPXEISOAvailability(t *testing.T){
 root:=t.TempDir();dir:=filepath.Join(root,"iso")
 if err:=os.Mkdir(dir,0700);err!=nil{t.Fatal(err)}
 path:=filepath.Join(dir,"image-id-transfer-lab.iso")
 if err:=os.WriteFile(path,[]byte("test-only bytes"),0600);err!=nil{t.Fatal(err)}
 good:=ISOImage{ID:"image-id",SourcePath:path,Checksum:strings.Repeat("a",64),Enabled:true}
 if !availablePXEISO(root,good){t.Fatal("valid uploaded artifact rejected")}
 for _,mutate:=range []func(*ISOImage){
  func(r *ISOImage){r.Enabled=false},func(r *ISOImage){r.ID="other-id"},
  func(r *ISOImage){r.Checksum="invalid"},func(r *ISOImage){r.SourcePath=filepath.Join(root,"image-id-outside.iso")},
  func(r *ISOImage){r.SourcePath=filepath.Join(dir,"image-id-missing.iso")},
 }{
  row:=good;mutate(&row)
  if availablePXEISO(root,row){t.Fatalf("unavailable artifact accepted: %+v",row)}
 }
 outside:=filepath.Join(root,"image-id-outside.iso")
 if err:=os.WriteFile(outside,[]byte("outside"),0600);err!=nil{t.Fatal(err)}
 row:=good;row.SourcePath=outside
 if availablePXEISO(root,row){t.Fatal("outside-root artifact accepted")}
 link:=filepath.Join(dir,"image-id-link.iso")
 if err:=os.Symlink(outside,link);err!=nil{t.Fatal(err)}
 row.SourcePath=link
 if availablePXEISO(root,row){t.Fatal("symlink accepted")}
 if err:=os.Truncate(path,0);err!=nil{t.Fatal(err)}
 if availablePXEISO(root,good){t.Fatal("empty artifact accepted")}
}
