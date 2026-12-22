package main

import (
 "os"
 "testing"

 "github.com/google/uuid"
 "gorm.io/driver/postgres"
 "gorm.io/gorm"
)

func TestISOMetadataReferencePostgres(t *testing.T){
 dsn:=os.Getenv("REFORGE_TEST_POSTGRES_DSN");if dsn==""{t.Skip("requires dedicated PostgreSQL test database")}
 db,err:=gorm.Open(postgres.Open(dsn),&gorm.Config{});if err!=nil{t.Fatal(err)}
 if err:=db.AutoMigrate(&ISOImage{});err!=nil{t.Fatal(err)}
 app:=&App{db:db}
 row:=ISOImage{ID:uuid.NewString(),Name:"iso-test-"+uuid.NewString(),SourcePath:"previous.iso",Checksum:"old-checksum",Enabled:false}
 if err:=db.Create(&row).Error;err!=nil{t.Fatal(err)}
 t.Cleanup(func(){if err:=db.Where("id = ?",row.ID).Delete(&ISOImage{}).Error;err!=nil{t.Error(err)}})
 stale:=row
 if err:=db.Model(&ISOImage{}).Where("id = ?",row.ID).Updates(map[string]any{"source_path":"new.iso","checksum":"new-checksum"}).Error;err!=nil{t.Fatal(err)}
 stale.Enabled=true
 if _,err:=app.saveISOMetadata(stale);err==nil{t.Fatal("stale metadata edit accepted")}
 var current ISOImage
 if err:=db.First(&current,"id = ?",row.ID).Error;err!=nil||current.SourcePath!="new.iso"||current.Enabled{t.Fatalf("stale edit changed current reference: %+v %v",current,err)}
 current.Enabled=true
 updated,err:=app.saveISOMetadata(current)
 if err!=nil||!updated.Enabled||updated.SourcePath!="new.iso"||updated.Checksum!="new-checksum"{t.Fatalf("valid metadata update failed: %+v %v",updated,err)}
 if _,err:=app.saveISOMetadata(updated);err!=nil{t.Fatalf("unchanged metadata should succeed: %v",err)}
 if err:=db.Delete(&current).Error;err!=nil{t.Fatal(err)}
 if _,err:=app.saveISOMetadata(current);err==nil{t.Fatal("deleted ISO resurrected")}
 var count int64
 if err:=db.Model(&ISOImage{}).Where("id = ?",row.ID).Count(&count).Error;err!=nil||count!=0{t.Fatalf("deleted row returned: %d %v",count,err)}
}
