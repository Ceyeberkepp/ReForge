//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// DiskInventory is observational. Candidate does not authorize a disk write:
// the executor must still verify a signed host/disk grant and acquire the disk.
type DiskInventory struct {
	Name string `json:"name"`
	Path string `json:"path"`
	DeviceNumber string `json:"device_number"`
	Serial string `json:"serial,omitempty"`
	WWID string `json:"wwid,omitempty"`
	Model string `json:"model,omitempty"`
	Identity string `json:"identity,omitempty"`
	SizeBytes int64 `json:"size_bytes"`
	LogicalSectorBytes int64 `json:"logical_sector_bytes"`
	Partitions []string `json:"partitions"`
	Candidate bool `json:"candidate"`
	Blockers []string `json:"blockers"`
}

func readValue(path string) string {
	b,err:=os.ReadFile(path)
	if err!=nil{return ""}
	return strings.TrimSpace(string(b))
}

func firstValue(paths ...string) string {
	for _,path:=range paths{
		if v:=readValue(path);v!=""&&len(v)<=256&&v!="0"&&v!="unknown"{return v}
	}
	return ""
}

func validDeviceNumber(s string) bool {
	a,b,ok:=strings.Cut(s,":")
	if !ok{return false}
	_,e1:=strconv.ParseUint(a,10,32)
	_,e2:=strconv.ParseUint(b,10,32)
	return e1==nil&&e2==nil
}

func mountedDevices(r io.Reader) (map[string]bool,error) {
	busy:=map[string]bool{}
	scan:=bufio.NewScanner(r)
	scan.Buffer(make([]byte,4096),1<<20)
	for scan.Scan(){
		f:=strings.Fields(scan.Text())
		if len(f)<10||!validDeviceNumber(f[2]){return nil,fmt.Errorf("invalid kernel mount information")}
		busy[f[2]]=true
	}
	if err:=scan.Err();err!=nil{return nil,err}
	if len(busy)==0{return nil,fmt.Errorf("no mount information available")}
	return busy,nil
}

// Linux stat encodes a major/minor pair in the dev_t value.
func linuxDeviceNumber(dev uint64) string {
	major:=(dev>>8)&0xfff|(dev>>32)&0xfffff000
	minor:=dev&0xff|(dev>>12)&0xffffff00
	return fmt.Sprintf("%d:%d",major,minor)
}

func swapDeviceNumber(path string) (string,error) {
	info,err:=os.Stat(path)
	if err!=nil{return "",err}
	stat,ok:=info.Sys().(*syscall.Stat_t)
	if !ok{return "",fmt.Errorf("cannot identify swap device")}
	if info.Mode()&os.ModeDevice!=0 && info.Mode()&os.ModeCharDevice==0{
		return linuxDeviceNumber(uint64(stat.Rdev)),nil
	}
	if !info.Mode().IsRegular(){return "",fmt.Errorf("unknown swap backing type")}
	return linuxDeviceNumber(uint64(stat.Dev)),nil
}

func unescapeKernelPath(s string) string {
	return strings.NewReplacer(`\040`," ",`\011`,"\t",`\012`,"\n",`\134`,"\\").Replace(s)
}

func addSwapDevices(r io.Reader,busy map[string]bool,resolve func(string)(string,error)) error {
	scan:=bufio.NewScanner(r)
	scan.Buffer(make([]byte,4096),1<<20)
	if !scan.Scan()||!strings.HasPrefix(scan.Text(),"Filename"){return fmt.Errorf("invalid kernel swap information")}
	for scan.Scan(){
		f:=strings.Fields(scan.Text())
		if len(f)!=5{return fmt.Errorf("invalid swap entry")}
		id,err:=resolve(unescapeKernelPath(f[0]))
		if err!=nil||!validDeviceNumber(id){return fmt.Errorf("cannot identify active swap backing device")}
		busy[id]=true
	}
	return scan.Err()
}

func collectBusyDevices() (map[string]bool,error) {
	mounts,err:=os.Open("/proc/self/mountinfo")
	if err!=nil{return nil,err}
	defer mounts.Close()
	busy,err:=mountedDevices(mounts)
	if err!=nil{return nil,err}
	swaps,err:=os.Open("/proc/swaps")
	if err!=nil{return nil,err}
	defer swaps.Close()
	if err:=addSwapDevices(swaps,busy,swapDeviceNumber);err!=nil{return nil,err}
	return busy,nil
}

func hasPartition(path string) (bool,error) {
	_,err:=os.Stat(filepath.Join(path,"partition"))
	if err==nil{return true,nil}
	if os.IsNotExist(err){return false,nil}
	return false,err
}

func inspectDiskUsage(path string,busy map[string]bool,d *DiskInventory) {
	id:=readValue(filepath.Join(path,"dev"))
	if !validDeviceNumber(id){d.Blockers=append(d.Blockers,"unavailable device number: "+filepath.Base(path))
	}else if busy[id]{d.Blockers=append(d.Blockers,"mounted or active swap: "+filepath.Base(path))}
	holders,err:=os.ReadDir(filepath.Join(path,"holders"))
	if err!=nil{d.Blockers=append(d.Blockers,"cannot check device holders: "+filepath.Base(path))
	}else if len(holders)!=0{d.Blockers=append(d.Blockers,"device has active holders: "+filepath.Base(path))}
}

