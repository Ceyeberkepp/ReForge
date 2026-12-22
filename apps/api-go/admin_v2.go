package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var allPermissions = []string{
	"pxe.login","pxe.install","pxe.capture","pxe.iso","pxe.gold","pxe.clone","pxe.diagnostics",
	"admin.users","admin.groups","admin.pxe","admin.branding",
	"dashboard.read","images.read","images.write","images.delete","isos.read","isos.write","isos.delete",
	"clones.read","clones.write","clones.delete","drivers.read","drivers.write","drivers.delete",
	"software.read","software.write","software.delete","hosts.read","hosts.write","hosts.delete",
	"departments.read","departments.write","departments.delete","deployments.read","deployments.create","deployments.control",
	"directory.read","directory.write","pxe.settings.read","pxe.settings.write","audit.read","installation.manage","compliance.read","compliance.review",
}

func groupDTO(g UserGroup) UserGroupDTO {
	return UserGroupDTO{ID:g.ID,Name:g.Name,Description:g.Description,Permissions:g.Permissions.Values(),CreatedAt:g.CreatedAt}
}

func (a *App) userPermissions(u *User) map[string]bool {
	out := map[string]bool{}
	if u == nil { return out }
	if strings.EqualFold(u.Role,"admin") {
		for _, p := range allPermissions { out[p]=true }
		return out
	}
	if u.GroupID != nil {
		var g UserGroup
		if a.db.First(&g,"id = ?",*u.GroupID).Error == nil {
			for _, p := range g.Permissions.Values() { out[p]=true }
		}
	}
	return expandPermissions(out)
}

func (a *App) hasPermission(u *User, permission string) bool {
	return a.userPermissions(u)[permission]
}

func (a *App) requireAdminPermission(w http.ResponseWriter, r *http.Request, permission string) bool {
	u := a.currentUser(r)
	if !a.hasPermission(u,permission) {
		writeJSON(w,http.StatusForbidden,map[string]string{"detail":"permission denied"})
		return false
	}
	return true
}

func (a *App) listAdminUsers(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w,r,"admin.users") { return }
	var users []User
	a.db.Order("username").Find(&users)
	writeJSON(w,200,users)
}

func (a *App) saveAdminUser(w http.ResponseWriter, r *http.Request) {
	if !a.requireFullAdmin(w,r) { return }
	if !a.requireAdminPermission(w,r,"admin.users") { return }
	var input struct {
		Username string `json:"username"`
		DisplayName string `json:"display_name"`
		Email string `json:"email"`
		Password string `json:"password"`
		Role string `json:"role"`
		GroupID *string `json:"group_id"`
		Disabled bool `json:"disabled"`
	}
	if decodeJSON(r,&input) != nil || strings.TrimSpace(input.Username)=="" {
		writeJSON(w,400,map[string]string{"detail":"username is required"}); return
	}
	if !validProfileFields(input.DisplayName,input.Email) || len(strings.TrimSpace(input.Username))>120 || len(input.Password)>1024 {writeJSON(w,400,map[string]string{"detail":"invalid account details"});return}
	if input.GroupID!=nil {var group UserGroup;if a.db.First(&group,"id = ?",*input.GroupID).Error!=nil{writeJSON(w,400,map[string]string{"detail":"permission group not found"});return}}
	if input.Role!="" && input.Role!="user" && input.Role!="admin" { writeJSON(w,400,map[string]string{"detail":"invalid role"}); return }
	id := chi.URLParam(r,"id")
	if actor:=a.currentUser(r); actor!=nil && actor.ID==id && (input.Disabled || input.Role!="admin") { writeJSON(w,400,map[string]string{"detail":"cannot disable or demote your own administrator account"}); return }
	if id == "" {
		if len(input.Password) < 12 { writeJSON(w,400,map[string]string{"detail":"password must be at least 12 characters"}); return }
		u := User{ID:uuid.NewString(),Username:strings.TrimSpace(input.Username),DisplayName:strings.TrimSpace(input.DisplayName),Email:strings.TrimSpace(input.Email),PasswordHash:hashPassword(input.Password),Role:input.Role,GroupID:input.GroupID,Disabled:input.Disabled,CreatedAt:time.Now().UTC()}
		if u.Role == "" { u.Role="user" }
		if a.db.Create(&u).Error != nil { writeJSON(w,409,map[string]string{"detail":"user could not be created"}); return }
		a.audit(r,"create","user",u.ID,true,"")
		writeJSON(w,200,u); return
	}
	var u User
	if a.db.First(&u,"id = ?",id).Error != nil { writeJSON(w,404,map[string]string{"detail":"user not found"}); return }
	u.Username=strings.TrimSpace(input.Username); u.DisplayName=strings.TrimSpace(input.DisplayName);u.Email=strings.TrimSpace(input.Email);u.Role=input.Role; if u.Role=="" {u.Role="user"}; u.GroupID=input.GroupID; u.Disabled=input.Disabled
	if input.Password!="" {
		if len(input.Password)<12 { writeJSON(w,400,map[string]string{"detail":"password must be at least 12 characters"}); return }
		u.PasswordHash=hashPassword(input.Password)
	}
	if a.db.Model(&User{}).Where("id = ?",u.ID).Updates(map[string]any{"username":u.Username,"display_name":u.DisplayName,"email":u.Email,"role":u.Role,"group_id":u.GroupID,"disabled":u.Disabled,"password_hash":u.PasswordHash}).Error != nil { writeJSON(w,400,map[string]string{"detail":"user could not be saved"}); return }
	a.audit(r,"save","user",u.ID,true,"")
	writeJSON(w,200,u)
}

