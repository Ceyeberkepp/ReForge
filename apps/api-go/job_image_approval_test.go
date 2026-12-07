package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJobImageApproval(t *testing.T) {
	image := GoldImage{ID:"image", ImagePath:"/content/gold/image-a.img", Checksum:strings.Repeat("a",64), ImageVersion:"1", OSName:"Windows 11", OSVersion:"24H2", Architecture:"x86_64", SysprepReady:true}
	job := DeploymentJob{ImageID:image.ID, ImageApproval:imageApproval(image)}
	if err := validateJobImageApproval(job,image); err != nil { t.Fatal(err) }
	cosmetic := image
	cosmetic.Name, cosmetic.Notes = "Renamed", "Updated notes"
	if err := validateJobImageApproval(job,cosmetic); err != nil { t.Fatal(err) }
	for name, edit := range map[string]func(*GoldImage){
		"replacement":func(i *GoldImage){ i.ImagePath += ".new" },
		"digest":func(i *GoldImage){ i.Checksum = strings.Repeat("b",64) },
		"version":func(i *GoldImage){ i.ImageVersion = "2" },
		"generalization":func(i *GoldImage){ i.SysprepReady = false },
		"os":func(i *GoldImage){ i.OSName = "Linux" },
		"os version":func(i *GoldImage){ i.OSVersion = "other" },
		"arch":func(i *GoldImage){ i.Architecture = "arm64" },
		"id":func(i *GoldImage){ i.ID = "other" },
	} {
		t.Run(name,func(t *testing.T){
			modified := image
			edit(&modified)
			if err := validateJobImageApproval(job,modified); err == nil { t.Fatal("changed image accepted") }
		})
	}
	job.ImageApproval = ""
	if err := validateJobImageApproval(job,image); err == nil { t.Fatal("legacy job accepted without approval") }
}

func TestQueueRequiresUploadedImage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root,"gold")
	if err := os.Mkdir(dir,0700); err != nil { t.Fatal(err) }
	image := GoldImage{ID:"id", ImagePath:filepath.Join(dir,"id-a.img"), Checksum:strings.Repeat("a",64), OSName:"Windows", SysprepReady:true}
	if err := validateQueueImage(root,image); err == nil { t.Fatal("missing file accepted") }
	if err := os.WriteFile(image.ImagePath,nil,0600); err != nil { t.Fatal(err) }
	if err := validateQueueImage(root,image); err == nil { t.Fatal("empty image accepted") }
	if err := os.WriteFile(image.ImagePath,[]byte("data"),0600); err != nil { t.Fatal(err) }
	if err := validateQueueImage(root,image); err != nil { t.Fatal(err) }
	image.SysprepReady = false
	if err := validateQueueImage(root,image); err == nil { t.Fatal("non-generalized Windows accepted") }
}
