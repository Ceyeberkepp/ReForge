//go:build !windows

package main

// Non-Windows hosts protect the configuration with private file permissions.
func protectConfig(input []byte) ([]byte, error) {
	return input, nil
}

func unprotectConfig(input []byte) ([]byte, error) {
	return input, nil
}
