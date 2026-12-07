package main

import (
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T)(string,string,string){
	t.Helper()
	dir:=t.TempDir()
	root:=filepath.Join(dir,"release")
	if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
	priv,pub:=filepath.Join(dir,"private.pem"),filepath.Join(dir,"public.pem")
	if err:=generateKeys(priv,pub);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(root,"reforge-api"),[]byte("official binary"),0700);err!=nil{t.Fatal(err)}
	return root,priv,pub
}

func TestSignedReleaseIntegrity(t *testing.T){
	for _,change:=range []string{"none","changed","extra","removed","manifest","signature","wrong version","symlink"}{
		t.Run(change,func(t *testing.T){
			root,priv,pub:=fixture(t)
			if err:=sign(root,"v1",priv);err!=nil{t.Fatal(err)}
			version:="v1"
			var err error
			switch change{
			case "changed":err=os.WriteFile(filepath.Join(root,"reforge-api"),[]byte("modified binary"),0700)
			case "extra":err=os.WriteFile(filepath.Join(root,"extra"),[]byte("extra"),0600)
			case "removed":err=os.Remove(filepath.Join(root,"reforge-api"))
			case "manifest":err=os.WriteFile(filepath.Join(root,manifestName),[]byte("{}"),0600)
			case "signature":err=os.WriteFile(filepath.Join(root,signatureName),[]byte("bad"),0600)
			case "wrong version":version="v2"
			case "symlink":err=os.Symlink(filepath.Join(root,"reforge-api"),filepath.Join(root,"link"))
			}
			if err!=nil{t.Fatal(err)}
			err=verify(root,pub,version)
			if (err==nil)!=(change=="none"){t.Fatalf("unexpected verification result: %v",err)}
		})
	}
}

func TestRejectSourceOrPrivateKeyInRelease(t *testing.T){
	root,priv,pub:=fixture(t)
	if err:=os.WriteFile(filepath.Join(root,"debug.js.map"),[]byte("source"),0600);err!=nil{t.Fatal(err)}
	if err:=sign(root,"v1",priv);err==nil{t.Fatal("source map accepted")}
	if err:=os.Remove(filepath.Join(root,"debug.js.map"));err!=nil{t.Fatal(err)}
	inside:=filepath.Join(root,"key-without-extension")
	otherPub:=filepath.Join(filepath.Dir(pub),"other.pem")
	if err:=generateKeys(inside,otherPub);err!=nil{t.Fatal(err)}
	if err:=sign(root,"v1",inside);err==nil{t.Fatal("release-contained signing key accepted")}
}
