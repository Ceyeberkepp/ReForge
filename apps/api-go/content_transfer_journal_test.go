package main

import (
 "time"
 "os"
 "path/filepath"
 "testing"
)

func TestPendingChunkRecovery(t *testing.T) {
 for _, tc := range []struct{name string; extra int64}{
  {"empty",0},{"partial",123},{"complete",transferChunkBytes},
 } {
  t.Run(tc.name,func(t *testing.T){
   dir:=t.TempDir()
   path:=filepath.Join(dir,"data")
   f,err:=os.Create(path);if err!=nil{t.Fatal(err)}
   if err=f.Truncate(transferChunkBytes);err!=nil{t.Fatal(err)}
   if _,err=f.WriteAt([]byte("keep"),0);err!=nil{t.Fatal(err)}
   if err=f.Sync();err!=nil{t.Fatal(err)}
   if err=beginPendingChunk(dir,transferChunkBytes);err!=nil{t.Fatal(err)}
   if err=f.Truncate(transferChunkBytes+tc.extra);err!=nil{t.Fatal(err)}
   if err=f.Close();err!=nil{t.Fatal(err)}
   for i:=0;i<2;i++ {
    if err=recoverPendingChunk(dir,2*transferChunkBytes);err!=nil{t.Fatal(err)}
   }
   info,err:=os.Stat(path);if err!=nil{t.Fatal(err)}
   if info.Size()!=transferChunkBytes{t.Fatalf("offset %d",info.Size())}
   f,err=os.Open(path);if err!=nil{t.Fatal(err)}
   defer f.Close()
   b:=make([]byte,4)
   if _,err=f.ReadAt(b,0);err!=nil||string(b)!="keep"{t.Fatalf("committed bytes changed: %q %v",b,err)}
   if _,err=os.Stat(filepath.Join(dir,"pending"));!os.IsNotExist(err){t.Fatalf("journal not removed: %v",err)}
  })
 }
}

func TestPendingChunkRejectsInvalidJournal(t *testing.T){
 dir:=t.TempDir()
 path:=filepath.Join(dir,"data")
 if err:=os.WriteFile(path,[]byte("keep"),0600);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(filepath.Join(dir,"pending"),[]byte("3"),0600);err!=nil{t.Fatal(err)}
 if err:=recoverPendingChunk(dir,transferChunkBytes);err==nil{t.Fatal("invalid offset accepted")}
 b,err:=os.ReadFile(path);if err!=nil||string(b)!="keep"{t.Fatalf("data changed: %q %v",b,err)}
}

func TestWriteNewTransferFilePreservesExisting(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"metadata")
 if err:=writeNewTransferFile(path,[]byte("original"));err!=nil{t.Fatal(err)}
 if err:=writeNewTransferFile(path,[]byte("replacement"));!os.IsExist(err){t.Fatalf("expected existing-file error: %v",err)}
 b,err:=os.ReadFile(path);if err!=nil||string(b)!="original"{t.Fatalf("session changed: %q %v",b,err)}
}

func TestTransferExpiryIncompleteSession(t *testing.T) {
 dir:=t.TempDir()
 now:=time.Now()
 old:=now.Add(-8*24*time.Hour)
 if transferExpired(dir,now){t.Fatal("fresh incomplete session expired")}
 if err:=os.Chtimes(dir,old,old);err!=nil{t.Fatal(err)}
 if !transferExpired(dir,now){t.Fatal("abandoned incomplete session retained")}
 data:=filepath.Join(dir,"data")
 if err:=os.WriteFile(data,[]byte("keep"),0600);err!=nil{t.Fatal(err)}
 if err:=os.Chtimes(dir,old,old);err!=nil{t.Fatal(err)}
 if transferExpired(dir,now){t.Fatal("fresh data expired")}
 if err:=os.Chtimes(data,old,old);err!=nil{t.Fatal(err)}
 if !transferExpired(dir,now){t.Fatal("old data not expired")}
}

func TestLinkTransferImageRetry(t *testing.T) {
 dir:=t.TempDir()
 src:=filepath.Join(dir,"data")
 dst:=filepath.Join(dir,"published")
 if err:=os.WriteFile(src,[]byte("image"),0600);err!=nil{t.Fatal(err)}
 for i:=0;i<2;i++ {if err:=linkTransferImage(src,dst);err!=nil{t.Fatal(err)}}
 other:=filepath.Join(dir,"other")
 if err:=os.WriteFile(other,[]byte("existing"),0600);err!=nil{t.Fatal(err)}
 if err:=linkTransferImage(src,other);err==nil{t.Fatal("unrelated destination accepted")}
 b,err:=os.ReadFile(other);if err!=nil||string(b)!="existing"{t.Fatalf("destination changed: %q %v",b,err)}
}

func TestLinkTransferRejectsNonRegularSource(t *testing.T) {
 dir:=t.TempDir()
 target:=filepath.Join(dir,"original")
 if err:=os.WriteFile(target,[]byte("keep"),0600);err!=nil{t.Fatal(err)}
 link:=filepath.Join(dir,"symlink")
 if err:=os.Symlink(target,link);err!=nil{t.Fatal(err)}
 for _,src:=range []string{link,dir}{
  dst:=filepath.Join(dir,"published")
  if err:=linkTransferImage(src,dst);err==nil{t.Fatal("nonregular source accepted")}
  if _,err:=os.Lstat(dst);!os.IsNotExist(err){t.Fatalf("unexpected published file: %v",err)}
 }
 b,err:=os.ReadFile(target);if err!=nil||string(b)!="keep"{t.Fatalf("original changed: %q %v",b,err)}
}
