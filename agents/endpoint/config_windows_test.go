//go:build windows

package main

import (
	"bytes"
	"testing"
)

func TestWindowsConfigurationProtection(t *testing.T) {
	plain := []byte(`{"server":"https://reforge.example","credential":"example-credential","host_id":"example-host"}`)
	encrypted, err := protectConfig(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, plain) || bytes.Contains(encrypted, []byte("example-credential")) {
		t.Fatal("credential remained readable in protected configuration")
	}
	decoded, err := unprotectConfig(encrypted)
	if err != nil || !bytes.Equal(decoded, plain) {
		t.Fatalf("protected configuration round trip failed: %v", err)
	}
	if _, err := unprotectConfig(plain); err == nil {
		t.Fatal("accepted legacy plaintext configuration")
	}
	if _, err := unprotectConfig(encrypted[:len(encrypted)/2]); err == nil {
		t.Fatal("accepted truncated protected configuration")
	}
}
