package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code string `json:"code"`
	}
	// Bound unauthenticated login payloads before JSON parsing and password work.
	// Require exactly one JSON object; trailing content is not a valid login.
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, map[string]string{"detail": "invalid request"})
		return
	}
	if retry := failedLogins.retryAfter(input.Username, time.Now().UTC()); retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((retry+time.Second-1)/time.Second)))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"detail": "too many login attempts; retry later"})
		return
	}
	// Nova per-IP bucket on top of the account lockout: caps password
	// spraying across usernames and Argon2 CPU use from one source.
	if !allowUnauth(w, r, loginIPLimiter, "too many login attempts; retry later") {
		return
	}
	var u User
	if a.db.First(&u, "username = ? AND disabled = ?", input.Username, false).Error != nil || !verifyPassword(u.PasswordHash, input.Password) {
		failedLogins.fail(input.Username, time.Now().UTC())
		a.audit(r, "login", "session", "", false, "invalid credentials")
		time.Sleep(250 * time.Millisecond)
		writeJSON(w, 401, map[string]string{"detail": "invalid credentials"})
		return
	}
	if u.MFAEnabled {
		if input.Code=="" {writeJSON(w,401,map[string]any{"detail":"second factor required","mfa_required":true});return}
		if !a.consumeMFA(&u,input.Code,time.Now().UTC()) {failedLogins.fail(input.Username,time.Now().UTC());a.audit(r,"login","session","",false,"second factor rejected");writeJSON(w,401,map[string]any{"detail":"invalid or previously used verification code","mfa_required":true});return}
	}
	failedLogins.clear(input.Username)
	s := Session{
		MFARevision: u.MFARevision,
		Token:     randomToken(48),
		UserID:    u.ID,
		ExpiresAt: time.Now().UTC().Add(12 * time.Hour),
		CreatedAt: time.Now().UTC(),
	}
	if a.db.Create(&s).Error != nil {
		writeJSON(w, 500, map[string]string{"detail": "unable to create session"})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "reforge_session",
		Value:    s.Token,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   43200,
	})
	a.audit(r, "login", "session", s.Token[:8], true, "")
	writeJSON(w, 200, map[string]any{"username": u.Username, "role": u.Role})
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("reforge_session"); err == nil {
		_ = a.db.Delete(&Session{}, "token = ?", c.Value).Error
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "reforge_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	u := a.currentUser(r)
	writeJSON(w, 200, map[string]any{"username": u.Username, "role": u.Role, "permissions": a.userPermissions(u)})
}

func (a *App) health(w http.ResponseWriter, r *http.Request) {
	sqlDB, err := a.db.DB()
	if err != nil || sqlDB.Ping() != nil {
		writeJSON(w, 503, map[string]any{"status": "degraded"})
		return
	}
	writeJSON(w, 200, map[string]any{
		"status": "ok", "service": "reforge-api", "version": "0.3.0", "database": a.cfg.DBDriver,
		"novaEngine": novaEngineStats(),
	})
}

func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	// Inventory counts + gold-image health via the Nova Engine cache (5s TTL,
	// see nova_adapter.go); deployment queue counts stay fresh per request.
	result,err:=dashboardInventory(time.Now().UTC(),func() (map[string]any,error) {
		inventory:=map[string]any{}
		for key,model:=range map[string]any{
			"images":&GoldImage{},"isos":&ISOImage{},"clones":&CloneImage{},"drivers":&DriverPack{},
			"departments":&Department{},"software":&SoftwarePackage{},"hosts":&Host{},
		}{
			var n int64
			if err:=a.db.Model(model).Count(&n).Error;err!=nil{return nil,err}
			inventory[key]=n
		}
		var gold []GoldImage
		if err:=a.db.Find(&gold).Error;err!=nil{return nil,err}
		ready,missing:=0,0
		for _,i:=range gold {
			if contentFileState(i.ImagePath)!="stored" {missing++;continue}
			if validateQueueImage(a.cfg.ContentRoot,i)==nil {ready++}
		}
		inventory["images_ready"]=ready
		inventory["images_missing"]=missing
		return inventory,nil
	})
	if err!=nil{writeJSON(w,503,map[string]string{"detail":"dashboard inventory unavailable"});return}
	for _,status:=range []string{"queued","running","waiting","completed","succeeded","failed","canceled"}{
		var n int64
		if err:=a.db.Model(&DeploymentJob{}).Where("status = ?",status).Count(&n).Error;err!=nil{writeJSON(w,503,map[string]string{"detail":"deployment queue unavailable"});return}
		result[status+"_deployments"]=n
	}
	writeJSON(w,200,result)
}

func (a *App) listImages(w http.ResponseWriter, r *http.Request) {
	var rows []GoldImage
	if err:=a.db.Order("created_at desc").Find(&rows).Error;err!=nil{writeJSON(w,503,map[string]string{"detail":"catalog unavailable"});return}
	for i:=range rows { rows[i].FileStatus=contentFileState(rows[i].ImagePath) }
	writeJSON(w, 200, rows)
}