func (a *App) deleteAdminUser(w http.ResponseWriter, r *http.Request) {
	if !a.requireFullAdmin(w,r) { return }
	if !a.requireAdminPermission(w,r,"admin.users") { return }
	id:=chi.URLParam(r,"id")
	u:=a.currentUser(r)
	if u!=nil && u.ID==id { writeJSON(w,400,map[string]string{"detail":"you cannot delete your own account"}); return }
	err:=a.db.Delete(&User{},"id = ?",id).Error
	a.audit(r,"delete","user",id,err==nil,"")
	if err!=nil { writeJSON(w,400,map[string]string{"detail":"delete failed"}); return }
	w.WriteHeader(204)
}

func (a *App) listGroups(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w,r,"admin.groups") { return }
	var rows []UserGroup
	a.db.Order("name").Find(&rows)
	out:=make([]UserGroupDTO,0,len(rows))
	for _,g:=range rows { out=append(out,groupDTO(g)) }
	writeJSON(w,200,map[string]any{"groups":out,"available_permissions":allPermissions})
}

func (a *App) saveGroup(w http.ResponseWriter, r *http.Request) {
	if !a.requireFullAdmin(w,r) { return }
	if !a.requireAdminPermission(w,r,"admin.groups") { return }
	var input UserGroupDTO
	if decodeJSON(r,&input)!=nil || strings.TrimSpace(input.Name)=="" { writeJSON(w,400,map[string]string{"detail":"group name is required"}); return }
	id:=chi.URLParam(r,"id")
	if id=="" { id=uuid.NewString() }
	valid:=map[string]bool{}; for _,p:=range allPermissions {valid[p]=true}
	perms:=[]string{}; seen:=map[string]bool{}; for _,p:=range input.Permissions {if !valid[p] {writeJSON(w,400,map[string]string{"detail":"unknown permission"});return};if !seen[p] {perms=append(perms,p);seen[p]=true}}
	g:=UserGroup{ID:id,Name:strings.TrimSpace(input.Name),Description:input.Description,Permissions:list(perms),CreatedAt:time.Now().UTC()}
	if chi.URLParam(r,"id")!="" { var existing UserGroup; if a.db.First(&existing,"id = ?",id).Error!=nil { writeJSON(w,404,map[string]string{"detail":"group not found"}); return }; g.CreatedAt=existing.CreatedAt }
	if a.db.Save(&g).Error!=nil { writeJSON(w,409,map[string]string{"detail":"group could not be saved"}); return }
	a.audit(r,"save","group",g.ID,true,"")
	writeJSON(w,200,groupDTO(g))
}

