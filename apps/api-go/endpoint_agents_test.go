package main
import("testing";"strings";"net/http/httptest")
func TestAgentTokenAndInventory(t *testing.T){
 if !validAgentToken(strings.Repeat("a",43))||validAgentToken(strings.Repeat(";",43))||validAgentToken("short"){t.Fatal("token validation")}
 v:=endpointInventory{OS:"windows",Architecture:"amd64",Hostname:"PC-01",CPUCount:8,Version:"0.1.0"}
 if !validEndpointInventory(v){t.Fatal("valid inventory rejected")};v.Hostname="bad\nname";if validEndpointInventory(v){t.Fatal("invalid inventory accepted")}
}

func TestAgentHTTPSProxyTrust(t *testing.T){
 t.Setenv("REFORGE_AGENT_TRUSTED_PROXY_IPS","192.0.2.10, 2001:db8::10")
 for _,tc:=range []struct{peer,proto string;want bool}{
  {"192.0.2.10:4444","https",true},
  {"[2001:db8::10]:4444","https",true},
  {"192.0.2.11:4444","https",false},
  {"192.0.2.10:4444","http",false},
  {"192.0.2.10:4444","https,http",false},
  {"bad-peer","https",false},
 }{
  r:=httptest.NewRequest("POST","http://api/agents/enroll",nil)
  r.RemoteAddr=tc.peer;r.Header.Set("X-Forwarded-Proto",tc.proto)
  if agentHTTPS(r)!=tc.want{t.Errorf("peer %s proto %s: want %v",tc.peer,tc.proto,tc.want)}
 }
 r:=httptest.NewRequest("POST","http://api/agents/enroll",nil)
 r.RemoteAddr="192.0.2.10:4444";r.Header.Add("X-Forwarded-Proto","https");r.Header.Add("X-Forwarded-Proto","http")
 if agentHTTPS(r){t.Fatal("accepted ambiguous forwarded protocol")}
 t.Setenv("REFORGE_AGENT_TRUSTED_PROXY_IPS","")
 r.Header.Set("X-Forwarded-Proto","https")
 if agentHTTPS(r){t.Fatal("accepted forwarded protocol without explicit trust")}
 if !agentHTTPS(httptest.NewRequest("POST","https://api/agents/enroll",nil)){t.Fatal("rejected direct TLS")}
}