func (a *App) saveImage(w http.ResponseWriter, r *http.Request) {
	var row GoldImage
	if json.NewDecoder(r.Body).Decode(&row) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid image"})
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		row.ID = uuid.NewString()
		row.CreatedAt = time.Now().UTC()
		if row.Architecture == "" {
			row.Architecture = "x86_64"
		}
		if row.ImageVersion == "" {
			row.ImageVersion = "1.0"
		}
		if a.db.Create(&row).Error != nil {
			writeJSON(w, 409, map[string]string{"detail": "image could not be created"})
			return
		}
	} else {
		row.ID = id
		// A metadata edit (including Sysprep attestation) is valid only for
		// the exact file reference shown to the operator. File changes must
		// use a replacement upload rather than silently restoring old bytes.
		result:=a.updateGoldMetadata(row)
		if result.Error!=nil{
			writeJSON(w,400,map[string]string{"detail":"image could not be saved"});return
		}
		var current GoldImage
		if a.db.First(&current,"id = ?",id).Error!=nil{
			writeJSON(w,404,map[string]string{"detail":"image no longer exists; reload the catalog"});return
		}
		// Some database engines report zero affected rows for a no-op.
		// Only acknowledge a zero-row update if every requested field and
		// the exact original reference still match the current record.
		if current.ImagePath!=row.ImagePath||current.Checksum!=row.Checksum||
			(result.RowsAffected!=1&&!sameGoldMetadata(current,row)){
			writeJSON(w,409,map[string]string{"detail":"image file or metadata changed; reload the catalog before saving"});return
		}
		row=current
	}
	a.audit(r, "save", "image", row.ID, true, "")
	writeJSON(w, 200, row)
}

func (a *App) deleteImage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := a.db.Delete(&GoldImage{}, "id = ?", id).Error
	a.audit(r, "delete", "image", id, err == nil, "")
	if err != nil {
		writeJSON(w, 400, map[string]string{"detail": "delete failed"})
		return
	}
	w.WriteHeader(204)
}

func departmentFromDTO(d DepartmentDTO) Department {
	return Department{
		ID: d.ID, Name: d.Name, Code: d.Code, ImageID: d.ImageID,
		ComputerNamePattern: d.ComputerNamePattern, ADOU: d.ADOU,
		RequiredSoftware: list(d.RequiredSoftwareIDs), OptionalSoftware: list(d.OptionalSoftwareIDs),
		Printers: list(d.Printers), PostInstallScripts: list(d.PostInstallScripts),
	}
}

func departmentDTO(d Department) DepartmentDTO {
	return DepartmentDTO{
		ID: d.ID, Name: d.Name, Code: d.Code, ImageID: d.ImageID,
		ComputerNamePattern: d.ComputerNamePattern, ADOU: d.ADOU,
		RequiredSoftwareIDs: d.RequiredSoftware.Values(), OptionalSoftwareIDs: d.OptionalSoftware.Values(),
		Printers: d.Printers.Values(), PostInstallScripts: d.PostInstallScripts.Values(),
		Config: map[string]any{},
	}
}

func (a *App) listDepartments(w http.ResponseWriter, r *http.Request) {
	var rows []Department
	a.db.Order("name").Find(&rows)
	out := make([]DepartmentDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, departmentDTO(row))
	}
	writeJSON(w, 200, out)
}

func (a *App) saveDepartment(w http.ResponseWriter, r *http.Request) {
	var input DepartmentDTO
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid department"})
		return
	}
	if id := chi.URLParam(r, "id"); id != "" {
		input.ID = id
	} else {
		input.ID = uuid.NewString()
	}
	row := departmentFromDTO(input)
	if a.db.Save(&row).Error != nil {
		writeJSON(w, 409, map[string]string{"detail": "department could not be saved"})
		return
	}
	a.audit(r, "save", "department", row.ID, true, "")
	writeJSON(w, 200, departmentDTO(row))
}

func (a *App) deleteDepartment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := a.db.Delete(&Department{}, "id = ?", id).Error
	a.audit(r, "delete", "department", id, err == nil, "")
	if err != nil {
		writeJSON(w, 400, map[string]string{"detail": "delete failed"})
		return
	}
	w.WriteHeader(204)
}

func (a *App) listSoftware(w http.ResponseWriter, r *http.Request) {
	var rows []SoftwarePackage
	if err:=a.db.Order("install_order,name").Find(&rows).Error;err!=nil{writeJSON(w,503,map[string]string{"detail":"catalog unavailable"});return}
	for i:=range rows { rows[i].FileStatus=contentFileState(rows[i].InstallerPath) }
	writeJSON(w, 200, rows)
}

func (a *App) saveSoftware(w http.ResponseWriter, r *http.Request) {
	var row SoftwarePackage
	if json.NewDecoder(r.Body).Decode(&row) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid package"})
		return
	}
	if id := chi.URLParam(r, "id"); id != "" {
		row.ID = id
		current,err:=a.saveSoftwareMetadata(row)
		if err!=nil{writeJSON(w,409,map[string]string{"detail":"software file or catalog record changed; reload before saving"});return}
		row=current
	} else {
		row.ID = uuid.NewString()
		if a.db.Create(&row).Error!=nil{writeJSON(w,409,map[string]string{"detail":"package could not be created"});return}
	}
	a.audit(r, "save", "software", row.ID, true, "")
	writeJSON(w, 200, row)
}

