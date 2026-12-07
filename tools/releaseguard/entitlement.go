package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func printEntitlementPublicKey(path string) error {
	key,err:=loadPublic(path)
	if err!=nil{return err}
	fmt.Println(base64.RawURLEncoding.EncodeToString(key))
	return nil
}

func issueEntitlement(path, id, license, expires string) error {
	raw,err:=hex.DecodeString(id)
	if err!=nil||len(raw)!=32||hex.EncodeToString(raw)!=id{return errors.New("invalid installation ID")}
	if strings.TrimSpace(license)==""||len(license)>128{return errors.New("license ID required (maximum 128 bytes)")}
	exp,err:=time.Parse(time.RFC3339,expires)
	now:=time.Now().Unix()
	if err!=nil||exp.Unix()<=now{return errors.New("expiration must be a future RFC3339 timestamp")}
	key,err:=loadPrivate(path)
	if err!=nil{return err}
	payload,err:=json.Marshal(struct{
		Product string `json:"product"`
		InstallationID string `json:"installation_id"`
		LicenseID string `json:"license_id"`
		IssuedAt int64 `json:"issued_at"`
		ExpiresAt int64 `json:"expires_at"`
	}{"ReForge",id,license,now,exp.Unix()})
	if err!=nil{return err}
	p:=base64.RawURLEncoding.EncodeToString(payload)
	sig:=ed25519.Sign(key,[]byte("reforge-entitlement-v1."+p))
	fmt.Println("v1."+p+"."+base64.RawURLEncoding.EncodeToString(sig))
	return nil
}
