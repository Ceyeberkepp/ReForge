//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

// DPAPI protects the entire configuration under the Windows account that
// performs enrollment. Run the agent under that same account.
type dataBlob struct {
	size uint32
	data *byte
}

var (
	crypt32 = syscall.NewLazyDLL("crypt32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	cryptProtectData = crypt32.NewProc("CryptProtectData")
	cryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	localFree = kernel32.NewProc("LocalFree")
)

func dpapiConfig(input []byte, protect bool) ([]byte, error) {
	if len(input) == 0 || len(input) > 8192 {
		return nil, fmt.Errorf("invalid agent configuration size")
	}
	in := dataBlob{size: uint32(len(input)), data: &input[0]}
	var out dataBlob
	// CRYPTPROTECT_UI_FORBIDDEN: service/CLI operations must never prompt.
	const flags = 1
	proc := cryptUnprotectData
	if protect {
		proc = cryptProtectData
	}
	ok, _, _ := proc.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, flags,
		uintptr(unsafe.Pointer(&out)),
	)
	if out.data != nil {
		defer localFree.Call(uintptr(unsafe.Pointer(out.data)))
	}
	if ok == 0 || out.data == nil || out.size == 0 || out.size > 8192 {
		return nil, fmt.Errorf("Windows agent configuration protection failed")
	}
	return append([]byte(nil), unsafe.Slice(out.data, int(out.size))...), nil
}

func protectConfig(input []byte) ([]byte, error) {
	return dpapiConfig(input, true)
}

func unprotectConfig(input []byte) ([]byte, error) {
	return dpapiConfig(input, false)
}
