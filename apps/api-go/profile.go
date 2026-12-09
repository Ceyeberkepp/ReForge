package main
import (
 "encoding/json"
 "io"
 "net/http"
 "net/mail"
 "strings"
)
func validProfileFields(name,email string) bool {
 name=strings.TrimSpace(name);email=strings.TrimSpace(email)
 if len(name)>120||len(email)>254||strings.ContainsAny(name,"\r\n\x00"){return false}
 if email==""{return true}
 parsed,err:=mail.ParseAddress(email)
 return err==nil&&parsed.Address==email&&parsed.Name==""
}
func (a *App) getProfile(w http.ResponseWriter,r *http.Request){
 u:=a.currentUser(r)
 if u==nil{writeJSON(w,401,map[string]string{"detail":"authentication required"});return}
 writeJSON(w,200,u)
}
func (a *App) saveProfile(w http.ResponseWriter,r *http.Request){
 u:=a.currentUser(r)
 if u==nil{writeJSON(w,401,map[string]string{"detail":"authentication required"});return}
 var input struct{DisplayName string `json:"display_name"`;Email string `json:"email"`}
 d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF||!validProfileFields(input.DisplayName,input.Email){writeJSON(w,400,map[string]string{"detail":"invalid profile details"});return}
 result:=a.db.Model(&User{}).Where("id = ? AND disabled = ?",u.ID,false).Updates(map[string]any{"display_name":strings.TrimSpace(input.DisplayName),"email":strings.TrimSpace(input.Email)})
 if result.Error!=nil||result.RowsAffected!=1{writeJSON(w,409,map[string]string{"detail":"profile update failed"});return}
 u.DisplayName=strings.TrimSpace(input.DisplayName);u.Email=strings.TrimSpace(input.Email)
 a.audit(r,"profile-update","user",u.ID,true,"")
 writeJSON(w,200,u)
}
