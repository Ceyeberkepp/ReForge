package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallationIdentityPersistence(t *testing.T) {
	root := t.TempDir()
	id, err := installationIdentity(root)
	if err != nil || len(id)!=64 { t.Fatalf("identity: %q, %v",id,err) }
	again, err := installationIdentity(root)
	if err != nil || id!=again { t.Fatal("identity changed",err) }
	other, err := installationIdentity(t.TempDir())
	if err != nil || other==id { t.Fatal("separate installation reused identity",err) }
	if err := os.WriteFile(filepath.Join(root,".installation","identity"), []byte("broken"),0600); err!=nil { t.Fatal(err) }
	if _,err := installationIdentity(root); err==nil { t.Fatal("corrupt identity silently replaced") }
}

func TestInstallationEntitlement(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	root := t.TempDir()
	id, err := installationIdentity(root)
	if err != nil { t.Fatal(err) }
	now := time.Now()
	claim := installationEntitlement{"ReForge", id, "license-123", now.Unix()-10, now.Unix()+3600}
	makeToken := func(c installationEntitlement) string {
		b, err := json.Marshal(c)
		if err != nil { t.Fatal(err) }
		p := base64.RawURLEncoding.EncodeToString(b)
		return "v1."+p+"."+base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv,[]byte(entitlementDomain+p)))
	}
	token := makeToken(claim)
	if _,err := verifyInstallationEntitlement(token,id,pub,now);err!=nil { t.Fatal(err) }
	for _, bad := range []string{"v1.bad.bad", token+".extra", strings.Repeat("x",entitlementLimit+1), token[:len(token)-10]+"AAAAAAAAAA"} {
		if _,err := verifyInstallationEntitlement(bad,id,pub,now);err==nil { t.Fatal("accepted invalid token") }
	}
	if _,err := verifyInstallationEntitlement(token,"different",pub,now);err==nil { t.Fatal("accepted another installation") }
	if _,err := verifyInstallationEntitlement(token,id,pub,now.Add(2*time.Hour));err==nil { t.Fatal("accepted expired token") }
	if _,err := verifyInstallationEntitlement(token,id,pub,now.Add(-time.Hour));err==nil { t.Fatal("accepted future token") }
	other,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	if _,err := verifyInstallationEntitlement(token,id,other,now);err==nil { t.Fatal("accepted different issuer") }
	key := base64.RawURLEncoding.EncodeToString(pub)
	if status:=protectionStatus(root,id,key,now);status.Status!="not_installed" { t.Fatal(status) }
	if err:=publishProtectionFile(filepath.Join(root,".installation","entitlement"),[]byte(token),true);err!=nil{t.Fatal(err)}
	if status:=protectionStatus(root,id,key,now);status.Status!="valid"||status.LicenseID!="license-123" { t.Fatal(status) }
	if status:=protectionStatus(root,id,key,now.Add(2*time.Hour));status.Status!="invalid" { t.Fatal(status) }
}
