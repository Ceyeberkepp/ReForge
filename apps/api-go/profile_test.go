package main
import "testing"
func TestProfileFields(t *testing.T){
 for _,v:=range []struct{name,email string;ok bool}{{"User","user@example.com",true},{"","",true},{"User","Name <user@example.com>",false},{"User\nName","",false},{"User","invalid",false}}{
 if validProfileFields(v.name,v.email)!=v.ok{t.Errorf("unexpected validation for %q",v.email)}
 }
}
