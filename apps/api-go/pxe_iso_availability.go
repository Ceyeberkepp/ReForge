package main

import (
 "encoding/hex"
 "os"
 "path/filepath"
 "strings"
)

// Menu and action use the same eligibility check. This verifies upload
// metadata and local artifact availability, not the full digest of its
// bytes; an authorized imaging executor must independently verify that.
func availablePXEISO(contentRoot string,row ISOImage)bool{
 if !row.Enabled||row.ID==""||len(row.Checksum)!=64{return false}
 if _,err:=hex.DecodeString(row.Checksum);err!=nil{return false}
 dir,err:=filepath.Abs(filepath.Join(contentRoot,"iso"));if err!=nil{return false}
 path,err:=filepath.Abs(row.SourcePath);if err!=nil{return false}
 rel,err:=filepath.Rel(dir,path)
 if err!=nil||rel!=filepath.Base(rel)||!strings.HasPrefix(rel,row.ID+"-")||!allowedUploadExt("iso",rel){return false}
 root,err:=os.OpenRoot(dir);if err!=nil{return false};defer root.Close()
 info,err:=root.Lstat(rel)
 if err!=nil||!info.Mode().IsRegular()||info.Size()<=0{return false}
 f,err:=root.Open(rel);if err!=nil{return false};defer f.Close()
 actual,err:=f.Stat()
 return err==nil&&actual.Mode().IsRegular()&&actual.Size()>0&&os.SameFile(info,actual)
}
