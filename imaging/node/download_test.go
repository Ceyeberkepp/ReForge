package main

import (
 "path/filepath"
 "testing"
 "strings"
 "os"
 "crypto/sha256"
 "fmt"
 "net/http"
 "net/http/httptest"
)
func TestDownloadRejectsUntrustedInputs(t *testing.T){
 target:=filepath.Join(t.TempDir(),"image")
 for _,base:=range []string{"http://example.com","https://user@example.com","https://example.com?x=1"}{
  if err:=downloadJobImage(base,"job",strings.Repeat("x",32),strings.Repeat("a",64),target);err==nil{t.Fatal("accepted invalid URL")}
 }
 if _,err:=os.Stat(target);!os.IsNotExist(err){t.Fatal("unexpected output")}
}

func TestDownloadJobImageIntegrity(t *testing.T){
 data:=[]byte("test imaging payload")
 digest:=fmt.Sprintf("%x",sha256.Sum256(data))
 token:=strings.Repeat("x",32)
 for _,bad:=range []bool{false,true}{
  srv:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   if r.Header.Get("Authorization")!="Bearer "+token||r.URL.Path!="/api/worker/deployments/job/image"{http.Error(w,"denied",403);return}
   w.Header().Set("X-ReForge-Image-SHA256",digest)
   if bad{w.Write([]byte("modified payload"))}else{w.Write(data)}
  }))
  target:=filepath.Join(t.TempDir(),"image")
  err:=downloadJobImageWithClient(srv.Client(),srv.URL,"job",token,digest,target)
  srv.Close()
  if bad{
   if err==nil{t.Fatal("tampering accepted")}
   if _,err:=os.Stat(target);!os.IsNotExist(err){t.Fatal("failed download was not removed")}
  }else{
   if err!=nil{t.Fatal(err)}
   got,err:=os.ReadFile(target)
   if err!=nil||string(got)!=string(data){t.Fatal("image differs")}
  }
 }
}

func TestDownloadRejectsDotSegments(t *testing.T) {
 srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  t.Error("invalid job ID reached server")
  w.WriteHeader(http.StatusBadRequest)
 }))
 defer srv.Close()
 for _, id := range []string{".",".."} {
  target := filepath.Join(t.TempDir(),"image")
  if err := downloadJobImageWithClient(srv.Client(),srv.URL,id,strings.Repeat("x",32),strings.Repeat("a",64),target); err == nil {
   t.Fatal("accepted dot segment")
  }
  if _,err := os.Stat(target); !os.IsNotExist(err) { t.Fatal("unexpected output") }
 }
}
