package main

import (
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net"
 "os"
 "strings"
 "time"

 "github.com/go-chi/chi/v5"
 "gorm.io/gorm"
 "gorm.io/gorm/clause"
)

type EndpointEnrollment struct {
 HostID string `gorm:"primaryKey"`
 Digest string `gorm:"uniqueIndex;size:64"`
 ExpiresAt time.Time
}
type EndpointAgent struct {
 HostID string `gorm:"primaryKey" json:"host_id"`
 Digest string `gorm:"uniqueIndex;size:64" json:"-"`
 OS string `gorm:"size:32" json:"os"`
 Architecture string `gorm:"size:32" json:"architecture"`
 ReportedHostname string `gorm:"size:160" json:"reported_hostname"`
 CPUCount int `json:"cpu_count"`
 AgentVersion string `gorm:"size:32" json:"agent_version"`
 LastSeen time.Time `json:"last_seen"`
}
type endpointInventory struct {
 OS string `json:"os"`
 Architecture string `json:"architecture"`
 Hostname string `json:"hostname"`
 CPUCount int `json:"cpu_count"`
 Version string `json:"version"`
}
func agentDigest(token string) string {sum:=sha256.Sum256([]byte(token));return hex.EncodeToString(sum[:])}
func validAgentToken(token string)bool{
 if len(token)!=43{return false}
 for _,c:=range token{if !(c>='a'&&c<='z'||c>='A'&&c<='Z'||c>='0'&&c<='9'||c=='-'||c=='_'){return false}}
 return true
}
// Forwarded transport information is trusted only from explicitly configured
// reverse proxy addresses, never from arbitrary API clients.
func agentHTTPS(r *http.Request)bool{
 if r.TLS!=nil{return true}
 values:=r.Header.Values("X-Forwarded-Proto")
 if len(values)!=1||values[0]!="https"{return false}
 host,_,err:=net.SplitHostPort(r.RemoteAddr)
 if err!=nil{return false}
 peer:=net.ParseIP(host)
 if peer==nil{return false}
 for _,raw:=range strings.Split(os.Getenv("REFORGE_AGENT_TRUSTED_PROXY_IPS"),","){
  allowed:=net.ParseIP(strings.TrimSpace(raw))
  if allowed!=nil&&peer.Equal(allowed){return true}
 }
 return false
}
func agentInput(w http.ResponseWriter,r *http.Request,v any)bool{
 d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,8192));d.DisallowUnknownFields()
 if d.Decode(v)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,400,map[string]string{"detail":"invalid agent request"});return false};return true
}
func (a *App) issueEndpointEnrollment(w http.ResponseWriter,r *http.Request){
 if !a.requireFullAdmin(w,r){return}
 if !agentHTTPS(r){writeJSON(w,403,map[string]string{"detail":"HTTPS required"});return}
 id:=chi.URLParam(r,"id");var host Host
 if a.db.First(&host,"id = ?",id).Error!=nil{http.NotFound(w,r);return}
 token:=randomToken(32);expires:=time.Now().UTC().Add(15*time.Minute)
 err:=a.db.Transaction(func(tx *gorm.DB)error{
  var count int64
  if err:=tx.Model(&EndpointAgent{}).Where("host_id = ?",id).Count(&count).Error;err!=nil{return err}
  if count!=0{return fmt.Errorf("existing agent must be revoked before enrollment")}
  return tx.Clauses(clause.OnConflict{Columns:[]clause.Column{{Name:"host_id"}},DoUpdates:clause.AssignmentColumns([]string{"digest","expires_at"})}).Create(&EndpointEnrollment{HostID:id,Digest:agentDigest(token),ExpiresAt:expires}).Error
 })
 if err!=nil{writeJSON(w,409,map[string]string{"detail":"enrollment unavailable; revoke any existing agent first"});return}
 a.audit(r,"issue","agent-enrollment",id,true,"")
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,201,map[string]any{"token":token,"host_id":id,"expires_at":expires})
}
func (a *App) enrollEndpoint(w http.ResponseWriter,r *http.Request){
 if !agentHTTPS(r){http.NotFound(w,r);return}
 if !allowUnauth(w,r,enrollIPLimiter,"too many enrollment attempts; retry later"){return}
 var input struct{Token string `json:"token"`}
 if !agentInput(w,r,&input){return}
 if !validAgentToken(input.Token){writeJSON(w,401,map[string]string{"detail":"invalid enrollment"});return}
 var pending EndpointEnrollment
 if a.db.First(&pending,"digest = ? AND expires_at > ?",agentDigest(input.Token),time.Now().UTC()).Error!=nil{writeJSON(w,401,map[string]string{"detail":"invalid enrollment"});return}
 credential:=randomToken(32)
 err:=a.db.Transaction(func(tx *gorm.DB)error{
  var host Host
  if err:=tx.First(&host,"id = ?",pending.HostID).Error;err!=nil{return err}
  deleted:=tx.Where("host_id = ? AND digest = ? AND expires_at > ?",pending.HostID,pending.Digest,time.Now().UTC()).Delete(&EndpointEnrollment{})
  if deleted.Error!=nil||deleted.RowsAffected!=1{return fmt.Errorf("enrollment consumed")}
  return tx.Create(&EndpointAgent{HostID:host.ID,Digest:agentDigest(credential)}).Error
 })
 if err!=nil{writeJSON(w,409,map[string]string{"detail":"enrollment could not be completed"});return}
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,201,map[string]string{"host_id":pending.HostID,"credential":credential})
}
func validEndpointInventory(v endpointInventory)bool{
 return (v.OS=="windows"||v.OS=="linux"||v.OS=="darwin")&&len(v.Architecture)>0&&len(v.Architecture)<=32&&len(v.Hostname)>0&&len(v.Hostname)<=160&&!strings.ContainsAny(v.Hostname,"\r\n\x00")&&v.CPUCount>0&&v.CPUCount<=65536&&len(v.Version)>0&&len(v.Version)<=32
}
func (a *App) endpointCheckIn(w http.ResponseWriter,r *http.Request){
 if !agentHTTPS(r){http.NotFound(w,r);return}
 token,ok:=strings.CutPrefix(r.Header.Get("Authorization"),"Bearer ")
 if !ok||!validAgentToken(token){writeJSON(w,401,map[string]string{"detail":"agent authentication required"});return}
 var agent EndpointAgent
 if a.db.First(&agent,"digest = ?",agentDigest(token)).Error!=nil{writeJSON(w,401,map[string]string{"detail":"invalid agent credential"});return}
 var v endpointInventory;if !agentInput(w,r,&v){return}
 if !validEndpointInventory(v){writeJSON(w,400,map[string]string{"detail":"invalid inventory"});return}
 now:=time.Now().UTC()
 err:=a.db.Transaction(func(tx *gorm.DB)error{
  result:=tx.Model(&EndpointAgent{}).Where("host_id = ? AND digest = ?",agent.HostID,agent.Digest).Updates(map[string]any{"os":v.OS,"architecture":v.Architecture,"reported_hostname":v.Hostname,"cpu_count":v.CPUCount,"agent_version":v.Version,"last_seen":now})
  if result.Error!=nil||result.RowsAffected!=1{return fmt.Errorf("agent revoked")}
  result=tx.Model(&Host{}).Where("id = ?",agent.HostID).Update("last_seen",now)
  if result.Error!=nil||result.RowsAffected!=1{return fmt.Errorf("host unavailable")};return nil
 })
 if err!=nil{writeJSON(w,409,map[string]string{"detail":"check-in rejected"});return}
 writeJSON(w,200,map[string]any{"ok":true,"check_in_seconds":60})
}
func (a *App) endpointAgentStatus(w http.ResponseWriter,r *http.Request){
 if !a.requireFullAdmin(w,r){return}
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,200,map[string]bool{"enrollment_https_ready":agentHTTPS(r)})
}
func (a *App) listEndpointAgents(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 rows:=[]EndpointAgent{}
 if err:=a.db.Find(&rows).Error;err!=nil{writeJSON(w,503,map[string]string{"detail":"agent inventory unavailable"});return}
 writeJSON(w,200,rows)
}
func (a *App) revokeEndpointAgent(w http.ResponseWriter,r *http.Request){
 if !a.requireFullAdmin(w,r){return}
 id:=chi.URLParam(r,"id")
 err:=a.db.Transaction(func(tx *gorm.DB)error{
  if err:=tx.Where("host_id = ?",id).Delete(&EndpointEnrollment{}).Error;err!=nil{return err}
  return tx.Where("host_id = ?",id).Delete(&EndpointAgent{}).Error
 })
 if err!=nil{writeJSON(w,503,map[string]string{"detail":"revocation failed"});return}
 a.audit(r,"revoke","agent",id,true,"");w.WriteHeader(204)
}
