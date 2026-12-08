package main

import (
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "strings"
 "time"
)

// Fetch only from an authenticated HTTPS API, with an expected digest supplied
// independently by the trusted job plan. Do not forward credentials on redirects.
func downloadJobImage(base, jobID, token, expected, target string) error {
 return downloadJobImageWithClient(&http.Client{Timeout:2*time.Hour},base,jobID,token,expected,target)
}

func downloadJobImageWithClient(client *http.Client,base, jobID, token, expected, target string) error {
 u,err:=url.Parse(base)
 if err!=nil||u.Scheme!="https"||u.Host==""||u.User!=nil||u.RawQuery!=""||u.Fragment!="" {
  return errors.New("image download requires a valid HTTPS API URL")
 }
 if len(token)<32||jobID==""||jobID=="."||jobID==".."||strings.ContainsAny(jobID,"/\\")||target=="" {
  return errors.New("job ID, worker token and destination are required")
 }
 if len(expected)!=64 {return errors.New("expected SHA-256 is required")}
 if _,err:=hex.DecodeString(expected);err!=nil{return errors.New("invalid expected SHA-256")}
 endpoint:=strings.TrimRight(base,"/")+"/api/worker/deployments/"+url.PathEscape(jobID)+"/image"
 req,err:=http.NewRequest(http.MethodGet,endpoint,nil)
 if err!=nil{return err}
 req.Header.Set("Authorization","Bearer "+token)
 req.Header.Set("Accept-Encoding","identity")
 safeClient:=*client
 safeClient.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
 resp,err:=safeClient.Do(req)
 if err!=nil{return err}
 defer resp.Body.Close()
 if resp.StatusCode!=http.StatusOK{return fmt.Errorf("image retrieval failed: HTTP %d",resp.StatusCode)}
 if !strings.EqualFold(resp.Header.Get("X-ReForge-Image-SHA256"),expected) {
  return errors.New("server image metadata differs from expected digest")
 }
 out,err:=newDestination(target)
 if err!=nil{return err}
 success:=false
 defer func(){out.Close();if !success{os.Remove(target)}}()
 hash:=sha256.New()
 count,err:=io.CopyBuffer(io.MultiWriter(sparseOutput{out},hash),resp.Body,make([]byte,1<<20))
 if err!=nil{return err}
 if resp.ContentLength>=0&&count!=resp.ContentLength{return errors.New("incomplete image download")}
 if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)),expected){return errors.New("downloaded image checksum mismatch")}
 if err:=out.Truncate(count);err!=nil{return err}
 if err:=out.Sync();err!=nil{return err}
 if err:=out.Close();err!=nil{return err}
 success=true
 return nil
}
