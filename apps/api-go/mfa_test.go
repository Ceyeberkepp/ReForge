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