func (a *App) deleteSoftware(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := a.db.Delete(&SoftwarePackage{}, "id = ?", id).Error
	a.audit(r, "delete", "software", id, err == nil, "")
	if err != nil {
		writeJSON(w, 400, map[string]string{"detail": "delete failed"})
		return
	}
	w.WriteHeader(204)
}

func (a *App) bootstrapSoftware(w http.ResponseWriter, r *http.Request) {
	starter := []struct {
		Name  string
		Cmd   string
		Order int
	}{
		{"Adobe Acrobat Reader", "AcroRdrDCx64.exe /sAll /rs /rps", 40},
		{"Google Chrome", "msiexec /i googlechromestandaloneenterprise64.msi /qn /norestart", 30},
		{"Microsoft 365 Apps", "setup.exe /configure configuration.xml", 20},
		{"Microsoft Teams", "teamsbootstrapper.exe -p", 35},
		{"7-Zip", "7z-x64.exe /S", 60},
		{"Power BI Desktop", "PBIDesktopSetup_x64.exe -quiet -norestart", 70},
		{"GlobalProtect", "msiexec /i GlobalProtect64.msi /qn /norestart", 80},
		{"NinjaOne Agent", "msiexec /i NinjaOneAgent.msi /qn /norestart", 90},
	}
	created := 0
	for _, item := range starter {
		var count int64
		a.db.Model(&SoftwarePackage{}).Where("name = ?", item.Name).Count(&count)
		if count == 0 {
			a.db.Create(&SoftwarePackage{ID: uuid.NewString(), Name: item.Name, SilentInstall: item.Cmd, InstallOrder: item.Order})
			created++
		}
	}
	writeJSON(w, 200, map[string]any{"created": created})
}

func normalizeMAC(value string) (string, error) {
	raw := strings.NewReplacer(":", "", "-", "", " ", "", ".", "").Replace(strings.ToLower(value))
	if len(raw) != 12 {
		return "", errors.New("invalid MAC address")
	}
	parts := make([]string, 6)
	for i := 0; i < 6; i++ {
		parts[i] = raw[i*2 : i*2+2]
	}
	return strings.Join(parts, ":"), nil
}

func (a *App) listHosts(w http.ResponseWriter, r *http.Request) {
	var rows []Host
	a.db.Order("hostname").Find(&rows)
	writeJSON(w, 200, rows)
}

func (a *App) saveHost(w http.ResponseWriter, r *http.Request) {
	var row Host
	if json.NewDecoder(r.Body).Decode(&row) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid host"})
		return
	}
	if strings.TrimSpace(row.Hostname) == "" {
		writeJSON(w, 400, map[string]string{"detail": "hostname is required"})
		return
	}
	if row.MACAddress != nil && strings.TrimSpace(*row.MACAddress) != "" {
		mac, err := normalizeMAC(*row.MACAddress)
		if err != nil {
			writeJSON(w, 400, map[string]string{"detail": err.Error()})
			return
		}
		row.MACAddress = &mac
	} else {
		row.MACAddress = nil
	}
	if row.HardwareUUID != nil && strings.TrimSpace(*row.HardwareUUID) == "" { row.HardwareUUID = nil }
	if id := chi.URLParam(r, "id"); id != "" {
		row.ID = id
	} else {
		row.ID = uuid.NewString()
	}
	if a.db.Save(&row).Error != nil {
		writeJSON(w, 409, map[string]string{"detail": "host could not be saved"})
		return
	}
	a.audit(r, "save", "host", row.ID, true, "")
	writeJSON(w, 200, row)
}

func (a *App) deleteHost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := a.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("host_id = ?",id).Delete(&EndpointEnrollment{}).Error; err != nil { return err }
		if err := tx.Where("host_id = ?",id).Delete(&EndpointAgent{}).Error; err != nil { return err }
		return tx.Delete(&Host{}, "id = ?", id).Error
	})
	a.audit(r, "delete", "host", id, err == nil, "")
	if err != nil {
		writeJSON(w, 400, map[string]string{"detail": "delete failed"})
		return
	}
	w.WriteHeader(204)
}

