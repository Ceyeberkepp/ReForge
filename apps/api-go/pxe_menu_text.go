package main
import "strings"
// Menu labels are data, not executable iPXE commands. Strip shell metacharacters,
// control characters and interpolation syntax before rendering a single line.
func pxeMenuText(value string) string {
 var b strings.Builder
 for _,r:=range value {
  if r>='a'&&r<='z'||r>='A'&&r<='Z'||r>='0'&&r<='9'||strings.ContainsRune(" .,_-:/()+",r){b.WriteRune(r)}else{b.WriteByte(' ')}
  if b.Len()>=100{break}
 }
 return strings.TrimSpace(b.String())
}