func (a *App) deleteGroup(w http.ResponseWriter, r *http.Request) {
	if !a.requireFullAdmin(w,r) { return }
	if !a.requireAdminPermission(w,r,"admin.groups") { return }
	id:=chi.URLParam(r,"id")
	var count int64; a.db.Model(&User{}).Where("group_id = ?",id).Count(&count)
	if count>0 { writeJSON(w,409,map[string]string{"detail":"group is assigned to users"}); return }
	err:=a.db.Delete(&UserGroup{},"id = ?",id).Error
	a.audit(r,"delete","group",id,err==nil,"")
	if err!=nil { writeJSON(w,400,map[string]string{"detail":"delete failed"}); return }
	w.WriteHeader(204)
}

func (a *App) listISOs(w http.ResponseWriter,r *http.Request){var rows []ISOImage;if err:=a.db.Order("created_at desc").Find(&rows).Error;err!=nil{writeJSON(w,503,map[string]string{"detail":"ISO catalog unavailable"});return};for i:=range rows{rows[i].FileStatus=contentFileState(rows[i].SourcePath)};writeJSON(w,200,rows)}
func (a *App) saveISO(w http.ResponseWriter,r *http.Request){
	if !a.requireAdminPermission(w,r,"isos.write"){return}
	var row ISOImage;if decodeJSON(r,&row)!=nil||strings.TrimSpace(row.Name)==""{writeJSON(w,400,map[string]string{"detail":"name is required"});return}
	if row.Architecture==""{row.Architecture="x86_64"}
	if id:=chi.URLParam(r,"id");id!=""{
		row.ID=id
		current,err:=a.saveISOMetadata(row)
		if err!=nil{writeJSON(w,409,map[string]string{"detail":"ISO file or catalog record changed; reload before saving"});return}
		row=current
	}else{
		row.ID=uuid.NewString();row.CreatedAt=time.Now().UTC()
		if a.db.Create(&row).Error!=nil{writeJSON(w,409,map[string]string{"detail":"ISO could not be created"});return}
	}
	a.audit(r,"save","iso",row.ID,true,"");writeJSON(w,200,row)
}
func (a *App) deleteISO(w http.ResponseWriter,r *http.Request){if !a.requireAdminPermission(w,r,"isos.delete"){return};id:=chi.URLParam(r,"id");err:=a.db.Delete(&ISOImage{},"id = ?",id).Error;a.audit(r,"delete","iso",id,err==nil,"");if err!=nil{writeJSON(w,400,map[string]string{"detail":"delete failed"});return};w.WriteHeader(204)}

func (a *App) listClones(w http.ResponseWriter,r *http.Request){var rows []CloneImage;a.db.Order("created_at desc").Find(&rows);writeJSON(w,200,rows)}
func (a *App) saveClone(w http.ResponseWriter,r *http.Request){
	if !a.requireAdminPermission(w,r,"clones.write"){return}
	var row CloneImage;if decodeJSON(r,&row)!=nil||strings.TrimSpace(row.Name)==""{writeJSON(w,400,map[string]string{"detail":"name is required"});return}
	if id:=chi.URLParam(r,"id");id!=""{row.ID=id}else{row.ID=uuid.NewString();row.CreatedAt=time.Now().UTC()}
	if a.db.Save(&row).Error!=nil{writeJSON(w,409,map[string]string{"detail":"clone image could not be saved"});return};a.audit(r,"save","clone-image",row.ID,true,"");writeJSON(w,200,row)
}
func (a *App) deleteClone(w http.ResponseWriter,r *http.Request){if !a.requireAdminPermission(w,r,"clones.delete"){return};id:=chi.URLParam(r,"id");err:=a.db.Delete(&CloneImage{},"id = ?",id).Error;a.audit(r,"delete","clone-image",id,err==nil,"");if err!=nil{writeJSON(w,400,map[string]string{"detail":"delete failed"});return};w.WriteHeader(204)}