func (a *App) registerHost(w http.ResponseWriter, r *http.Request) {
	var input struct {
		MACAddress   string `json:"mac_address"`
		HardwareUUID string `json:"hardware_uuid"`
		SerialNumber string `json:"serial_number"`
		Manufacturer string `json:"manufacturer"`
		Model        string `json:"model"`
		Hostname     string `json:"hostname"`
	}
	if !allowUnauth(w, r, registerIPLimiter, "too many registration attempts; retry later") {
		return
	}
	// Bound unauthenticated registration payloads like the other
	// unauthenticated endpoints; imaging/register-host.sh sends a few
	// short fields.
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid request"})
		return
	}
	var macPtr *string
	if strings.TrimSpace(input.MACAddress) != "" {
		mac, err := normalizeMAC(input.MACAddress)
		if err != nil {
			writeJSON(w, 400, map[string]string{"detail": err.Error()})
			return
		}
		macPtr = &mac
	}
	var uuidPtr *string
	if strings.TrimSpace(input.HardwareUUID) != "" {
		v := strings.TrimSpace(input.HardwareUUID)
		uuidPtr = &v
	}
	if macPtr == nil && uuidPtr == nil && strings.TrimSpace(input.SerialNumber) == "" && strings.TrimSpace(input.Hostname) == "" {
		writeJSON(w, 400, map[string]string{"detail": "provide hostname, serial number, hardware UUID, or MAC address"})
		return
	}
	var host Host
	now := time.Now().UTC()
	found := false
	if macPtr != nil && a.db.First(&host, "mac_address = ?", *macPtr).Error == nil { found = true }
	if !found && uuidPtr != nil && a.db.First(&host, "hardware_uuid = ?", *uuidPtr).Error == nil { found = true }
	if !found && strings.TrimSpace(input.SerialNumber) != "" && a.db.First(&host, "serial_number = ?", strings.TrimSpace(input.SerialNumber)).Error == nil { found = true }
	if !found {
		host = Host{
			ID: uuid.NewString(), MACAddress: macPtr, HardwareUUID: uuidPtr, Hostname: strings.TrimSpace(input.Hostname),
			SerialNumber: strings.TrimSpace(input.SerialNumber), Manufacturer: input.Manufacturer,
			Model: input.Model, LastSeen: &now,
		}
		if host.Hostname == "" {
			suffix := strings.TrimSpace(input.SerialNumber)
			if suffix == "" && macPtr != nil { suffix = strings.ToUpper(strings.ReplaceAll(*macPtr, ":", "")[6:]) }
			if suffix == "" { suffix = strings.ToUpper(uuid.NewString()[:8]) }
			host.Hostname = "NEW-" + suffix
		}
		a.db.Create(&host)
	} else {
		host.LastSeen = &now
		if macPtr != nil { host.MACAddress = macPtr }
		if uuidPtr != nil { host.HardwareUUID = uuidPtr }
		if input.Hostname != "" { host.Hostname = input.Hostname }
		if input.SerialNumber != "" { host.SerialNumber = input.SerialNumber }
		if input.Manufacturer != "" { host.Manufacturer = input.Manufacturer }
		if input.Model != "" { host.Model = input.Model }
		a.db.Save(&host)
	}
	writeJSON(w, 200, host)
}

func (a *App) getDirectory(w http.ResponseWriter, r *http.Request) {
	var row DirectoryConfig
	if a.db.First(&row, "id = ?", "default").Error != nil {
		row = DirectoryConfig{ID: "default", Protocol: "ldaps", Port: 636}
		a.db.Create(&row)
	}
	writeJSON(w, 200, row)
}

func (a *App) saveDirectory(w http.ResponseWriter, r *http.Request) {
	var row DirectoryConfig
	if json.NewDecoder(r.Body).Decode(&row) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid directory config"})
		return
	}
	row.ID = "default"
	if a.db.Save(&row).Error != nil {
		writeJSON(w, 400, map[string]string{"detail": "save failed"})
		return
	}
	a.audit(r, "save", "directory", "default", true, "")
	writeJSON(w, 200, row)
}

func (a *App) testDirectory(w http.ResponseWriter, r *http.Request) {
	var input DirectoryTestRequest
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid directory request"})
		return
	}
	if input.DomainController == "" || input.ServiceAccount == "" || input.Password == "" {
		writeJSON(w, 400, map[string]string{"detail": "domain controller, service account, and password are required"})
		return
	}
	host := input.DomainController
	port := input.Port
	if port == 0 {
		if input.Protocol == "ldaps" { port = 636 } else { port = 389 }
	}
	address := host + ":" + strconv.Itoa(port)
	var conn *ldap.Conn
	var err error
	switch strings.ToLower(input.Protocol) {
	case "ldaps":
		conn, err = ldap.DialURL("ldaps://"+address, ldap.DialWithTLSConfig(&tls.Config{
			MinVersion: tls.VersionTLS12, ServerName: host,
		}))
	case "starttls":
		conn, err = ldap.DialURL("ldap://"+address)
		if err == nil {
			err = conn.StartTLS(&tls.Config{MinVersion: tls.VersionTLS12, ServerName: host})
		}
	case "ldap":
		if !a.cfg.AllowInsecureLDAP {
			writeJSON(w, 400, map[string]string{"detail": "plaintext LDAP is disabled; use LDAPS or StartTLS"})
			return
		}
		conn, err = ldap.DialURL("ldap://"+address)
	default:
		writeJSON(w, 400, map[string]string{"detail": "protocol must be ldaps, starttls, or ldap"})
		return
	}
	if err != nil {
		a.audit(r, "test", "directory", "default", false, "connection failed")
		writeJSON(w, 400, map[string]string{"detail": "directory connection failed: " + err.Error()})
		return
	}
	defer conn.Close()
	if err = conn.Bind(input.ServiceAccount, input.Password); err != nil {
		a.audit(r, "test", "directory", "default", false, "bind failed")
		writeJSON(w, 400, map[string]string{"detail": "directory bind failed: " + err.Error()})
		return
	}
	a.audit(r, "test", "directory", "default", true, "")
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Directory bind succeeded", "server": host, "protocol": input.Protocol})
}

