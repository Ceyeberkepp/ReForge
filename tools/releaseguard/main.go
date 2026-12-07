// releaseguard signs an immutable distribution manifest with an offline
// Ed25519 key. The public key must be trusted independently of the release.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

const manifestName="release-manifest.json"
const signatureName="release-manifest.sig"
const maxManifest=16<<20

type Artifact struct {
	Path string `json:"path"`
	Size int64 `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	Schema int `json:"schema"`
	Product string `json:"product"`
	Version string `json:"version"`
	Artifacts []Artifact `json:"artifacts"`
}

func writeExclusive(path string,data []byte,mode fs.FileMode) error {
	f,err:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,mode)
	if err!=nil{return err}
	_,err=f.Write(data)
	if err==nil{err=f.Sync()}
	if e:=f.Close();err==nil{err=e}
	if err!=nil{_ = os.Remove(path)}
	return err
}

func generateKeys(privatePath,publicPath string) error {
	if privatePath==""||publicPath==""{return errors.New("private and public key paths required")}
	pub,priv,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil{return err}
	p,err:=x509.MarshalPKCS8PrivateKey(priv);if err!=nil{return err}
	q,err:=x509.MarshalPKIXPublicKey(pub);if err!=nil{return err}
	if err=writeExclusive(privatePath,pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:p}),0600);err!=nil{return err}
	if err=writeExclusive(publicPath,pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:q}),0644);err!=nil{_ = os.Remove(privatePath);return err}
	return nil
}

func readSmall(path string,max int64) ([]byte,error) {
	info,err:=os.Lstat(path)
	if err!=nil{return nil,err}
	if !info.Mode().IsRegular()||info.Size()>max{return nil,errors.New("invalid or oversized input")}
	f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
	actual,err:=f.Stat();if err!=nil||!os.SameFile(info,actual){return nil,errors.New("input changed during open")}
	b,err:=io.ReadAll(io.LimitReader(f,max+1))
	if err!=nil{return nil,err}
	if int64(len(b))>max{return nil,errors.New("input exceeds limit")}
	return b,nil
}

func readPEM(path,typ string)([]byte,error){
	b,err:=readSmall(path,8192);if err!=nil{return nil,err}
	block,rest:=pem.Decode(b)
	if block==nil||block.Type!=typ||len(strings.TrimSpace(string(rest)))!=0{return nil,errors.New("invalid PEM key")}
	return block.Bytes,nil
}

func loadPrivate(path string)(ed25519.PrivateKey,error){
	info,err:=os.Lstat(path);if err!=nil{return nil,err}
	if !info.Mode().IsRegular()||info.Mode().Perm()&0077!=0{return nil,errors.New("private key must be a regular file inaccessible to group and others")}
	b,err:=readPEM(path,"PRIVATE KEY");if err!=nil{return nil,err}
	key,err:=x509.ParsePKCS8PrivateKey(b);if err!=nil{return nil,err}
	p,ok:=key.(ed25519.PrivateKey);if !ok{return nil,errors.New("Ed25519 private key required")}
	return p,nil
}
func loadPublic(path string)(ed25519.PublicKey,error){
	b,err:=readPEM(path,"PUBLIC KEY");if err!=nil{return nil,err}
	key,err:=x509.ParsePKIXPublicKey(b);if err!=nil{return nil,err}
	p,ok:=key.(ed25519.PublicKey);if !ok{return nil,errors.New("Ed25519 public key required")}
	return p,nil
}

func collect(root string)([]Artifact,error){
	info,err:=os.Lstat(root);if err!=nil{return nil,err}
	if !info.IsDir(){return nil,errors.New("release root must be a real directory")}
	r,err:=os.OpenRoot(root);if err!=nil{return nil,err};defer r.Close()
	out:=[]Artifact{}
	err=fs.WalkDir(r.FS(),".",func(path string,d fs.DirEntry,err error)error{
		if err!=nil{return err}
		if path=="."{return nil}
		if d.Type()&os.ModeSymlink!=0{return fmt.Errorf("symlink not allowed in release: %s",path)}
		if strings.HasPrefix(filepath.Base(path),"."){return fmt.Errorf("hidden artifact not allowed: %s",path)}
		if d.IsDir(){return nil}
		if path==manifestName||path==signatureName{return nil}
		if !d.Type().IsRegular(){return fmt.Errorf("non-regular release file: %s",path)}
		switch strings.ToLower(filepath.Ext(path)){
		case ".pem",".key",".map",".go",".ts",".tsx",".jsx":return fmt.Errorf("source, debug or key artifact not allowed: %s",path)
		}
		expected,err:=d.Info();if err!=nil{return err}
		f,err:=r.Open(path);if err!=nil{return err}
		actual,err:=f.Stat()
		if err!=nil||!actual.Mode().IsRegular()||!os.SameFile(expected,actual){f.Close();return fmt.Errorf("artifact changed during open: %s",path)}
		h:=sha256.New()
		n,err:=io.Copy(h,f);closeErr:=f.Close()
		if err!=nil{return err};if closeErr!=nil{return closeErr}
		if n!=actual.Size(){return fmt.Errorf("artifact changed during hashing: %s",path)}
		out=append(out,Artifact{path,n,hex.EncodeToString(h.Sum(nil))})
		return nil
	})
	if err!=nil{return nil,err}
	if len(out)==0{return nil,errors.New("release directory is empty")}
	sort.Slice(out,func(i,j int)bool{return out[i].Path<out[j].Path})
	return out,nil
}

// Signing keys must never become part of the distribution, even when named
// without a conventional .pem extension.
func rejectKeyInRelease(root,keyPath string) error {
	dir,err:=filepath.EvalSymlinks(root);if err!=nil{return err}
	dir,err=filepath.Abs(dir);if err!=nil{return err}
	key,err:=filepath.EvalSymlinks(keyPath);if err!=nil{return err}
	key,err=filepath.Abs(key);if err!=nil{return err}
	rel,err:=filepath.Rel(dir,key);if err!=nil{return err}
	if rel=="."||(rel!=".."&&!strings.HasPrefix(rel,".."+string(filepath.Separator))){return errors.New("signing or trust key must be outside release directory")}
	return nil
}

func sign(root,version,keyPath string) error {
	if strings.TrimSpace(version)==""||len(version)>160{return errors.New("release version required")}
	if err:=rejectKeyInRelease(root,keyPath);err!=nil{return err}
	key,err:=loadPrivate(keyPath);if err!=nil{return err}
	artifacts,err:=collect(root);if err!=nil{return err}
	m:=Manifest{1,"ReForge",version,artifacts}
	data,err:=json.MarshalIndent(m,"","  ");if err!=nil{return err}
	data=append(data,'\n')
	if len(data)>maxManifest{return errors.New("manifest size limit exceeded")}
	sig:=[]byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key,data))+"\n")
	manifestPath:=filepath.Join(root,manifestName)
	if err:=writeExclusive(manifestPath,data,0644);err!=nil{return err}
	if err:=writeExclusive(filepath.Join(root,signatureName),sig,0644);err!=nil{_ = os.Remove(manifestPath);return err}
	return nil
}

func verify(root,keyPath,expectedVersion string)error{
	if expectedVersion==""{return errors.New("expected release version required")}
	if err:=rejectKeyInRelease(root,keyPath);err!=nil{return err}
	key,err:=loadPublic(keyPath);if err!=nil{return err}
	data,err:=readSmall(filepath.Join(root,manifestName),maxManifest);if err!=nil{return err}
	b,err:=readSmall(filepath.Join(root,signatureName),1024);if err!=nil{return err}
	sig,err:=base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err!=nil||!ed25519.Verify(key,data,sig){return errors.New("release signature invalid")}
	var m Manifest
	if err:=json.Unmarshal(data,&m);err!=nil{return err}
	if m.Schema!=1||m.Product!="ReForge"||m.Version!=expectedVersion{return errors.New("wrong release product, schema or version")}
	actual,err:=collect(root);if err!=nil{return err}
	if !reflect.DeepEqual(actual,m.Artifacts){return errors.New("release files differ from signed manifest")}
	fmt.Printf("Verified ReForge release %s (%d artifacts)\n",m.Version,len(actual))
	return nil
}

func main(){
	action:=flag.String("action","","keygen, sign, verify, issue-entitlement or entitlement-public-key")
	installationID:=flag.String("installation-id","","installation ID from ReForge Settings")
	licenseID:=flag.String("license-id","","entitlement identifier")
	expires:=flag.String("expires","","entitlement expiration in RFC3339 UTC")
	root:=flag.String("root","","staged release directory")
	version:=flag.String("version","","release version (required for sign and verify)")
	priv:=flag.String("private-key","","offline Ed25519 private PEM")
	pub:=flag.String("public-key","","independently trusted public PEM")
	flag.Parse()
	var err error
	switch *action{
	case "keygen":err=generateKeys(*priv,*pub)
	case "sign":if *root==""||*priv==""{err=errors.New("release directory and private key required")}else{err=sign(*root,*version,*priv)}
	case "verify":if *root==""||*pub==""{err=errors.New("release directory and public key required")}else{err=verify(*root,*pub,*version)}
	case "issue-entitlement":err=issueEntitlement(*priv,*installationID,*licenseID,*expires)
	case "entitlement-public-key":err=printEntitlementPublicKey(*pub)
	default:err=errors.New("specify a supported action")
	}
	if err!=nil{fmt.Fprintln(os.Stderr,"releaseguard:",err);os.Exit(1)}
}