func inspectDisk(name,path string,busy map[string]bool) DiskInventory {
	d:=DiskInventory{Name:name,Path:filepath.Join("/dev",name),Partitions:[]string{},Blockers:[]string{}}
	d.DeviceNumber=readValue(filepath.Join(path,"dev"))
	d.Serial=firstValue(filepath.Join(path,"device","serial"),filepath.Join(path,"serial"))
	d.WWID=firstValue(filepath.Join(path,"wwid"),filepath.Join(path,"device","wwid"))
	d.Model=firstValue(filepath.Join(path,"device","model"),filepath.Join(path,"device","name"))
	if d.WWID!=""{d.Identity="wwid:"+d.WWID}else if d.Serial!=""{d.Identity="serial:"+d.Serial}
	if d.Identity==""{d.Blockers=append(d.Blockers,"stable hardware identity unavailable")}
	device,err:=os.Stat(filepath.Join(path,"device"))
	actual,linkErr:=filepath.EvalSymlinks(path)
	if err!=nil||!device.IsDir()||linkErr!=nil||strings.Contains(actual,"/devices/virtual/"){
		d.Blockers=append(d.Blockers,"not a confirmed physical disk")
	}
	if typ:=readValue(filepath.Join(path,"device","type"));typ!=""&&typ!="0"{d.Blockers=append(d.Blockers,"not a direct-access disk")}
	if readValue(filepath.Join(path,"removable"))!="0"{d.Blockers=append(d.Blockers,"removable or unknown media")}
	if readValue(filepath.Join(path,"ro"))!="0"{d.Blockers=append(d.Blockers,"read-only or unknown write status")}
	sectors,err:=strconv.ParseInt(readValue(filepath.Join(path,"size")),10,64)
	if err!=nil||sectors<=0||sectors>(1<<63-1)/512{d.Blockers=append(d.Blockers,"invalid disk capacity")
	}else{d.SizeBytes=sectors*512}
	logical,err:=strconv.ParseInt(readValue(filepath.Join(path,"queue","logical_block_size")),10,64)
	if err!=nil||logical<512||logical>65536||logical&(logical-1)!=0||d.SizeBytes%logical!=0{
		d.Blockers=append(d.Blockers,"unknown or invalid logical sector size")
	}else{d.LogicalSectorBytes=logical}
	inspectDiskUsage(path,busy,&d)
	children,err:=os.ReadDir(path)
	if err!=nil{d.Blockers=append(d.Blockers,"cannot enumerate partitions")
	}else{
		for _,entry:=range children{
			if !entry.IsDir(){continue}
			child:=filepath.Join(path,entry.Name())
			isPart,err:=hasPartition(child)
			if err!=nil{d.Blockers=append(d.Blockers,"cannot inspect partition: "+entry.Name());continue}
			if !isPart{continue}
			d.Partitions=append(d.Partitions,entry.Name())
			inspectDiskUsage(child,busy,&d)
		}
	}
	d.Candidate=len(d.Blockers)==0
	return d
}

func diskInventory(root string,busy map[string]bool) ([]DiskInventory,error) {
	entries,err:=os.ReadDir(root)
	if err!=nil{return nil,err}
	out:=[]DiskInventory{}
	identities:=map[string]int{}
	for _,entry:=range entries{
		path:=filepath.Join(root,entry.Name())
		isPart,err:=hasPartition(path)
		if err!=nil{return nil,err}
		if isPart{continue}
		d:=inspectDisk(entry.Name(),path,busy)
		if d.Identity!=""{identities[d.Identity]++}
		out=append(out,d)
	}
	for i:=range out{
		if out[i].Identity!=""&&identities[out[i].Identity]>1{
			out[i].Blockers=append(out[i].Blockers,"hardware identity is ambiguous")
			out[i].Candidate=false
		}
	}
	return out,nil
}

func printDiskInventory() error {
	busy,err:=collectBusyDevices()
	if err!=nil{return fmt.Errorf("cannot inspect live device usage: %w",err)}
	disks,err:=diskInventory("/sys/class/block",busy)
	if err!=nil{return err}
	encoder:=json.NewEncoder(os.Stdout)
	encoder.SetIndent("","  ")
	return encoder.Encode(disks)
}

func selectDiskCandidate(disks []DiskInventory,identity string,imageBytes int64) (DiskInventory,error) {
	if strings.TrimSpace(identity)==""||imageBytes<=0{return DiskInventory{},fmt.Errorf("explicit disk identity and image byte size required")}
	var match []DiskInventory
	for _,d:=range disks{if d.Identity==identity{match=append(match,d)}}
	if len(match)!=1{return DiskInventory{},fmt.Errorf("disk identity is absent or ambiguous")}
	d:=match[0]
	if !d.Candidate{return DiskInventory{},fmt.Errorf("disk is blocked: %s",strings.Join(d.Blockers,"; "))}
	if imageBytes>d.SizeBytes{return DiskInventory{},fmt.Errorf("image exceeds target disk capacity")}
	if d.LogicalSectorBytes<=0||imageBytes%d.LogicalSectorBytes!=0{return DiskInventory{},fmt.Errorf("image is not aligned to target logical sectors")}
	return d,nil
}

func preflightDisk(identity string,imageBytes int64) error {
	busy,err:=collectBusyDevices()
	if err!=nil{return err}
	disks,err:=diskInventory("/sys/class/block",busy)
	if err!=nil{return err}
	d,err:=selectDiskCandidate(disks,identity,imageBytes)
	if err!=nil{return err}
	// Explicitly report this as preliminary, never as a write authorization.
	return json.NewEncoder(os.Stdout).Encode(struct{
		Disk DiskInventory `json:"disk"`
		ImageBytes int64 `json:"image_bytes"`
		WriteAuthorized bool `json:"write_authorized"`
	}{d,imageBytes,false})
}
