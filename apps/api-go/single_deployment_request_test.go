package main

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestDecodeSingleDeploymentLimits(t *testing.T){
 for _,body:=range []string{
  `{}`,`{"host_id":" ","image_id":"image"}`,`{"host_id":"host","image_id":" image"}`,
  `{"host_id":"`+strings.Repeat("x",81)+`","image_id":"image"}`,
  `{"host_id":"host","image_id":"`+strings.Repeat("x",81)+`"}`,
  `{"host_id":"host","image_id":"image"} {}`,
  `{"host_id":"host","image_id":"image","optional_software":["`+strings.Repeat("x",65536)+`"]}`,
 }{
  r:=httptest.NewRequest(http.MethodPost,"/api/deployments",strings.NewReader(body))
  w:=httptest.NewRecorder()
  if _,ok:=decodeSingleDeployment(w,r);ok||w.Code!=400{t.Fatalf("accepted invalid request of %d bytes: %d",len(body),w.Code)}
 }
 r:=httptest.NewRequest(http.MethodPost,"/api/deployments",strings.NewReader(`{"host_id":"host","image_id":"image","optional_software":["package"]}`))
 w:=httptest.NewRecorder()
 input,ok:=decodeSingleDeployment(w,r)
 if !ok||input.HostID!="host"||input.ImageID!="image"||len(input.OptionalSoftware)!=1{t.Fatalf("valid request rejected: %+v %s",input,w.Body)}
}
