package main

import (
 "io"
 "os"
)

// sparseOutput preserves logical zero bytes while avoiding physical writes for
// zero-filled extents. This is used only with newly created regular files.
type sparseOutput struct { file *os.File }

func (w sparseOutput) Write(p []byte) (int, error) {
 for _, b := range p {
  if b != 0 { return w.file.Write(p) }
 }
 if len(p) == 0 { return 0, nil }
 if _, err := w.file.Seek(int64(len(p)), io.SeekCurrent); err != nil {
  // Some filesystems do not support sparse seeks: write the bytes normally.
  return w.file.Write(p)
 }
 return len(p), nil
}
