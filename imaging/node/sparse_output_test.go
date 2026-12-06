package main

import (
 "bytes"
 "os"
 "path/filepath"
 "testing"
)

func TestSparseCaptureRestorePreservesZeroExtents(t *testing.T) {
 dir := t.TempDir()
 src, image, dst := filepath.Join(dir,"source"),filepath.Join(dir,"image"),filepath.Join(dir,"restored")
 original := make([]byte, 5<<20)
 copy(original[1<<20:], []byte("data after leading zeros"))
 copy(original[3<<20:], []byte("data before trailing zeros"))
 if err := os.WriteFile(src,original,0600); err != nil { t.Fatal(err) }
 if err := capture(src,image); err != nil { t.Fatal(err) }
 m,err := verify(image)
 if err != nil || m.Size != int64(len(original)) { t.Fatalf("invalid logical size: %v %v",m,err) }
 if err := restore(image,dst); err != nil { t.Fatal(err) }
 got,err := os.ReadFile(dst)
 if err != nil || !bytes.Equal(got,original) { t.Fatal("sparse restore differs from source") }
}

func TestSparseAllZeroImage(t *testing.T) {
 dir := t.TempDir()
 src, image := filepath.Join(dir,"source"),filepath.Join(dir,"image")
 original := make([]byte, (1<<20)+17)
 if err := os.WriteFile(src,original,0600); err != nil { t.Fatal(err) }
 if err := capture(src,image); err != nil { t.Fatal(err) }
 got,err := os.ReadFile(image)
 if err != nil || !bytes.Equal(got,original) { t.Fatal("all-zero image was truncated or corrupted") }
}