func deploymentDTO(row DeploymentJob) DeploymentDTO {
	return DeploymentDTO{
		ID: row.ID, HostID: row.HostID, ImageID: row.ImageID,
		DepartmentID: row.DepartmentID, OptionalSoftware: row.OptionalSoftware.Values(),
		Status: row.Status, Progress: row.Progress, CurrentStep: row.CurrentStep, CreatedAt: row.CreatedAt,
	}
}

func (a *App) listDeployments(w http.ResponseWriter, r *http.Request) {
	var rows []DeploymentJob
	a.db.Order("created_at desc").Find(&rows)
	out := make([]DeploymentDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploymentDTO(row))
	}
	writeJSON(w, 200, out)
}

// Match the batch endpoint's request size and identifier limits before
// looking up a host or image; a trailing JSON value is not a valid request.
func decodeSingleDeployment(w http.ResponseWriter,r *http.Request)(DeploymentDTO,bool){
 var input DeploymentDTO
 decoder:=json.NewDecoder(http.MaxBytesReader(w,r.Body,65536))
 if decoder.Decode(&input)!=nil||decoder.Decode(new(any))!=io.EOF||
  validateBatchHosts([]string{input.HostID})!=nil||
  strings.TrimSpace(input.ImageID)==""||len(input.ImageID)>80||input.ImageID!=strings.TrimSpace(input.ImageID){
  writeJSON(w,400,map[string]string{"detail":"invalid deployment request; host and image IDs are required"})
  return input,false
 }
 return input,true
}

func (a *App) createDeployment(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w, r, "deployments.create") { return }
	input,ok:=decodeSingleDeployment(w,r)
	if !ok{return}
	var host Host
	var image GoldImage
	if a.db.First(&host, "id = ?", input.HostID).Error != nil || a.db.First(&image, "id = ?", input.ImageID).Error != nil {
		writeJSON(w, 404, map[string]string{"detail": "host or image not found"})
		return
	}
	if err := validateQueueImage(a.cfg.ContentRoot, image); err != nil {
		writeJSON(w, 422, map[string]string{"detail": err.Error()})
		return
	}
	if _, _, err := a.resolveJobProfile(input.DepartmentID, input.OptionalSoftware); err != nil {
		writeJSON(w, 422, map[string]string{"detail": err.Error()})
		return
	}
	row := DeploymentJob{
		ID: uuid.NewString(), HostID: input.HostID, ImageID: input.ImageID, ImageApproval: imageApproval(image),
		DepartmentID: input.DepartmentID, OptionalSoftware: list(input.OptionalSoftware),
		Status: "queued", Progress: 0, CurrentStep: "Queued", CreatedAt: time.Now().UTC(),
	}
	if err:=a.queueDeploymentJobs(r.Context(),[]DeploymentJob{row});err!=nil{
		writeDeploymentQueueError(w,err);return
	}
	a.audit(r, "create", "deployment", row.ID, true, "")
	writeJSON(w, 200, deploymentDTO(row))
}

func (a *App) deploymentAction(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w, r, "deployments.control") { return }
	id := chi.URLParam(r, "id")
	action := chi.URLParam(r, "action")
	var row DeploymentJob
	if a.db.First(&row, "id = ?", id).Error != nil {
		writeJSON(w, 404, map[string]string{"detail": "deployment not found"})
		return
	}
	status, step, progress, ok := deploymentActionState(row.Status, row.Progress, action)
	if !ok {
		writeJSON(w, 409, map[string]string{"detail": "deployment action is not allowed in its current state"})
		return
	}
	if action == "retry" {
		var image GoldImage
		if a.db.First(&image, "id = ?", row.ImageID).Error != nil {
			writeJSON(w, 409, map[string]string{"detail":"approved image no longer exists; queue a new deployment"})
			return
		}
		if err := validateJobImageApproval(row, image); err != nil {
			writeJSON(w, 409, map[string]string{"detail":err.Error()})
			return
		}
		if err := validateQueueImage(a.cfg.ContentRoot, image); err != nil {
			writeJSON(w, 409, map[string]string{"detail":err.Error()})
			return
		}
	}
	if action=="retry"{
		if err:=a.retryQueuedDeployment(r.Context(),row,status,step,progress);err!=nil{
			writeDeploymentQueueError(w,err);return
		}
	}else{
		result := a.db.Model(&DeploymentJob{}).Where("id = ? AND status = ?", id, row.Status).
			Updates(map[string]any{"status": status, "progress": progress, "current_step": step, "remote_image_hash": "", "remote_image_expires": nil})
		if result.Error != nil {
			writeJSON(w, 503, map[string]string{"detail": "deployment update failed"});return
		}
		if result.RowsAffected != 1 {
			writeJSON(w, 409, map[string]string{"detail": "deployment state changed; reload and retry"});return
		}
	}
	row.Status, row.CurrentStep, row.Progress = status, step, progress
	a.audit(r, action, "deployment", id, true, "")
	writeJSON(w, 200, deploymentDTO(row))
}

