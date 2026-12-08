package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadStorageBytesAndCleanup(t *testing.T){
	root:=t.TempDir()
	app:=&App{cfg:Config{ContentRoot:root}}
	if err:=app.ensureContentRoot();err!=nil{t.Fatal(err)}
	for _,tc:=range []struct{name string;body string;truncated bool;want int}{
		{"ok","driver pack",false,200},
		{"empty","",false,400},
		{"interrupted","some bytes",true,400},
	}{
		t.Run(tc.name,func(t *testing.T){
			var body bytes.Buffer
			mw:=multipart.NewWriter(&body)
			part,err:=mw.CreateFormFile("file","pack.zip")
			if err!=nil{t.Fatal(err)}
			if _,err=part.Write([]byte(tc.body));err!=nil{t.Fatal(err)}
			if !tc.truncated{if err=mw.Close();err!=nil{t.Fatal(err)}}
			r:=httptest.NewRequest(http.MethodPost,"/upload",&body)
			r.Header.Set("Content-Type",mw.FormDataContentType())
			p,err:=firstFilePart(r);if err!=nil{t.Fatal(err)}
			w:=httptest.NewRecorder()
			path,sum,n,ok:=app.storeUploadPart(w,r,"driver","test",p)
			if w.Code!=tc.want{t.Fatalf("status %d, want %d: %s",w.Code,tc.want,w.Body)}
			if tc.want==200 {
				if !ok||n!=int64(len(tc.body))||sum!=fmt.Sprintf("%x",sha256.Sum256([]byte(tc.body))){t.Fatal("incorrect upload metadata")}
				got,err:=os.ReadFile(path);if err!=nil||string(got)!=tc.body{t.Fatal("incorrect bytes",err)}
				if contentFileState(path)!="stored"{t.Fatal("file not reported stored")}
				if err=os.Remove(path);err!=nil{t.Fatal(err)}
			}else if ok{t.Fatal("invalid file accepted")}
			entries,err:=os.ReadDir(filepath.Join(root,"driver"));if err!=nil||len(entries)!=0{t.Fatal("unexpected partial file",entries,err)}
		})
	}
}

func TestAtomicUploadRejectsBeforeCatalogInsert(t *testing.T){
	app:=&App{cfg:Config{ContentRoot:t.TempDir()}}
	for _,metadata:=range []string{"","{}",`{"name":"test"}`}{
		var body bytes.Buffer
		mw:=multipart.NewWriter(&body)
		if err:=mw.WriteField("metadata",metadata);err!=nil{t.Fatal(err)}
		if err:=mw.Close();err!=nil{t.Fatal(err)}
		r:=httptest.NewRequest(http.MethodPost,"/api/isos/upload",&body)
		r.Header.Set("Content-Type",mw.FormDataContentType())
		r=r.WithContext(context.WithValue(r.Context(),userKey,&User{Role:"admin"}))
		w:=httptest.NewRecorder()
		app.createContentUpload("iso")(w,r)
		if w.Code!=400{t.Fatalf("invalid upload accepted: %d %s",w.Code,w.Body)}
	}
}

func TestUploadStorageMessages(t *testing.T){
	w:=httptest.NewRecorder()
	uploadStorageError(w,os.ErrPermission)
	if w.Code!=500||!strings.Contains(w.Body.String(),"not writable"){t.Fatal(w.Code,w.Body.String())}
}

func TestNewUploadInvalidatesSysprepClaim(t *testing.T) {
 v:=GoldImage{SysprepReady:true,ImagePath:"old",Checksum:"old"}
 setUploadedGoldBytes(&v,"new","digest")
 if v.SysprepReady || v.ImagePath!="new" || v.Checksum!="digest" {t.Fatal("new bytes inherited old attestation or metadata")}
}
