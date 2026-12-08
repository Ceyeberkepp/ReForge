package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const entitlementLimit = 8192
const entitlementDomain = "reforge-entitlement-v1."

type installationEntitlement struct {
	Product string `json:"product"`
	InstallationID string `json:"installation_id"`
	LicenseID string `json:"license_id"`
	IssuedAt int64 `json:"issued_at"`
	ExpiresAt int64 `json:"expires_at"`
}

type installationStatus struct {
	InstallationID string `json:"installation_id"`
	Status string `json:"status"`
	LicenseID string `json:"license_id,omitempty"`
	ExpiresAt int64 `json:"expires_at,omitempty"`
}

func readProtectionFile(path string, max int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() || info.Size() > max || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("invalid protection file")
	}
	f, err := os.Open(path)
	if err != nil { return nil, err }
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) { return nil, errors.New("protection file changed") }
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil { return nil, err }
	if int64(len(b)) > max { return nil, errors.New("protection file too large") }
	return b, nil
}

// The temporary file is complete before it is published. A hard link avoids
// replacing an existing identity even if two API processes initialize at once.
func publishProtectionFile(path string, data []byte, replace bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".protection-*")
	if err != nil { return err }
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil { err = f.Sync() }
	if e := f.Close(); err == nil { err = e }
	if err != nil { return err }
	if replace { err = os.Rename(f.Name(), path) } else { err = os.Link(f.Name(), path) }
	if err != nil { return err }
	dir, err := os.Open(filepath.Dir(path))
	if err != nil { return err }
	defer dir.Close()
	return dir.Sync()
}

func installationIdentity(root string) (string, error) {
	dir := filepath.Join(root, ".installation")
	if err := os.MkdirAll(dir, 0700); err != nil { return "", err }
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("invalid installation identity directory")
	}
	path := filepath.Join(dir, "identity")
	b, err := readProtectionFile(path, 64)
	if os.IsNotExist(err) {
		// Do not silently generate a new identity if a license already exists.
		if _, e := os.Lstat(filepath.Join(dir, "entitlement")); !os.IsNotExist(e) {
			return "", errors.New("installation identity missing")
		}
		seed := make([]byte, 32)
		if _, err = rand.Read(seed); err != nil { return "", err }
		err = publishProtectionFile(path, []byte(hex.EncodeToString(seed)), false)
		if err != nil && !os.IsExist(err) { return "", err }
		b, err = readProtectionFile(path, 64)
	}
	if err != nil { return "", err }
	decoded, err := hex.DecodeString(string(b))
	if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != string(b) {
		return "", errors.New("invalid installation identity")
	}
	return string(b), nil
}

func entitlementPublicKey(encoded string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(b) != ed25519.PublicKeySize { return nil, errors.New("invalid issuer public key") }
	return ed25519.PublicKey(b), nil
}

func verifyInstallationEntitlement(token, identity string, key ed25519.PublicKey, now time.Time) (installationEntitlement, error) {
	var claim installationEntitlement
	if len(token) > entitlementLimit || len(key) != ed25519.PublicKeySize { return claim, errors.New("invalid entitlement") }
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" { return claim, errors.New("invalid entitlement format") }
	payload, err := base64.RawURLEncoding.Strict().DecodeString(parts[1])
	if err != nil { return claim, errors.New("invalid entitlement payload") }
	sig, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if err != nil || !ed25519.Verify(key, []byte(entitlementDomain+parts[1]), sig) {
		return claim, errors.New("invalid entitlement signature")
	}
	d := json.NewDecoder(strings.NewReader(string(payload)))
	d.DisallowUnknownFields()
	if err := d.Decode(&claim); err != nil { return claim, errors.New("invalid entitlement claims") }
	var extra any
	if d.Decode(&extra) != io.EOF { return claim, errors.New("invalid entitlement claims") }
	if claim.Product != "ReForge" || claim.InstallationID != identity || strings.TrimSpace(claim.LicenseID) == "" || len(claim.LicenseID) > 128 {
		return claim, errors.New("entitlement is not for this installation")
	}
	if claim.IssuedAt <= 0 || claim.ExpiresAt <= claim.IssuedAt || claim.IssuedAt > now.Unix() || claim.ExpiresAt <= now.Unix() {
		return claim, errors.New("entitlement is expired or not yet valid")
	}
	return claim, nil
}

func protectionStatus(root, identity, encodedKey string, now time.Time) installationStatus {
	result := installationStatus{InstallationID: identity, Status: "unconfigured"}
	if encodedKey == "" { return result }
	key, err := entitlementPublicKey(encodedKey)
	if err != nil { result.Status = "invalid_issuer"; return result }
	b, err := readProtectionFile(filepath.Join(root, ".installation", "entitlement"), entitlementLimit)
	if os.IsNotExist(err) { result.Status = "not_installed"; return result }
	result.Status = "invalid"
	if err != nil { return result }
	claim, err := verifyInstallationEntitlement(string(b), identity, key, now)
	if err != nil { return result }
	result.Status, result.LicenseID, result.ExpiresAt = "valid", claim.LicenseID, claim.ExpiresAt
	return result
}

func (a *App) installationProtection(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w, r, "installation.manage") { return }
	identity, err := installationIdentity(a.cfg.ContentRoot)
	if err != nil { writeJSON(w, 500, map[string]string{"detail":"Installation identity unavailable; check persistent storage"}); return }
	w.Header().Set("Cache-Control","no-store")
	writeJSON(w, 200, protectionStatus(a.cfg.ContentRoot, identity, os.Getenv("REFORGE_ENTITLEMENT_PUBLIC_KEY"), time.Now()))
}

func (a *App) installEntitlement(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w, r, "installation.manage") { return }
	r.Body = http.MaxBytesReader(w, r.Body, entitlementLimit*2)
	var input struct { Token string `json:"token"` }
	if err := decodeJSON(r, &input); err != nil { writeJSON(w, 400, map[string]string{"detail":"Invalid entitlement request"}); return }
	keyText := os.Getenv("REFORGE_ENTITLEMENT_PUBLIC_KEY")
	key, err := entitlementPublicKey(keyText)
	if err != nil { writeJSON(w, 503, map[string]string{"detail":"Entitlement issuer is not configured correctly"}); return }
	identity, err := installationIdentity(a.cfg.ContentRoot)
	if err != nil { writeJSON(w, 500, map[string]string{"detail":"Installation identity unavailable"}); return }
	token := strings.TrimSpace(input.Token)
	claim, err := verifyInstallationEntitlement(token, identity, key, time.Now())
	if err != nil {
		a.audit(r, "install", "entitlement", "", false, "validation failed")
		writeJSON(w, 400, map[string]string{"detail":err.Error()}); return
	}
	if err := publishProtectionFile(filepath.Join(a.cfg.ContentRoot, ".installation", "entitlement"), []byte(token), true); err != nil {
		writeJSON(w, 500, map[string]string{"detail":"Could not store entitlement"}); return
	}
	a.audit(r, "install", "entitlement", "", true, "")
	w.Header().Set("Cache-Control","no-store")
	writeJSON(w, 200, installationStatus{InstallationID:identity, Status:"valid", LicenseID:claim.LicenseID, ExpiresAt:claim.ExpiresAt})
}
