package main

import (
 "testing"
 "net/http/httptest"
 "time"
)

func TestRemoteImageGrantScopeAndExpiry(t *testing.T){
 now:=time.Now().UTC()
 expiry:=now.Add(time.Hour)
 token:=randomToken(32)
 job:=DeploymentJob{Status:"waiting",RemoteImageHash:remoteImageDigest(token),RemoteImageExpires:&expiry}
 if !validRemoteImageGrant(job,token,now){t.Fatal("valid grant rejected")}
 if validRemoteImageGrant(job,randomToken(32),now){t.Fatal("unrelated token accepted")}
 if validRemoteImageGrant(job,token,expiry){t.Fatal("expired grant accepted")}
 job.Status="canceled"
 if validRemoteImageGrant(job,token,now){t.Fatal("canceled job accepted")}
 job.Status="waiting";job.RemoteImageHash=""
 if validRemoteImageGrant(job,token,now){t.Fatal("revoked grant accepted")}
}

func TestRemoteImageHTTPSProxyTrust(t *testing.T){
 t.Setenv("REFORGE_REMOTE_IMAGE_TRUSTED_PROXY_IPS","192.0.2.10,2001:db8::10")
 for _,tc:=range []struct{peer,proto string;want bool}{
  {"192.0.2.10:12345","https",true},
  {"[2001:db8::10]:12345","https",true},
  {"192.0.2.11:12345","https",false},
  {"192.0.2.10:12345","http",false},
  {"192.0.2.10:12345","https,http",false},
  {"malformed","https",false},
 }{
  r:=httptest.NewRequest("GET","http://api/image",nil)
  r.RemoteAddr=tc.peer;r.Header.Set("X-Forwarded-Proto",tc.proto)
  if remoteImageHTTPS(r)!=tc.want{t.Errorf("peer %s, protocol %s: expected %v",tc.peer,tc.proto,tc.want)}
 }
 r:=httptest.NewRequest("GET","http://api/image",nil)
 r.RemoteAddr="192.0.2.10:12345";r.Header.Add("X-Forwarded-Proto","https");r.Header.Add("X-Forwarded-Proto","http")
 if remoteImageHTTPS(r){t.Fatal("accepted ambiguous forwarded header")}
 t.Setenv("REFORGE_REMOTE_IMAGE_TRUSTED_PROXY_IPS","")
 r.Header.Set("X-Forwarded-Proto","https")
 if remoteImageHTTPS(r){t.Fatal("accepted unconfigured proxy")}
 if !remoteImageHTTPS(httptest.NewRequest("GET","https://api/image",nil)){t.Fatal("direct TLS rejected")}
}
