package main

import (
 "strings"
 "testing"

 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

func TestDriverAndSoftwareMetadataReferenceGuards(t *testing.T){
 db,err:=gorm.Open(postgres.Open("host=127.0.0.1 user=unused dbname=unused sslmode=disable"),&gorm.Config{DryRun:true,DisableAutomaticPing:true,SkipDefaultTransaction:true})
 if err!=nil{t.Fatal(err)}
 app:=&App{db:db}
 for _,tc:=range []struct{result *gorm.DB;column string;checksum bool}{
  {app.updateDriverMetadata(DriverPack{ID:"driver",PackagePath:"old-path",Checksum:"old-digest"}),"package_path",true},
  {app.updateSoftwareMetadata(SoftwarePackage{ID:"software",InstallerPath:"old-path"}),"installer_path",false},
 }{
  if tc.result.Error!=nil{t.Fatal(tc.result.Error)}
  sql:=tc.result.Statement.SQL.String()
  set,where,ok:=strings.Cut(sql," WHERE ")
  if !ok||!strings.HasPrefix(set,"UPDATE ")||!strings.Contains(where,"COALESCE("+tc.column+", '') = ")||
   strings.Contains(set,"\""+tc.column+"\"=")||strings.Contains(set,`"checksum"=`)||strings.Contains(set,`"created_at"=`){
   t.Fatalf("unsafe metadata update: %s",sql)
  }
  if strings.Contains(where,"COALESCE(checksum, '') = ")!=tc.checksum{t.Fatalf("unexpected checksum guard: %s",sql)}
 }
}
