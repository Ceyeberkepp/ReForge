package main

import (
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestPendingUploadOwnershipAndProgress(t *testing.T){
 root:=t.TempDir();id:="4b6d39f2-02c5-44b4-b3e4-f8f1bd3358fd";dir:=filepath.Join(root,id)
 if err:=os.Mkdir(dir,0700);err!=nil{t.Fatal(err)}
 size:=transferChunkBytes+10
 b,_:=json.Marshal(contentTransfer{Owner:"owner-a",Kind:"iso",Name:"image.iso",Size:size})
 if err:=os.WriteFile(filepath.Join(dir,"metadata"),b,0600);err!=nil{t.Fatal(err)}
 f,err:=os.Create(filepath.Join(dir,"data"));if err!=nil{t.Fatal(err)}
 if err=f.Truncate(transferChunkBytes+5);err!=nil{t.Fatal(err)};f.Close()
 if row:=inspectPendingUpload(root,id,"owner-b","iso");row!=nil{t.Fatal("leaked transfer to other owner")}
 if row:=inspectPendingUpload(root,id,"owner-a","gold");row!=nil{t.Fatal("leaked transfer into wrong catalog")}
 if row:=inspectPendingUpload(root,id,"owner-a","iso");row==nil||row.State!="unavailable"||row.Offset!=nil{t.Fatalf("reported uncommitted partial bytes: %+v",row)}
 if err:=os.WriteFile(filepath.Join(dir,"pending"),[]byte("16777216"),0600);err!=nil{t.Fatal(err)}
 row:=inspectPendingUpload(root,id,"owner-a","iso")
 if row==nil||row.State!="paused"||row.Offset==nil||*row.Offset!=transferChunkBytes{t.Fatalf("unexpected journal progress: %+v",row)}
 lock:=transferMutex(id);lock.Lock()
 busy:=inspectPendingUpload(root,id,"owner-a","iso")
 lock.Unlock()
 if busy==nil||busy.State!="busy"||busy.Offset!=nil{t.Fatalf("unexpected busy state: %+v",busy)}
 if err:=saveTransferReceipt(dir,transferReceipt{ID:id,Path:"/stored/image.iso",Checksum:strings.Repeat("a",64),Size:size});err!=nil{t.Fatal(err)}
 if row:=inspectPendingUpload(root,id,"owner-a","iso");row!=nil{t.Fatal("completed transfer appeared in pending list")}
}
