package main

import (
 "strings"
 "testing"

 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

func TestGoldMetadataAttestationGuardsFileReference(t *testing.T){
 db,err:=gorm.Open(postgres.Open("host=127.0.0.1 user=unused dbname=unused sslmode=disable"),&gorm.Config{DryRun:true,DisableAutomaticPing:true,SkipDefaultTransaction:true})
 if err!=nil{t.Fatal(err)}
 app:=&App{db:db}
 row:=GoldImage{ID:"image",ImagePath:"old-path",Checksum:"old-sum",SysprepReady:true}
 result:=app.updateGoldMetadata(row)
 if result.Error!=nil{t.Fatal(result.Error)}
 sql:=result.Statement.SQL.String()
 set,where,ok:=strings.Cut(sql," WHERE ")
 if !ok||!strings.Contains(where,"COALESCE(image_path, '') = ")||!strings.Contains(where,"COALESCE(checksum, '') = ")||
  strings.Contains(set,`"image_path"=`)||strings.Contains(set,`"checksum"=`)||!strings.Contains(set,`"sysprep_ready"=`){
  t.Fatalf("attestation update lacks reference guard: %s",sql)
 }
 vars:=result.Statement.Vars
 if len(vars)<3||vars[len(vars)-3]!="image"||vars[len(vars)-2]!="old-path"||vars[len(vars)-1]!="old-sum"{t.Fatalf("wrong guard values: %v",vars)}
 if !sameGoldMetadata(row,row){t.Fatal("identical metadata rejected")}
 row2:=row;row2.SysprepReady=false
 if sameGoldMetadata(row,row2){t.Fatal("different attestation accepted as a no-op")}
}
