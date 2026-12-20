package main

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "testing"
)

func TestTransferPrefixDigestsBoundaries(t *testing.T){
 first:=bytes.Repeat([]byte{7},int(transferChunkBytes))
 last:=[]byte("tail")
 full:=append(first,last...)
 size:=int64(len(full))
 digests,err:=transferPrefixDigests(bytes.NewReader(full),size,size)
 if err!=nil||len(digests)!=2{t.Fatalf("unexpected full prefix result %v %v",digests,err)}
 a,b:=sha256.Sum256(first),sha256.Sum256(last)
 if digests[0]!=hex.EncodeToString(a[:])||digests[1]!=hex.EncodeToString(b[:]){t.Fatal("incorrect chunk digests")}
 partial,err:=transferPrefixDigests(bytes.NewReader(full),transferChunkBytes,size)
 if err!=nil||len(partial)!=1||partial[0]!=digests[0]{t.Fatal("incorrect committed prefix")}
 if _,err:=transferPrefixDigests(bytes.NewReader(full),transferChunkBytes+1,size);err==nil{t.Fatal("accepted uncommitted partial chunk")}
 if _,err:=transferPrefixDigests(bytes.NewReader(last),size,size);err==nil{t.Fatal("accepted truncated staging data")}
 empty,err:=transferPrefixDigests(bytes.NewReader(nil),0,size)
 if err!=nil||len(empty)!=0{t.Fatal("rejected empty prefix")}
}
