package main
import("testing";"strings")
func TestPXEMenuText(t *testing.T){
 if got:=pxeMenuText("Windows 11 - Enterprise");got!="Windows 11 - Enterprise"{t.Fatal(got)}
 if got:=pxeMenuText("Name\nchain http://host; ${secret} && exit");strings.ContainsAny(got,"\n\r;$&{}"){t.Fatal("unsafe label",got)}
 if len(pxeMenuText(strings.Repeat("x",200)))>100{t.Fatal("label too long")}
}
