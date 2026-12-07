//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureDisk(t *testing.T,root,name,serial,dev string) string {
	t.Helper()
	path:=filepath.Join(root,name)
	for _,dir:=range []string{"device","queue","holders"}{
		if err:=os.MkdirAll(filepath.Join(path,dir),0700);err!=nil{t.Fatal(err)}
	}
	for key,value:=range map[string]string{
		"dev":dev,"device/serial":serial,"device/model":"Lab disk","device/type":"0",
		"size":"2048","queue/logical_block_size":"512","ro":"0","removable":"0",
	}{
		if err:=os.WriteFile(filepath.Join(path,key),[]byte(value),0600);err!=nil{t.Fatal(err)}
	}
	return path
}

func TestDiskInventoryMountsAndHolders(t *testing.T){
	root:=t.TempDir()
	p:=fixtureDisk(t,root,"sda","serial-a","8:0")
	fixtureDisk(t,root,"sdb","serial-b","8:16")
	part:=filepath.Join(p,"sda1")
	if err:=os.MkdirAll(filepath.Join(part,"holders"),0700);err!=nil{t.Fatal(err)}
	for key,value:=range map[string]string{"dev":"8:1","partition":"1"}{
		if err:=os.WriteFile(filepath.Join(part,key),[]byte(value),0600);err!=nil{t.Fatal(err)}
	}
	if err:=os.Symlink(part,filepath.Join(root,"sda1"));err!=nil{t.Fatal(err)}
	disks,err:=diskInventory(root,map[string]bool{"8:1":true})
	if err!=nil{t.Fatal(err)}
	if len(disks)!=2||disks[0].Candidate||!disks[1].Candidate{t.Fatalf("unexpected candidates: %+v",disks)}
	if len(disks[0].Partitions)!=1||disks[0].Partitions[0]!="sda1"{t.Fatal("partition discovery failed")}
	if disks[0].SizeBytes!=1048576{t.Fatal("incorrect kernel-sector conversion")}
	if err:=os.Mkdir(filepath.Join(part,"holders","dm-0"),0700);err!=nil{t.Fatal(err)}
	disks,err=diskInventory(root,map[string]bool{})
	if err!=nil||disks[0].Candidate||!strings.Contains(strings.Join(disks[0].Blockers," "),"holders"){t.Fatalf("active holder accepted: %+v %v",disks,err)}
}

func TestDiskInventoryAmbiguityAndMedia(t *testing.T){
	root:=t.TempDir()
	fixtureDisk(t,root,"sda","duplicate","8:0")
	p:=fixtureDisk(t,root,"sdb","duplicate","8:16")
	if err:=os.WriteFile(filepath.Join(p,"removable"),[]byte("1"),0600);err!=nil{t.Fatal(err)}
	fixtureDisk(t,root,"sdc","","8:32")
	disks,err:=diskInventory(root,map[string]bool{})
	if err!=nil{t.Fatal(err)}
	for _,d:=range disks{if d.Candidate{t.Fatalf("unsafe candidate: %+v",d)}}
	if !strings.Contains(strings.Join(disks[0].Blockers," "),"ambiguous"){t.Fatal("duplicate identity not detected")}
}

func TestDiskPreflightRequiresExplicitMatchingCapacity(t *testing.T){
	d:=DiskInventory{Identity:"serial:lab",Candidate:true,SizeBytes:4096,LogicalSectorBytes:512}
	for _,tc:=range []struct{id string;n int64;want bool}{
		{"serial:lab",4096,true},{"serial:lab",512,true},{"serial:lab",4097,false},
		{"serial:lab",513,false},{"",512,false},{"serial:other",512,false},{"serial:lab",0,false},
	}{
		_,err:=selectDiskCandidate([]DiskInventory{d},tc.id,tc.n)
		if (err==nil)!=tc.want{t.Fatalf("%+v: %v",tc,err)}
	}
	if _,err:=selectDiskCandidate([]DiskInventory{d,d},d.Identity,512);err==nil{t.Fatal("duplicate selection accepted")}
	d.Candidate=false
	if _,err:=selectDiskCandidate([]DiskInventory{d},d.Identity,512);err==nil{t.Fatal("blocked disk accepted")}
}

func TestKernelMountAndSwapParsing(t *testing.T){
	busy,err:=mountedDevices(strings.NewReader("29 23 8:1 / / rw - ext4 /dev/sda1 rw\n"))
	if err!=nil||!busy["8:1"]{t.Fatal(busy,err)}
	err=addSwapDevices(strings.NewReader("Filename Type Size Used Priority\n/swap\\040file file 1024 0 -2\n"),busy,func(path string)(string,error){
		if path!="/swap file"{return "",fmt.Errorf("unexpected path %s",path)}
		return "8:16",nil
	})
	if err!=nil||!busy["8:16"]{t.Fatal(busy,err)}
	if err:=addSwapDevices(strings.NewReader("Filename Type Size Used Priority\n/dev/missing partition 1 1 1\n"),busy,func(string)(string,error){return "",os.ErrNotExist});err==nil{t.Fatal("unknown swap accepted")}
	if _,err:=mountedDevices(strings.NewReader("malformed"));err==nil{t.Fatal("invalid mount information accepted")}
	if linuxDeviceNumber(0x801)!="8:1"{t.Fatal("invalid dev_t decoding")}
}
