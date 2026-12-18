package main

import (
 "encoding/hex"
 "fmt"
 "net/http"
 "os"
 "path/filepath"
 "strings"

 "github.com/go-chi/chi/v5"
)

// Only uploaded gold-image files belonging to the assigned image may be served.
// The rooted open prevents following a symlink outside the content directory.
func openJobImage(contentRoot string, image GoldImage) (*os.File, os.FileInfo, error) {
 if len(image.Checksum) != 64 { return nil,nil,fmt.Errorf("image checksum missing") }
 if _,err:=hex.DecodeString(image.Checksum);err!=nil{return nil,nil,fmt.Errorf("invalid checksum")}
 dir,err:=filepath.Abs(filepath.Join(contentRoot,"gold"))
 if err!=nil{return nil,nil,err}
 path,err:=filepath.Abs(image.ImagePath)
 if err!=nil{return nil,nil,err}
 rel,err:=filepath.Rel(dir,path)
 if err!=nil||rel!=filepath.Base(rel)||!strings.HasPrefix(rel,image.ID+"-") {
  return nil,nil,fmt.Errorf("image is not an uploaded gold-image file")
 }
 root,err:=os.OpenRoot(dir)
 if err!=nil{return nil,nil,err}
 defer root.Close()
 info,err:=root.Lstat(rel)
 if err!=nil||!info.Mode().IsRegular(){return nil,nil,fmt.Errorf("image not a regular file")}
 f,err:=root.Open(rel)
 if err!=nil{return nil,nil,err}
 actual,err:=f.Stat()
 if err!=nil||!actual.Mode().IsRegular()||actual.Size()<=0||!os.SameFile(info,actual) {
  f.Close()
  return nil,nil,fmt.Errorf("image changed during open")
 }
 return f,actual,nil
}

func (a *App) workerImageDownload(w http.ResponseWriter,r *http.Request) {
 var job DeploymentJob
 if a.db.First(&job,"id = ?",chi.URLParam(r,"id")).Error!=nil { http.NotFound(w,r);return }
 if job.Status!="waiting"&&job.Status!="running" {
  writeJSON(w,409,map[string]string{"detail":"job is not ready for image retrieval"});return
 }
 a.serveApprovedJobImage(w,r,job)
}

func (a *App) serveApprovedJobImage(w http.ResponseWriter,r *http.Request,job DeploymentJob) {
 var image GoldImage
 if a.db.First(&image,"id = ?",job.ImageID).Error!=nil {http.NotFound(w,r);return}
 if err:=validateJobImageApproval(job,image);err!=nil {
  writeJSON(w,409,map[string]string{"detail":err.Error()});return
 }
 f,info,err:=openJobImage(a.cfg.ContentRoot,image)
 if err!=nil {writeJSON(w,409,map[string]string{"detail":"assigned image is not available as verified upload metadata"});return}
 defer f.Close()
 w.Header().Set("Content-Type","application/octet-stream")
 w.Header().Set("Cache-Control","private, no-store")
 w.Header().Set("X-ReForge-Image-SHA256",strings.ToLower(image.Checksum))
 // ServeContent supplies standard HTTP Range/HEAD semantics without buffering
 // the complete image. The receiving node independently checks the digest.
 http.ServeContent(w,r,info.Name(),info.ModTime(),f)
}
