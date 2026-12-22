package main

import (
 "crypto/aes"
 "crypto/cipher"
 "crypto/hmac"
 "crypto/rand"
 "crypto/sha1"
 "crypto/sha256"
 "crypto/subtle"
 "encoding/base32"
 "encoding/binary"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "strconv"
 "strings"
 "time"

 "gorm.io/gorm"
)

type MFAEnrollment struct {
 UserID string `gorm:"primaryKey"`
 Secret string
 ExpiresAt time.Time
}
type MFARecovery struct {
 Digest string `gorm:"primaryKey;size:64"`
 UserID string `gorm:"index"`
}
// A new revision invalidates sessions issued against a pre-transition account
// snapshot even if they were inserted concurrently after the revocation query.
func validMFASession(accountRevision,sessionRevision string,enabled bool)bool{
 return accountRevision==sessionRevision&&(!enabled||accountRevision!="")
}
var mfaEncoding=base32.StdEncoding.WithPadding(base32.NoPadding)
func mfaRandom(n int)([]byte,error){b:=make([]byte,n);_,err:=rand.Read(b);return b,err}
func (a *App) mfaCipher()(cipher.AEAD,error){
 if len(a.cfg.WorkerToken)<32{return nil,fmt.Errorf("MFA encryption key unavailable")}
 // Domain-separated encryption key derived from the persistent installation secret.
 h:=hmac.New(sha256.New,[]byte(a.cfg.WorkerToken));h.Write([]byte("reforge/mfa-seed/v1"))
 block,err:=aes.NewCipher(h.Sum(nil));if err!=nil{return nil,err};return cipher.NewGCM(block)
}
func (a *App) sealMFA(userID,seed string)(string,error){
 c,err:=a.mfaCipher();if err!=nil{return "",err};nonce,err:=mfaRandom(c.NonceSize());if err!=nil{return "",err}
 return base64.RawURLEncoding.EncodeToString(c.Seal(nonce,nonce,[]byte(seed),[]byte(userID))),nil
}
func (a *App) openMFA(userID,encoded string)(string,error){
 c,err:=a.mfaCipher();if err!=nil{return "",err};b,err:=base64.RawURLEncoding.DecodeString(encoded);if err!=nil||len(b)<c.NonceSize(){return "",fmt.Errorf("invalid encrypted seed")}
 seed,err:=c.Open(nil,b[:c.NonceSize()],b[c.NonceSize():],[]byte(userID));return string(seed),err
}
func totpAt(seed string,step int64) string {
 key,err:=mfaEncoding.DecodeString(seed);if err!=nil||len(key)<20||step<0{return ""}
 var counter [8]byte;binary.BigEndian.PutUint64(counter[:],uint64(step))
 mac:=hmac.New(sha1.New,key);mac.Write(counter[:]);sum:=mac.Sum(nil);offset:=sum[len(sum)-1]&15
 return fmt.Sprintf("%06d",(binary.BigEndian.Uint32(sum[offset:offset+4])&0x7fffffff)%1000000)
}
func matchTOTPStep(seed,code string,now time.Time,last int64)(int64,bool){
 if len(code)!=6{return 0,false};for _,r:=range code{if r<'0'||r>'9'{return 0,false}}
 step:=now.Unix()/30
 for _,n:=range []int64{step,step-1,step+1}{
  if n>last&&subtle.ConstantTimeCompare([]byte(totpAt(seed,n)),[]byte(code))==1{return n,true}
 }
 return 0,false
}
func recoveryDigest(userID,code string)string{
 sum:=sha256.Sum256([]byte(userID+":"+strings.ToUpper(strings.TrimSpace(code))));return hex.EncodeToString(sum[:])
}
func (a *App) consumeMFA(u *User,code string,now time.Time)bool{
 if !u.MFAEnabled||u.Disabled{return false}
 if len(code)==6{
  seed,err:=a.openMFA(u.ID,u.MFASecret);if err!=nil{return false}
  step,ok:=matchTOTPStep(seed,code,now,u.MFALastStep);if !ok{return false}
  result:=a.db.Model(&User{}).Where("id = ? AND disabled = ? AND mfa_enabled = ? AND mfa_secret = ? AND password_hash = ? AND mfa_last_step < ?",u.ID,false,true,u.MFASecret,u.PasswordHash,step).Update("mfa_last_step",step)
  return result.Error==nil&&result.RowsAffected==1
 }
 if len(code)!=26{return false}
 // Bind recovery consumption to the current active account and MFA generation.
 // A request holding a stale User snapshot cannot consume a code after disable,
 // password rotation, or a new enrollment.
 active:=a.db.Model(&User{}).Select("id").Where("id = ? AND disabled = ? AND mfa_enabled = ? AND mfa_secret = ? AND password_hash = ?",u.ID,false,true,u.MFASecret,u.PasswordHash)
 result:=a.db.Where("user_id = ? AND digest = ? AND user_id IN (?)",u.ID,recoveryDigest(u.ID,code),active).Delete(&MFARecovery{})
 return result.Error==nil&&result.RowsAffected==1
}
func (a *App) mfaStatus(w http.ResponseWriter,r *http.Request){
 u:=a.currentUser(r);var count int64
 if a.db.Model(&MFARecovery{}).Where("user_id = ?",u.ID).Count(&count).Error!=nil{writeJSON(w,503,map[string]string{"detail":"MFA status unavailable"});return}
 writeJSON(w,200,map[string]any{"enabled":u.MFAEnabled,"recovery_codes_remaining":count})
}
func (a *App) mfaInput(w http.ResponseWriter,r *http.Request)(*User,string,bool){
 var input struct{Password string `json:"password"`;Code string `json:"code"`}
 d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,8192));d.DisallowUnknownFields()
 u:=a.currentUser(r)
 w.Header().Set("Cache-Control","no-store")
 if u==nil||u.Disabled{writeJSON(w,401,map[string]string{"detail":"active account required"});return nil,"",false}
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF||len(input.Password)>1024||len(input.Code)>64{writeJSON(w,400,map[string]string{"detail":"invalid MFA request"});return nil,"",false}
 if retry:=failedLogins.retryAfter(u.Username,time.Now().UTC());retry>0{w.Header().Set("Retry-After",strconv.Itoa(int((retry+time.Second-1)/time.Second)));writeJSON(w,429,map[string]string{"detail":"too many attempts"});return nil,"",false}
 if !verifyPassword(u.PasswordHash,input.Password){failedLogins.fail(u.Username,time.Now().UTC());writeJSON(w,401,map[string]string{"detail":"current password rejected"});return nil,"",false}
 return u,input.Code,true
}
func (a *App) mfaEnroll(w http.ResponseWriter,r *http.Request){
 u,_,ok:=a.mfaInput(w,r);if !ok{return}
 if u.MFAEnabled{writeJSON(w,409,map[string]string{"detail":"MFA already enabled"});return}
 b,err:=mfaRandom(20);if err!=nil{writeJSON(w,503,map[string]string{"detail":"MFA enrollment unavailable"});return};seed:=mfaEncoding.EncodeToString(b)
 secret,err:=a.sealMFA(u.ID,seed);if err!=nil{writeJSON(w,503,map[string]string{"detail":"MFA encryption unavailable"});return}
 pending:=MFAEnrollment{UserID:u.ID,Secret:secret,ExpiresAt:time.Now().UTC().Add(10*time.Minute)}
 if a.db.Save(&pending).Error!=nil{writeJSON(w,503,map[string]string{"detail":"MFA enrollment could not be saved"});return}
 label:=url.PathEscape("ReForge:"+u.Username)
 uri:="otpauth://totp/"+label+"?"+url.Values{"secret":{seed},"issuer":{"ReForge"},"algorithm":{"SHA1"},"digits":{"6"},"period":{"30"}}.Encode()
 writeJSON(w,200,map[string]string{"secret":seed,"otpauth_uri":uri})
}
func (a *App) mfaConfirm(w http.ResponseWriter,r *http.Request){
 u,code,ok:=a.mfaInput(w,r);if !ok{return}
 if u.MFAEnabled{writeJSON(w,409,map[string]string{"detail":"MFA already enabled"});return}
 var pending MFAEnrollment
 if a.db.First(&pending,"user_id = ? AND expires_at > ?",u.ID,time.Now().UTC()).Error!=nil{writeJSON(w,409,map[string]string{"detail":"start a new MFA enrollment"});return}
 seed,err:=a.openMFA(u.ID,pending.Secret);if err!=nil{writeJSON(w,503,map[string]string{"detail":"MFA encryption unavailable"});return}
 step,valid:=matchTOTPStep(seed,code,time.Now().UTC(),0)
 if !valid{failedLogins.fail(u.Username,time.Now().UTC());writeJSON(w,401,map[string]string{"detail":"invalid authenticator code"});return}
 codes:=make([]string,10);records:=make([]MFARecovery,10)
 for i:=range codes{b,err:=mfaRandom(16);if err!=nil{writeJSON(w,503,map[string]string{"detail":"recovery code generation failed"});return};codes[i]=mfaEncoding.EncodeToString(b);records[i]=MFARecovery{UserID:u.ID,Digest:recoveryDigest(u.ID,codes[i])}}
 err=a.db.Transaction(func(tx *gorm.DB)error{
  deleted:=tx.Where("user_id = ? AND secret = ? AND expires_at > ?",u.ID,pending.Secret,time.Now().UTC()).Delete(&MFAEnrollment{})
  if deleted.Error!=nil||deleted.RowsAffected!=1{return fmt.Errorf("enrollment changed")}
  updated:=tx.Model(&User{}).Where("id = ? AND mfa_enabled = ? AND disabled = ? AND password_hash = ?",u.ID,false,false,u.PasswordHash).Updates(map[string]any{"mfa_enabled":true,"mfa_secret":pending.Secret,"mfa_last_step":step,"mfa_revision":randomToken(32)})
  if updated.Error!=nil||updated.RowsAffected!=1{return fmt.Errorf("account changed")}
  if err:=tx.Where("user_id = ?",u.ID).Delete(&MFARecovery{}).Error;err!=nil{return err}
  if err:=tx.Create(&records).Error;err!=nil{return err}
  if err:=tx.Where("user_id = ?",u.ID).Delete(&Session{}).Error;err!=nil{return err}
  return tx.Where("user_id = ?",u.ID).Delete(&PXEAccessToken{}).Error
 })
 if err!=nil{writeJSON(w,409,map[string]string{"detail":"MFA enrollment could not be confirmed"});return}
 failedLogins.clear(u.Username);a.audit(r,"mfa-enable","user",u.ID,true,"")
 writeJSON(w,200,map[string]any{"enabled":true,"recovery_codes":codes,"reauthenticate":true})
}
func (a *App) mfaDisable(w http.ResponseWriter,r *http.Request){
 u,code,ok:=a.mfaInput(w,r);if !ok{return}
 if !u.MFAEnabled||!a.consumeMFA(u,code,time.Now().UTC()){failedLogins.fail(u.Username,time.Now().UTC());writeJSON(w,401,map[string]string{"detail":"valid second factor required"});return}
 err:=a.db.Transaction(func(tx *gorm.DB)error{
  result:=tx.Model(&User{}).Where("id = ? AND mfa_enabled = ? AND mfa_secret = ? AND disabled = ? AND password_hash = ?",u.ID,true,u.MFASecret,false,u.PasswordHash).Updates(map[string]any{"mfa_enabled":false,"mfa_secret":"","mfa_last_step":0,"mfa_revision":randomToken(32)})
  if result.Error!=nil||result.RowsAffected!=1{return fmt.Errorf("account changed")}
  if err:=tx.Where("user_id = ?",u.ID).Delete(&MFARecovery{}).Error;err!=nil{return err}
  if err:=tx.Where("user_id = ?",u.ID).Delete(&MFAEnrollment{}).Error;err!=nil{return err}
  if err:=tx.Where("user_id = ?",u.ID).Delete(&PXEAccessToken{}).Error;err!=nil{return err}
  return tx.Where("user_id = ?",u.ID).Delete(&Session{}).Error
 })
 if err!=nil{writeJSON(w,409,map[string]string{"detail":"MFA could not be disabled"});return}
 failedLogins.clear(u.Username);a.audit(r,"mfa-disable","user",u.ID,true,"")
 writeJSON(w,200,map[string]bool{"enabled":false,"reauthenticate":true})
}
