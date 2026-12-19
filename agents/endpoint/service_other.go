//go:build !windows

package main

import "fmt"

func runService(path string)error{return fmt.Errorf("native Windows service mode is unavailable on this platform")}
