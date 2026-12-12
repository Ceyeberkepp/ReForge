package main

import (
 "testing"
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
