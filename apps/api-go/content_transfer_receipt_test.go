package main

import (
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestTransferCompletionReceiptSurvivesStagingCleanup(t *testing.T){
 dir:=filepath.Join(t.TempDir(),"4b6d39f2-02c5-44b4-b3e4-f8f1bd3358fd")
 if err:=os.Mkdir(dir,0700);err!=nil{t.Fatal(err)}
 if got,err:=readTransferReceipt(dir,10);err!=nil||got!=nil{t.Fatalf("missing receipt: %v %v",got,err)}
 data:=filepath.Join(dir,"data")
 if err:=os.WriteFile(data,[]byte("0123456789"),0600);err!=nil{t.Fatal(err)}
 receipt:=transferReceipt{ID:filepath.Base(dir),Path:"/verified/gold/image",Checksum:strings.Repeat("a",64),Size:10}
 if err:=saveTransferReceipt(dir,receipt);err!=nil{t.Fatal(err)}
 if err:=os.Remove(data);err!=nil{t.Fatal(err)}
 for i:=0;i<2;i++{
  got,err:=readTransferReceipt(dir,10)
  if err!=nil||got==nil||*got!=receipt{t.Fatalf("receipt retry %d: %v, %v",i,got,err)}
 }
 if _,err:=readTransferReceipt(dir,11);err==nil{t.Fatal("accepted mismatched size")}
 if transferExpired(dir,time.Now()){t.Fatal("newly completed receipt expired")}
 if !transferExpired(dir,time.Now().Add(8*24*time.Hour)){t.Fatal("old receipt did not expire")}
}
func TestTransferReceiptRejectsWrongIDAndCorruption(t *testing.T){
 dir:=t.TempDir()
 receipt:=transferReceipt{ID:"another-transfer",Path:"/verified/image",Checksum:strings.Repeat("b",64),Size:10}
 if err:=saveTransferReceipt(dir,receipt);err!=nil{t.Fatal(err)}
 if _,err:=readTransferReceipt(dir,0);err==nil{t.Fatal("accepted unrelated receipt")}
 if err:=os.WriteFile(filepath.Join(dir,"receipt"),[]byte("invalid"),0600);err!=nil{t.Fatal(err)}
 if _,err:=readTransferReceipt(dir,0);err==nil{t.Fatal("accepted corrupted receipt")}
}
