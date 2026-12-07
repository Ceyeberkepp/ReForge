package main

import (
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestOpenJobImage(t *testing.T){
 root:=t.TempDir()
 if err:=os.Mkdir(filepath.Join(root,"gold"),0700);err!=nil{t.Fatal(err)}
 path:=filepath.Join(root,"gold","abc-gold.img")
 if err:=os.WriteFile(path,[]byte("data"),0600);err!=nil{t.Fatal(err)}
 image:=GoldImage{ID:"abc",ImagePath:path,Checksum:strings.Repeat("a",64)}
 f,_,err:=openJobImage(root,image)
 if err!=nil{t.Fatal(err)}
 f.Close()
 for _,p:=range []string{filepath.Join(root,"outside.img"),filepath.Join(root,"gold","other.img")}{
  image.ImagePath=p
  if f,_,err:=openJobImage(root,image);err==nil{f.Close();t.Fatal("accepted unrelated path")}
 }
 image.ImagePath=filepath.Join(root,"gold","abc-linked.img")
 if err:=os.Symlink(path,image.ImagePath);err==nil{
  if f,_,err:=openJobImage(root,image);err==nil{f.Close();t.Fatal("accepted symlink")}
 }
}