func (a *App) deploymentPlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var job DeploymentJob
	if a.db.First(&job, "id = ?", id).Error != nil {
		writeJSON(w, 404, map[string]string{"detail": "deployment not found"})
		return
	}
	var host Host
	var image GoldImage
	if a.db.First(&host, "id = ?", job.HostID).Error != nil || a.db.First(&image, "id = ?", job.ImageID).Error != nil {
		writeJSON(w, 409, map[string]string{"detail": "deployment host or image is no longer available"})
		return
	}
	if err := validateJobImageApproval(job, image); err != nil {
		writeJSON(w, 409, map[string]string{"detail": err.Error()})
		return
	}
	dep, packages, err := a.resolveJobProfile(job.DepartmentID, job.OptionalSoftware.Values())
	if err != nil {
		writeJSON(w, 409, map[string]string{"detail": err.Error()})
		return
	}
	response := map[string]any{
		"job_id": job.ID, "host": host, "image": image, "software": packages,
		"steps": []string{
			"Validate host", "Boot imaging environment", "Partition disk", "Restore gold image",
			"Apply drivers", "Boot operating system", "Rename computer", "Install required software",
			"Install optional software", "Join directory", "Move to department OU",
			"Install printers", "Run post-install scripts", "Run updates", "Validate deployment",
		},
	}
	if dep != nil {
		response["department"] = departmentDTO(*dep)
	}
	writeJSON(w, 200, response)
}

