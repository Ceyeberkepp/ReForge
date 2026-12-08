package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPermissionExpansion(t *testing.T) {
	p:=expandPermissions(map[string]bool{"pxe.install":true})
	if !p["deployments.create"] || !p["deployments.control"] || p["images.write"] || p["admin.users"] { t.Fatal(p) }
	p=expandPermissions(map[string]bool{"images.read":true})
	if p["images.write"] || p["images.delete"] || p["deployments.create"] { t.Fatal(p) }
	p=expandPermissions(map[string]bool{"admin.pxe":true})
	if !p["isos.write"] || !p["software.write"] || p["images.delete"] || p["compliance.review"] { t.Fatal(p) }
}
func TestPermissionGuard(t *testing.T) {
	a:=&App{}
	next:=a.withPermission("images.write",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
	for _, tc:=range []struct{role string;want int}{{"user",403},{"admin",204}} {
		r:=httptest.NewRequest("POST","/api/images",nil)
		r=r.WithContext(context.WithValue(r.Context(),userKey,&User{Role:tc.role}))
		w:=httptest.NewRecorder()
		next(w,r)
		if w.Code!=tc.want { t.Fatalf("%s: %d",tc.role,w.Code) }
	}
}