func (a *App) uploadBrandingAsset(w http.ResponseWriter,r *http.Request){
	if !a.requireAdminPermission(w,r,"admin.branding"){return}
	kind:=chi.URLParam(r,"kind");if kind!="logo"&&kind!="background"{writeJSON(w,400,map[string]string{"detail":"asset must be logo or background"});return}
	if err:=r.ParseMultipartForm(8<<20);err!=nil{writeJSON(w,400,map[string]string{"detail":"invalid upload"});return}
	file,h,err:=r.FormFile("file");if err!=nil{writeJSON(w,400,map[string]string{"detail":"file is required"});return};defer file.Close()
	ct:=h.Header.Get("Content-Type");if !strings.HasPrefix(ct,"image/png")&&!strings.HasPrefix(ct,"image/jpeg")&&!strings.HasPrefix(ct,"image/webp"){writeJSON(w,400,map[string]string{"detail":"PNG, JPEG or WebP required"});return}
	data,err:=io.ReadAll(io.LimitReader(file,8<<20));if err!=nil||len(data)==0{writeJSON(w,400,map[string]string{"detail":"could not read image"});return}
	row:=BrandingAsset{ID:kind,ContentType:ct,Data:data,UpdatedAt:time.Now().UTC()}
	if a.db.Save(&row).Error!=nil{writeJSON(w,500,map[string]string{"detail":"asset could not be saved"});return}
	a.audit(r,"upload","pxe-branding",kind,true,"")
	writeJSON(w,200,map[string]any{"ok":true,"url":"/boot/assets/"+kind,"content_type":ct})
}

func (a *App) getBrandingAsset(w http.ResponseWriter,r *http.Request){
	kind:=chi.URLParam(r,"kind");var row BrandingAsset
	if a.db.First(&row,"id = ?",kind).Error!=nil{if kind=="logo"{w.Header().Set("Content-Type","image/svg+xml");w.Write(defaultReforgeLogo);return};http.NotFound(w,r);return}
	w.Header().Set("Content-Type",row.ContentType);w.Header().Set("Cache-Control","public, max-age=60");w.Write(row.Data)
}

func (a *App) basicPXEUser(r *http.Request) *User {
	username,password,ok:=r.BasicAuth();if !ok{return nil}
	var u User;if a.db.First(&u,"username = ? AND disabled = ?",username,false).Error!=nil||u.MFAEnabled||!verifyPassword(u.PasswordHash,password){return nil}
	return &u
}