func (a *App) workerUpdate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var input struct {
		Status      *string `json:"status"`
		Progress    *int    `json:"progress"`
		CurrentStep *string `json:"current_step"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, map[string]string{"detail": "invalid update"})
		return
	}
	// The orchestration worker cannot certify physical imaging completion.
	if !validWorkerHandoff(input.Status, input.Progress, input.CurrentStep) {
		writeJSON(w, 422, map[string]string{"detail": "worker may only hand off queued jobs to an imaging node"})
		return
	}
	result := a.db.Model(&DeploymentJob{}).Where("id = ? AND status = ?", id, "queued").
		Updates(map[string]any{"status": "waiting", "progress": 0, "current_step": *input.CurrentStep})
	if result.Error != nil {
		writeJSON(w, 503, map[string]string{"detail": "worker update failed"})
		return
	}
	if result.RowsAffected != 1 {
		writeJSON(w, 409, map[string]string{"detail": "deployment is no longer queued"})
		return
	}
	var row DeploymentJob
	if err := a.db.First(&row, "id = ?", id).Error; err != nil {
		writeJSON(w, 503, map[string]string{"detail": "deployment could not be read"})
		return
	}
	writeJSON(w, 200, deploymentDTO(row))
}

func (a *App) getPXE(w http.ResponseWriter, r *http.Request) {
	var row PXEConfig
	if a.db.First(&row, "id = ?", "default").Error != nil {
		row = PXEConfig{
			ID: "default", Enabled: true, ServerURL: a.cfg.AllowedOrigin,
			BIOSBootFile: "undionly.kpxe", UEFIBootFile: "ipxe.efi",
			DHCPMode: "existing", BootMenuTimeout: 5,
			MenuTitle: "ReForge Deployment", DefaultItem: "deploy",
			ShowDeploy: true, ShowRegister: true, ShowDiagnostics: true, ShowLocalBoot: true,
			BrandName: "ReForge", MenuSubtitle: "Secure endpoint deployment",
			SupportText: "Contact IT support for assistance", AccentColor: "#1473e6",
			ShowLogo: true, ShowBackground: true, RequireLogin: true,
			InstallTitle: "Install operating system", InstallSubtitle: "Choose ISO, Gold Image, or Clone Image",
			CaptureTitle: "Capture image", CaptureSubtitle: "Create a reusable Gold or Clone image",
			LoadingTitle: "ReForge is preparing this device", LoadingMessage: "Please wait while the deployment environment is loaded.",
			TextColor: "#ffffff", PanelColor: "#09121d", OverlayOpacity: 42,
		}
		a.db.Create(&row)
	} else {
		changed := false
		if strings.TrimSpace(row.MenuTitle) == "" {
			row.MenuTitle = "ReForge Deployment"
			row.DefaultItem = "deploy"
			row.ShowDeploy = true
			row.ShowRegister = true
			row.ShowDiagnostics = true
			row.ShowLocalBoot = true
			changed = true
		}
		if strings.TrimSpace(row.BrandName) == "" {
			row.BrandName = "ReForge"
			row.MenuSubtitle = "Secure endpoint deployment"
			row.SupportText = "Contact IT support for assistance"
			row.AccentColor = "#1473e6"
			row.ShowLogo = true
			row.ShowBackground = true
			row.RequireLogin = true
			row.InstallTitle = "Install operating system"
			row.InstallSubtitle = "Choose ISO, Gold Image, or Clone Image"
			row.CaptureTitle = "Capture image"
			row.CaptureSubtitle = "Create a reusable Gold or Clone image"
			row.LoadingTitle = "ReForge is preparing this device"
			row.LoadingMessage = "Please wait while the deployment environment is loaded."
			row.TextColor = "#ffffff"
			row.PanelColor = "#09121d"
			row.OverlayOpacity = 42
			changed = true
		}
		if changed { a.db.Save(&row) }
	}
	writeJSON(w, 200, row)
}

func (a *App) savePXE(w http.ResponseWriter, r *http.Request) {
	var row PXEConfig
	if json.NewDecoder(r.Body).Decode(&row) != nil {
		writeJSON(w, 400, map[string]string{"detail": "invalid PXE config"})
		return
	}
	row.ID = "default"
	row.RequireLogin = true
	if row.BootMenuTimeout < 1 { row.BootMenuTimeout = 5 }
	if strings.TrimSpace(row.MenuTitle) == "" { row.MenuTitle = "ReForge Deployment" }
	if strings.TrimSpace(row.BrandName) == "" { row.BrandName = "ReForge" }
	if strings.TrimSpace(row.AccentColor) == "" { row.AccentColor = "#1473e6" }
	if strings.TrimSpace(row.InstallTitle) == "" { row.InstallTitle = "Install operating system" }
	if strings.TrimSpace(row.CaptureTitle) == "" { row.CaptureTitle = "Capture image" }
	if strings.TrimSpace(row.LoadingTitle) == "" { row.LoadingTitle = "ReForge is preparing this device" }
	if strings.TrimSpace(row.TextColor) == "" { row.TextColor = "#ffffff" }
	if strings.TrimSpace(row.PanelColor) == "" { row.PanelColor = "#09121d" }
	if row.OverlayOpacity < 0 { row.OverlayOpacity = 0 }
	if row.OverlayOpacity > 90 { row.OverlayOpacity = 90 }
	switch row.DefaultItem {
	case "deploy", "register", "diagnostics", "local":
	default:
		row.DefaultItem = "deploy"
	}
	if !row.ShowDeploy && !row.ShowRegister && !row.ShowDiagnostics && !row.ShowLocalBoot {
		row.ShowLocalBoot = true
		row.DefaultItem = "local"
	}
	if row.DefaultItem == "deploy" && !row.ShowDeploy { row.DefaultItem = firstPXEMenuItem(row) }
	if row.DefaultItem == "register" && !row.ShowRegister { row.DefaultItem = firstPXEMenuItem(row) }
	if row.DefaultItem == "diagnostics" && !row.ShowDiagnostics { row.DefaultItem = firstPXEMenuItem(row) }
	if row.DefaultItem == "local" && !row.ShowLocalBoot { row.DefaultItem = firstPXEMenuItem(row) }
	if a.db.Save(&row).Error != nil {
		writeJSON(w, 400, map[string]string{"detail": "save failed"})
		return
	}
	a.audit(r, "save", "pxe", "default", true, "")
	writeJSON(w, 200, row)
}

func firstPXEMenuItem(p PXEConfig) string {
	if p.ShowDeploy { return "deploy" }
	if p.ShowRegister { return "register" }
	if p.ShowDiagnostics { return "diagnostics" }
	if p.ShowLocalBoot { return "local" }
	return "local"
}

func pxeAuthCatalogURL(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasPrefix(base, "https://") {
		return "https://${username:uristring}:${password:uristring}@" + strings.TrimPrefix(base, "https://") + "/boot/catalog.ipxe"
	}
	if strings.HasPrefix(base, "http://") {
		return "http://${username:uristring}:${password:uristring}@" + strings.TrimPrefix(base, "http://") + "/boot/catalog.ipxe"
	}
	return "http://${username:uristring}:${password:uristring}@" + base + "/boot/catalog.ipxe"
}

func (a *App) ipxe(w http.ResponseWriter, r *http.Request) {
	var p PXEConfig
	if a.db.First(&p, "id = ?", "default").Error != nil || !p.Enabled {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, "#!ipxe")
		fmt.Fprintln(w, "echo ReForge PXE is disabled")
		fmt.Fprintln(w, "exit")
		return
	}
	if strings.TrimSpace(p.MenuTitle) == "" { p.MenuTitle = "ReForge Deployment" }
	if strings.TrimSpace(p.BrandName) == "" { p.BrandName = "ReForge" }
	if p.DefaultItem == "" { p.DefaultItem = firstPXEMenuItem(p) }
	timeout := p.BootMenuTimeout * 1000
	apiVar := "$" + "{reforge-api}"
	macVar := "$" + "{net0/mac}"
	targetVar := "$" + "{target}"
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintln(w, "#!ipxe")
	fmt.Fprintln(w, "set reforge-api "+p.ServerURL)
	if p.ShowBackground {
		fmt.Fprintln(w, "console --picture "+p.ServerURL+"/boot/assets/background ||")
	}
	fmt.Fprintln(w, "menu "+pxeMenuText(p.BrandName)+" | "+pxeMenuText(p.MenuTitle))
	fmt.Fprintln(w, "item --gap -- ==================================================")
	if strings.TrimSpace(p.MenuSubtitle)!="" { fmt.Fprintln(w, "item --gap -- "+pxeMenuText(p.MenuSubtitle)) }
	fmt.Fprintln(w, "item --gap -- DEPLOYMENT AND DEVICE MANAGEMENT")
	if p.ShowDeploy {
		if p.RequireLogin { fmt.Fprintln(w, "item deploy Install / Capture (Sign in)") } else { fmt.Fprintln(w, "item deploy Deployment portal") }
	}
	if p.ShowRegister { fmt.Fprintln(w, "item register Register this device") }
	if p.ShowDiagnostics { fmt.Fprintln(w, "item diagnostics Diagnostics and inventory") }
	fmt.Fprintln(w, "item --gap -- SYSTEM")
	if p.ShowLocalBoot { fmt.Fprintln(w, "item local Boot installed operating system") }
	fmt.Fprintln(w, "item --gap -- Arrow keys: navigate | Enter: select | Esc: exit")
	fmt.Fprintf(w, "choose --default %s --timeout %d target && goto %s || goto local\n", p.DefaultItem, timeout, targetVar)
	if p.ShowDeploy {
		fmt.Fprintln(w, ":deploy")
		if p.RequireLogin {
			fmt.Fprintln(w, "login")
			fmt.Fprintln(w, "chain "+pxeAuthCatalogURL(p.ServerURL)+"?mac="+macVar+"&uuid=${uuid} || goto failedlogin")
			fmt.Fprintln(w, ":failedlogin")
			fmt.Fprintln(w, "echo Authentication failed or access denied")
			fmt.Fprintln(w, "sleep 2")
			fmt.Fprintln(w, "goto local")
		} else {
			fmt.Fprintln(w, "chain "+apiVar+"/boot/catalog.ipxe?mac="+macVar+"&uuid=${uuid} || goto local")
		}
	}
	if p.ShowRegister {
		fmt.Fprintln(w, ":register")
		fmt.Fprintln(w, "chain "+apiVar+"/boot/register.ipxe?mac="+macVar+" || goto local")
	}
	if p.ShowDiagnostics {
		fmt.Fprintln(w, ":diagnostics")
		fmt.Fprintln(w, "echo ReForge diagnostics")
		fmt.Fprintln(w, "echo Hardware inventory and imaging diagnostics")
		fmt.Fprintln(w, "sleep 2")
		fmt.Fprintln(w, "goto local")
	}
	fmt.Fprintln(w, ":local")
	if strings.TrimSpace(p.SupportText)!="" { fmt.Fprintln(w, "echo "+pxeMenuText(p.SupportText)) }
	fmt.Fprintln(w, "exit")
}

func (a *App) deployIPXE(w http.ResponseWriter, r *http.Request) {
	mac, err := normalizeMAC(r.URL.Query().Get("mac"))
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintln(w, "#!ipxe")
	if err != nil {
		fmt.Fprintln(w, "echo Invalid MAC")
		fmt.Fprintln(w, "exit")
		return
	}
	var host Host
	if a.db.First(&host, "mac_address = ?", mac).Error != nil {
		fmt.Fprintln(w, "echo Device is not registered in ReForge")
		fmt.Fprintln(w, "sleep 3")
		fmt.Fprintln(w, "exit")
		return
	}
	var job DeploymentJob
	if a.db.Where("host_id = ? AND status IN ?", host.ID, []string{"queued", "waiting"}).Order("created_at").First(&job).Error != nil {
		fmt.Fprintln(w, "echo No deployment assigned")
		fmt.Fprintln(w, "sleep 3")
		fmt.Fprintln(w, "exit")
		return
	}
	fmt.Fprintln(w, "echo ReForge deployment assigned")
	fmt.Fprintln(w, "echo Host: "+host.Hostname)
	fmt.Fprintln(w, "echo Job: "+job.ID)
	fmt.Fprintln(w, "echo Imaging-node handoff is required")
	fmt.Fprintln(w, "sleep 2")
	fmt.Fprintln(w, "exit")
}

func (a *App) registerIPXE(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintln(w, "#!ipxe")
	fmt.Fprintln(w, "echo ReForge inventory boot")
	fmt.Fprintln(w, "echo Start the ReForge inventory environment to collect hardware details")
	fmt.Fprintln(w, "sleep 2")
	fmt.Fprintln(w, "exit")
}

func (a *App) listAudit(w http.ResponseWriter, r *http.Request) {
	var rows []AuditEvent
	a.db.Order("at desc").Limit(500).Find(&rows)
	writeJSON(w, 200, rows)
}


func (a *App) workerNextJob(w http.ResponseWriter, r *http.Request) {
	var row DeploymentJob
	err := a.db.Where("status = ?", "queued").Order("created_at asc, id asc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeJSON(w, 503, map[string]string{"detail": "deployment queue unavailable"})
		return
	}
	writeJSON(w, 200, deploymentDTO(row))
}


func (a *App) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	decoder:=json.NewDecoder(http.MaxBytesReader(w,r.Body,8192))
	if decoder.Decode(&input)!=nil || decoder.Decode(new(any))!=io.EOF || len(input.NewPassword)>1024 {
		writeJSON(w,400,map[string]string{"detail":"invalid password request"});return
	}
	if len(input.NewPassword) < 12 {
		writeJSON(w, 400, map[string]string{"detail": "new password must be at least 12 characters"})
		return
	}
	u := a.currentUser(r)
	if u == nil || !verifyPassword(u.PasswordHash, input.CurrentPassword) {
		a.audit(r, "password-change", "user", "", false, "current password rejected")
		writeJSON(w, 401, map[string]string{"detail": "current password is incorrect"})
		return
	}
	if a.db.Model(&User{}).Where("id = ?",u.ID).Update("password_hash",hashPassword(input.NewPassword)).Error != nil {
		writeJSON(w, 500, map[string]string{"detail": "password could not be changed"})
		return
	}
	a.audit(r, "password-change", "user", u.ID, true, "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}
