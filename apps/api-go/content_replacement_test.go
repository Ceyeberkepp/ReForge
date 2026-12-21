package main

import (
 "strings"
 "testing"

 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

func TestReplacementUpdatePreservesMetadataAndClearsAttestation(t *testing.T){
 for _,tc:=range []struct{kind,column string;count int}{
  {"gold","image_path",3},{"iso","source_path",2},{"driver","package_path",2},{"software","installer_path",1},
 }{
  model,column,values,err:=replacementUpdate(tc.kind,"new-file","new-checksum")
  if err!=nil||model==nil||column!=tc.column||len(values)!=tc.count||values[column]!="new-file"{t.Fatalf("invalid replacement update for %s: %v %v",tc.kind,values,err)}
  if tc.kind!="software"&&values["checksum"]!="new-checksum"{t.Fatal("missing checksum")}
  if tc.kind=="gold"&&values["sysprep_ready"]!=false{t.Fatal("replacement retained old generalization approval")}
  if _,ok:=values["name"];ok{t.Fatal("replacement changed unrelated metadata")}
 }
 if _,_,_,err:=replacementUpdate("unknown","x","y");err==nil{t.Fatal("accepted invalid replacement kind")}
}

func TestReplacementQueryGuardsOriginalReference(t *testing.T){
 db,err:=gorm.Open(postgres.Open("host=127.0.0.1 user=unused dbname=unused sslmode=disable"),&gorm.Config{DryRun:true,DisableAutomaticPing:true,SkipDefaultTransaction:true})
 if err!=nil{t.Fatal(err)}
 app:=&App{db:db}
 for _,tc:=range []struct{kind,column string}{
  {"gold","image_path"},{"iso","source_path"},{"driver","package_path"},{"software","installer_path"},
 }{
  t.Run(tc.kind,func(t *testing.T){
   result,err:=app.updateReplacement(tc.kind,"catalog-id","old-path","old-digest","new-path","new-digest")
   if err!=nil{t.Fatal(err)}
   if result.Error!=nil{t.Fatal(result.Error)}
   sql:=result.Statement.SQL.String()
   if !strings.HasPrefix(sql,"UPDATE ")||!(strings.Contains(sql,"WHERE id = ")||strings.Contains(sql,"WHERE (id = "))||!strings.Contains(sql,"COALESCE("+tc.column+", '') = "){
    t.Fatalf("missing conditional update: %s",sql)
   }
   if strings.Contains(sql,"COALESCE(checksum, '') = ")!=(tc.kind!="software"){
    t.Fatalf("unexpected checksum guard: %s",sql)
   }
   vars:=result.Statement.Vars
   want:=[]string{"catalog-id","old-path"}
   if tc.kind!="software"{want=append(want,"old-digest")}
   if len(vars)<len(want){t.Fatalf("missing predicate values: %v",vars)}
   for i,value:=range want{
    if vars[len(vars)-len(want)+i]!=value{t.Fatalf("unexpected predicate values: %v",vars)}
   }
   if strings.Contains(sql,`"name"=`)||strings.Contains(sql,`"created_at"=`){t.Fatalf("unrelated metadata updated: %s",sql)}
  })
 }
}
