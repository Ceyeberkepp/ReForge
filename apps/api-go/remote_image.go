package main

import (
 "crypto/sha256"
 "crypto/subtle"
 "encoding/hex"
 "net/http"
 "net"
 "os"
 "strings"
 "time"

 "github.com/go-chi/chi/v5"
)

func remoteImageEnabled() bool { return os.Getenv("REFORGE_REMOTE_IMAGE_ENABLED")=="true" }

// Trust forwarded transport information only from explicitly configured peers.
// The trusted proxy must overwrite X-Forwarded-Proto with its actual TLS scheme.
func remoteImageHTTPS(r *http.Request) bool {
 if r.TLS!=nil{return true}
 values:=r.Header.Values("X-Forwarded-Proto")
 if len(values)!=1||values[0]!="https"{return false}
 host,_,err:=net.SplitHostPort(r.RemoteAddr)
 if err!=nil{return false}
 peer:=net.ParseIP(host)
 if peer==nil{return false}
 for _,raw:=range strings.Split(os.Getenv("REFORGE_REMOTE_IMAGE_TRUSTED_PROXY_IPS"),","){
  allowed:=net.ParseIP(strings.TrimSpace(raw))
  if allowed!=nil&&peer.Equal(allowed){return true}
 }
 return false
}
func remoteImageDigest(token string) string {
 sum:=sha256.Sum256([]byte(token))
 return hex.EncodeToString(sum[:])
}
func validRemoteImageGrant(job DeploymentJob, token string, now time.Time) bool {
 if job.Status!="waiting" && job.Status!="running" {return false}
 if job.RemoteImageExpires==nil || !now.Before(*job.RemoteImageExpires) || len(token)!=43 || len(job.RemoteImageHash)!=64 {return false}
 return subtle.ConstantTimeCompare([]byte(job.RemoteImageHash),[]byte(remoteImageDigest(token)))==1
}
func (a *App) remoteImageStatus(w http.ResponseWriter,r *http.Request) {
 if !a.requireFullAdmin(w,r){return}
 writeJSON(w,200,map[string]bool{"enabled":remoteImageEnabled()&&remoteImageHTTPS(r)})
}
func (a *App) issueRemoteImageGrant(w http.ResponseWriter,r *http.Request) {
 if !a.requireFullAdmin(w,r){return}
 if !remoteImageEnabled()||!remoteImageHTTPS(r){writeJSON(w,403,map[string]string{"detail":"remote image access requires enabled HTTPS service"});return}
 var job DeploymentJob
 if a.db.First(&job,"id = ?",chi.URLParam(r,"id")).Error!=nil {http.NotFound(w,r);return}
 if job.Status!="waiting"&&job.Status!="running"{writeJSON(w,409,map[string]string{"detail":"deployment is not awaiting image retrieval"});return}
 var host Host
 var image GoldImage
 if a.db.First(&host,"id = ?",job.HostID).Error!=nil||a.db.First(&image,"id = ?",job.ImageID).Error!=nil||validateJobImageApproval(job,image)!=nil||validateQueueImage(a.cfg.ContentRoot,image)!=nil {
  writeJSON(w,409,map[string]string{"detail":"approved host or image is not available"});return
 }
 token:=randomToken(32)
 expires:=time.Now().UTC().Add(2*time.Hour)
 result:=a.db.Model(&DeploymentJob{}).Where("id = ? AND status = ? AND image_approval = ?",job.ID,job.Status,job.ImageApproval).Updates(map[string]any{"remote_image_hash":remoteImageDigest(token),"remote_image_expires":expires})
 if result.Error!=nil||result.RowsAffected!=1{writeJSON(w,409,map[string]string{"detail":"deployment changed or grant could not be saved"});return}
 a.audit(r,"grant","remote-image",job.ID,true,"two-hour read-only image access")
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,201,map[string]any{"token":token,"expires_at":expires,"path":"/api/remote/deployments/"+job.ID+"/image","host_id":job.HostID,"sha256":image.Checksum})
}
func (a *App) revokeRemoteImageGrant(w http.ResponseWriter,r *http.Request) {
 if !a.requireFullAdmin(w,r){return}
 result:=a.db.Model(&DeploymentJob{}).Where("id = ?",chi.URLParam(r,"id")).Updates(map[string]any{"remote_image_hash":"","remote_image_expires":nil})
 if result.Error!=nil{writeJSON(w,503,map[string]string{"detail":"grant revocation failed"});return}
 a.audit(r,"revoke","remote-image",chi.URLParam(r,"id"),true,"")
 w.WriteHeader(204)
}
func (a *App) remoteImageDownload(w http.ResponseWriter,r *http.Request) {
 w.Header().Set("Cache-Control","private, no-store")
 if !remoteImageEnabled()||!remoteImageHTTPS(r){http.NotFound(w,r);return}
 auth:=r.Header.Get("Authorization")
 if !strings.HasPrefix(auth,"Bearer ")||len(auth)!=50{writeJSON(w,401,map[string]string{"detail":"job-specific image credential required"});return}
 var job DeploymentJob
 if a.db.First(&job,"id = ?",chi.URLParam(r,"id")).Error!=nil||!validRemoteImageGrant(job,strings.TrimPrefix(auth,"Bearer "),time.Now().UTC()){
  writeJSON(w,401,map[string]string{"detail":"invalid or expired image grant"});return
 }
 var host Host
 if a.db.First(&host,"id = ?",job.HostID).Error!=nil{writeJSON(w,409,map[string]string{"detail":"assigned device no longer exists"});return}
 // Reuses the pinned-image check and rooted file access. This endpoint grants
 // no worker permissions, no enrollment, and no authorization to write disks.
 a.serveApprovedJobImage(w,r,job)
}
