package main
import("testing";"strings")
func TestAgentTokenAndInventory(t *testing.T){
 if !validAgentToken(strings.Repeat("a",43))||validAgentToken(strings.Repeat(";",43))||validAgentToken("short"){t.Fatal("token validation")}
 v:=endpointInventory{OS:"windows",Architecture:"amd64",Hostname:"PC-01",CPUCount:8,Version:"0.1.0"}
 if !validEndpointInventory(v){t.Fatal("valid inventory rejected")};v.Hostname="bad\nname";if validEndpointInventory(v){t.Fatal("invalid inventory accepted")}
}
