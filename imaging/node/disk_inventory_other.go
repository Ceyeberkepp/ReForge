//go:build !linux

package main

import "errors"

func printDiskInventory() error {
	return errors.New("physical disk inventory requires Linux")
}

func preflightDisk(string,int64) error { return errors.New("physical disk preflight requires Linux") }
