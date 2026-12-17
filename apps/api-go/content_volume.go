package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Used by a one-shot container before the unprivileged API starts.
// Adjust only known directories, never recursively change uploaded files.
func initializeContentVolume(root string) error {
	for _,name:=range []string{"","gold","iso","driver","drivers","software"}{
		path:=filepath.Join(root,name)
		if err:=os.MkdirAll(path,0750);err!=nil{return err}
		info,err:=os.Lstat(path)
		if err!=nil{return err}
		if !info.IsDir()||info.Mode()&os.ModeSymlink!=0{return fmt.Errorf("content directory is not a real directory: %s",path)}
	}
	for _,name:=range []string{"","gold","iso","driver","drivers","software"}{
		path:=filepath.Join(root,name)
		if err:=os.Chown(path,65532,65532);err!=nil{return err}
		if err:=os.Chmod(path,0750);err!=nil{return err}
	}
	return nil
}
