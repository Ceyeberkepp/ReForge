package main

import (
	"net/http"
	"strings"
)

// Preserve explicit legacy grants without giving ordinary PXE users access to
// unrelated administrative resources. New read/write/delete grants are independent.
func expandPermissions(p map[string]bool) map[string]bool {
	if p["admin.pxe"] {
		for _, resource := range []string{"images","isos","clones","drivers","software"} {
			for _, action := range []string{"read","write","delete"} {
				// The legacy upload permission covered images/software uploads,
				// but not their independent catalog delete operations.
				if action=="delete" && (resource=="images" || resource=="software") { continue }
				p[resource+"."+action]=true
			}
		}
		p["pxe.settings.read"]=true
		p["pxe.settings.write"]=true
	}
	if p["pxe.install"] {
		p["deployments.read"]=true
		p["deployments.create"]=true
		p["deployments.control"]=true
	}
	if p["admin.users"] { p["installation.manage"]=true }
	return p
}

func (a *App) withPermission(permission string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter,r *http.Request) {
		if !a.requireAdminPermission(w,r,permission) { return }
		next(w,r)
	}
}

func (a *App) requireFullAdmin(w http.ResponseWriter,r *http.Request) bool {
	u:=a.currentUser(r)
	if u==nil || !strings.EqualFold(u.Role,"admin") {
		writeJSON(w,http.StatusForbidden,map[string]string{"detail":"full administrator required for identity and role changes"})
		return false
	}
	return true
}

func uploadPermission(kind string) string {
	switch kind {
	case "gold": return "images.write"
	case "iso": return "isos.write"
	case "driver": return "drivers.write"
	case "software": return "software.write"
	default: return ""
	}
}
