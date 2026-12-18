package main
import("testing";"time";"strings")
func TestTOTPReferenceAndReplay(t *testing.T){
 seed:=mfaEncoding.EncodeToString([]byte("12345678901234567890"))
 now:=time.Unix(59,0)
 if totpAt(seed,1)!="287082"{t.Fatal("RFC 6238 mismatch")}
 step,ok:=matchTOTPStep(seed,"287082",now,0);if !ok||step!=1{t.Fatal("valid code rejected")}
 if _,ok:=matchTOTPStep(seed,"287082",now,1);ok{t.Fatal("replay accepted")}
 if _,ok:=matchTOTPStep(seed,"abc123",now,0);ok{t.Fatal("invalid accepted")}
}
func TestMFAEncryptionBinding(t *testing.T){
 a:=&App{cfg:Config{WorkerToken:strings.Repeat("x",40)}}
 encrypted,err:=a.sealMFA("user-a","seed");if err!=nil{t.Fatal(err)}
 if encrypted=="seed"{t.Fatal("plaintext stored")}
 decoded,err:=a.openMFA("user-a",encrypted);if err!=nil||decoded!="seed"{t.Fatal("roundtrip failed")}
 if _,err:=a.openMFA("user-b",encrypted);err==nil{t.Fatal("cross-account seed accepted")}
}

func TestMFARejectsInactiveAccountBeforeCredentialLookup(t *testing.T){
 a:=&App{}
 for _,u:=range []*User{
  {ID:"disabled",MFAEnabled:true,Disabled:true},
  {ID:"not-enrolled",MFAEnabled:false},
 }{
  for _,code:=range []string{"123456",strings.Repeat("A",26)}{
   if a.consumeMFA(u,code,time.Now().UTC()){t.Fatal("inactive account accepted")}
  }
 }
}
func TestMFARecoveryDigestScope(t *testing.T){
 code:=strings.Repeat("A",26)
 if recoveryDigest("user-a",code)==recoveryDigest("user-b",code){t.Fatal("recovery code is not account-bound")}
 if recoveryDigest("user-a",code)!=recoveryDigest("user-a",strings.ToLower(code)){t.Fatal("case normalization mismatch")}
}

func TestMFASessionRevisionTransitions(t *testing.T){
 for _,tc:=range []struct{account,session string;enabled,want bool}{
  {"","",false,true}, // unchanged legacy account
  {"","",true,false}, // MFA account cannot accept unbound sessions
  {"new","",true,false}, // concurrent password-only login before enable
  {"new","new",true,true},
  {"disabled","new",false,false}, // session issued before disable
  {"disabled","",false,false}, // stale pre-enrollment session or PXE token
  {"disabled","disabled",false,true},
  {"re-enrolled","new",true,false},
 }{
  if validMFASession(tc.account,tc.session,tc.enabled)!=tc.want{
   t.Errorf("revision check failed for %+v",tc)
  }
 }
}