func (a *App) pxeCatalog(w http.ResponseWriter,r *http.Request){
	u:=a.basicPXEUser(r)
	if u==nil||!a.hasPermission(u,"pxe.login"){
		w.Header().Set("WWW-Authenticate",`Basic realm="ReForge PXE"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	token:=a.newPXEAccessToken(u)
	perms:=a.userPermissions(u)
	w.Header().Set("Content-Type","text/plain")
	fmt.Fprintln(w,"#!ipxe")
	fmt.Fprintln(w,"menu ReForge | Deployment Center")
	fmt.Fprintln(w,"item --gap -- ==================================================")
	fmt.Fprintln(w,"item --gap -- STEP 1 / SELECT INSTALLATION SOURCE")
	if perms["pxe.install"] {
		if perms["pxe.iso"] { fmt.Fprintln(w,"item install-iso ISO Image - Install operating system") }
		if perms["pxe.gold"] { fmt.Fprintln(w,"item install-gold Gold Image - Deploy prepared system") }
		if perms["pxe.clone"] { fmt.Fprintln(w,"item install-clone Clone Image - Same-device recovery") }
	}
	if perms["pxe.capture"] {
		fmt.Fprintln(w,"item --gap -- IMAGE CAPTURE")
		if perms["pxe.gold"] { fmt.Fprintln(w,"item capture-gold Capture as Gold Image") }
		if perms["pxe.clone"] { fmt.Fprintln(w,"item capture-clone Capture as Clone Image") }
	}
	if perms["pxe.diagnostics"] { fmt.Fprintln(w,"item diagnostics Diagnostics") }
	fmt.Fprintln(w,"item --gap -- SYSTEM")
	fmt.Fprintln(w,"item local Boot installed operating system")
	fmt.Fprintln(w,"item --gap -- Arrow keys: navigate | Enter: select | Esc: exit")
	fmt.Fprintln(w,"choose --default local action && goto ${action} || goto local")
	if perms["pxe.install"]&&perms["pxe.iso"] {
		fmt.Fprintln(w,":install-iso")
		fmt.Fprintf(w,"chain %s/boot/sources.ipxe?type=iso&token=%s&mac=${net0/mac}&uuid=${uuid} || goto local\n",a.pxeServerURL(),token)
	}
	if perms["pxe.install"]&&perms["pxe.gold"] {
		fmt.Fprintln(w,":install-gold")
		fmt.Fprintf(w,"chain %s/boot/sources.ipxe?type=gold&token=%s&mac=${net0/mac}&uuid=${uuid} || goto local\n",a.pxeServerURL(),token)
	}
	if perms["pxe.install"]&&perms["pxe.clone"] {
		fmt.Fprintln(w,":install-clone")
		fmt.Fprintf(w,"chain %s/boot/sources.ipxe?type=clone&token=%s&mac=${net0/mac}&uuid=${uuid} || goto local\n",a.pxeServerURL(),token)
	}
	if perms["pxe.capture"]&&perms["pxe.gold"] {
		fmt.Fprintln(w,":capture-gold")
		fmt.Fprintf(w,"chain %s/boot/action.ipxe?action=capture&type=gold&token=%s&mac=${net0/mac}&uuid=${uuid} || goto local\n",a.pxeServerURL(),token)
	}
	if perms["pxe.capture"]&&perms["pxe.clone"] {
		fmt.Fprintln(w,":capture-clone")
		fmt.Fprintf(w,"chain %s/boot/action.ipxe?action=capture&type=clone&token=%s&mac=${net0/mac}&uuid=${uuid} || goto local\n",a.pxeServerURL(),token)
	}
	if perms["pxe.diagnostics"] {
		fmt.Fprintln(w,":diagnostics")
		fmt.Fprintln(w,"echo ReForge diagnostics")
		fmt.Fprintln(w,"sleep 2")
		fmt.Fprintln(w,"goto local")
	}
	fmt.Fprintln(w,":local")
	fmt.Fprintln(w,"exit")
}

func (a *App) pxeServerURL() string {
	var p PXEConfig
	if a.db.First(&p,"id = ?","default").Error==nil&&strings.TrimSpace(p.ServerURL)!="" {
		return strings.TrimRight(p.ServerURL,"/")
	}
	return "http://reforge.local:5173"
}

func (a *App) pxeSources(w http.ResponseWriter,r *http.Request){
	u:=a.pxeUserFromToken(r)
	if u==nil||!a.hasPermission(u,"pxe.login"){w.WriteHeader(http.StatusUnauthorized);return}
	token:=r.URL.Query().Get("token")
	typ:=r.URL.Query().Get("type")
	needed:="pxe."+typ
	if !a.hasPermission(u,"pxe.install")||!a.hasPermission(u,needed){w.WriteHeader(http.StatusForbidden);return}
	var p PXEConfig
	a.db.First(&p,"id = ?","default")
	title:=strings.TrimSpace(p.InstallTitle);if title==""{title="Install operating system"}
	subtitle:=strings.TrimSpace(p.InstallSubtitle)
	w.Header().Set("Content-Type","text/plain")
	fmt.Fprintln(w,"#!ipxe")
	if p.ShowBackground { fmt.Fprintln(w,"console --picture "+a.pxeServerURL()+"/boot/assets/background ||") }
	fmt.Fprintln(w,"menu ReForge | "+pxeMenuText(title))
	fmt.Fprintln(w,"item --gap -- ==================================================")
	fmt.Fprintf(w,"item --gap -- STEP 2 / SELECT %s IMAGE\n",strings.ToUpper(pxeMenuText(typ)))
	if subtitle!="" { fmt.Fprintln(w,"item --gap -- "+pxeMenuText(subtitle)) }
	count:=0
	switch typ{
	case "iso":
		var rows []ISOImage
		a.db.Where("enabled = ?",true).Order("name").Find(&rows)
		for _,x:=range rows{if !availablePXEISO(a.cfg.ContentRoot,x){continue};fmt.Fprintf(w,"item %s %s %s\n",x.ID,pxeMenuText(x.Name),pxeMenuText(x.Version));count++}
	case "gold":
		var rows []GoldImage
		a.db.Order("name").Find(&rows)
		for _,x:=range rows{
			if validateQueueImage(a.cfg.ContentRoot,x)!=nil { continue }
			fmt.Fprintf(w,"item %s %s v%s\n",x.ID,pxeMenuText(x.Name),pxeMenuText(x.ImageVersion));count++
		}
	case "clone":
		macRaw:=r.URL.Query().Get("mac")
		mac,err:=normalizeMAC(macRaw)
		var host Host
		if err==nil {
			err=a.db.First(&host,"mac_address = ?",mac).Error
		} else if uuidRaw:=strings.TrimSpace(r.URL.Query().Get("uuid"));uuidRaw!="" {
			err=a.db.First(&host,"hardware_uuid = ?",uuidRaw).Error
		}
		if err==nil && host.ID!="" {
			var rows []CloneImage
			a.db.Where("enabled = ? AND source_host_id = ?",true,host.ID).Order("name").Find(&rows)
			for _,x:=range rows{fmt.Fprintf(w,"item %s %s\n",x.ID,pxeMenuText(x.Name));count++}
		}
	default:
		w.WriteHeader(http.StatusBadRequest);return
	}
	if count==0 { fmt.Fprintln(w,"item none No deployment sources available") }
	fmt.Fprintln(w,"item --gap -- NAVIGATION")
	fmt.Fprintln(w,"item cancel Exit to local boot")
	fmt.Fprintln(w,"choose --default cancel source && goto selected || exit")
	fmt.Fprintln(w,":selected")
	fmt.Fprintln(w,"iseq ${source} cancel && exit ||")
	fmt.Fprintln(w,"iseq ${source} none && exit ||")
	fmt.Fprintf(w,"chain %s/boot/action.ipxe?action=install&type=%s&source=${source}&token=%s&mac=${net0/mac}&uuid=${uuid} || exit\n",a.pxeServerURL(),typ,token)
}

func (a *App) pxeAction(w http.ResponseWriter,r *http.Request){
	u:=a.pxeUserFromToken(r)
	if u==nil||!a.hasPermission(u,"pxe.login"){w.WriteHeader(http.StatusUnauthorized);return}
	action:=r.URL.Query().Get("action")
	typ:=r.URL.Query().Get("type")
	source:=r.URL.Query().Get("source")
	if action=="install"&&!a.hasPermission(u,"pxe.install"){w.WriteHeader(http.StatusForbidden);return}
	if action=="capture"&&!a.hasPermission(u,"pxe.capture"){w.WriteHeader(http.StatusForbidden);return}
	if !a.hasPermission(u,"pxe."+typ){w.WriteHeader(http.StatusForbidden);return}
	macRaw:=strings.TrimSpace(r.URL.Query().Get("mac"))
	uuidRaw:=strings.TrimSpace(r.URL.Query().Get("uuid"))
	mac:=""
	if macRaw!="" {
		if normalized,err:=normalizeMAC(macRaw);err==nil { mac=normalized }
	}
	if mac==""&&uuidRaw==""{w.WriteHeader(http.StatusBadRequest);return}
	if !validPXEActionType(action,typ,source) { w.WriteHeader(http.StatusBadRequest);return }
	approval:=""
	if action=="install" {
		switch typ {
		case "iso":
			var row ISOImage
			if a.db.First(&row,"id = ? AND enabled = ?",source,true).Error!=nil {w.WriteHeader(http.StatusNotFound);return}
			if !availablePXEISO(a.cfg.ContentRoot,row){w.WriteHeader(http.StatusUnprocessableEntity);return}
			approval=pxeISOApproval(row)
		case "gold":
			var row GoldImage
			if a.db.First(&row,"id = ?",source).Error!=nil || validateQueueImage(a.cfg.ContentRoot,row)!=nil {w.WriteHeader(http.StatusUnprocessableEntity);return}
			approval=imageApproval(row)
		case "clone":
			var row CloneImage
			if a.db.First(&row,"id = ? AND enabled = ?",source,true).Error!=nil {w.WriteHeader(http.StatusNotFound);return}
			var host Host
			query:=a.db
			if mac!="" {query=query.Where("mac_address = ?",mac)} else {query=query.Where("hardware_uuid = ?",uuidRaw)}
			if query.First(&host).Error!=nil || !cloneMatchesHost(row,host) {
				w.WriteHeader(http.StatusForbidden);return
			}
			approval=pxeCloneApproval(row)
		}
	}
	task:=PXETask{ID:uuid.NewString(),HostMAC:mac,HostUUID:uuidRaw,Action:action,SourceType:typ,SourceID:source,SourceApproval:approval,RequestedBy:u.Username,Status:"queued",CreatedAt:time.Now().UTC()}
	if a.db.Create(&task).Error!=nil{w.WriteHeader(http.StatusInternalServerError);return}
	a.audit(r,"queue-"+action,"pxe-task",task.ID,true,typ)
	var p PXEConfig
	a.db.First(&p,"id = ?","default")
	w.Header().Set("Content-Type","text/plain")
	fmt.Fprintln(w,"#!ipxe")
	if p.ShowBackground { fmt.Fprintln(w,"console --picture "+a.pxeServerURL()+"/boot/assets/background ||") }
	if strings.TrimSpace(p.BrandName)!="" { fmt.Fprintln(w,"echo "+p.BrandName) }
	if action=="capture" {
		title:=strings.TrimSpace(p.CaptureTitle);if title==""{title="Capture image"}
		fmt.Fprintln(w,"echo "+title)
		if strings.TrimSpace(p.CaptureSubtitle)!="" { fmt.Fprintln(w,"echo "+p.CaptureSubtitle) }
	} else {
		title:=strings.TrimSpace(p.LoadingTitle);if title==""{title="ReForge is preparing this device"}
		fmt.Fprintln(w,"echo "+title)
		if strings.TrimSpace(p.LoadingMessage)!="" { fmt.Fprintln(w,"echo "+p.LoadingMessage) }
	}
	fmt.Fprintln(w,"echo")
	fmt.Fprintln(w,"echo Task: "+task.ID)
	fmt.Fprintln(w,"echo Requested by: "+u.Username)
	fmt.Fprintln(w,"echo Waiting for authorized imaging node...")
	fmt.Fprintln(w,"sleep 3")
	fmt.Fprintln(w,"exit")
}

func decodeJSON(r *http.Request,v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func (a *App) newPXEAccessToken(u *User) string {
	token:=randomToken(32)
	_ = a.db.Create(&PXEAccessToken{Token:token,UserID:u.ID,MFARevision:u.MFARevision,ExpiresAt:time.Now().UTC().Add(10*time.Minute),CreatedAt:time.Now().UTC()}).Error
	return token
}

func (a *App) pxeUserFromToken(r *http.Request) *User {
	token:=strings.TrimSpace(r.URL.Query().Get("token"))
	if token=="" { return nil }
	var t PXEAccessToken
	if a.db.First(&t,"token = ? AND expires_at > ?",token,time.Now().UTC()).Error!=nil { return nil }
	var u User
	if a.db.First(&u,"id = ? AND disabled = ?",t.UserID,false).Error!=nil||u.MFAEnabled||!validMFASession(u.MFARevision,t.MFARevision,false) { return nil }
	return &u
}
