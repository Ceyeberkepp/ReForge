package main

import (
 "errors"
 "reflect"
 "testing"
)

func TestDeploymentSoftwareResolution(t *testing.T) {
 dep := &Department{RequiredSoftware: list([]string{"required", "second"}), OptionalSoftware: list([]string{"optional","required"})}
 lookup := func(id string) (SoftwarePackage, error) {
  order := map[string]int{"required":20,"second":10,"optional":10}
  n, ok := order[id]
  if !ok { return SoftwarePackage{}, errors.New("missing") }
  return SoftwarePackage{ID:id,InstallOrder:n},nil
 }
 got, err := resolveDeploymentSoftware(dep, []string{"optional","required","optional"},lookup)
 if err != nil { t.Fatal(err) }
 ids := []string{}
 for _, p := range got { ids=append(ids,p.ID) }
 if !reflect.DeepEqual(ids, []string{"optional","second","required"}) { t.Fatalf("unexpected ordering: %v",ids) }
 for _, tc := range []struct{name string; profile *Department; selected []string}{
  {"unapproved",dep,[]string{"other"}},
  {"without profile",nil,[]string{"optional"}},
  {"missing required",&Department{RequiredSoftware:list([]string{"missing"})},nil},
  {"missing optional",&Department{OptionalSoftware:list([]string{"missing"})},[]string{"missing"}},
  {"invalid required",&Department{RequiredSoftware:list([]string{""})},nil},
 } {
  t.Run(tc.name,func(t *testing.T){
   if got,err:=resolveDeploymentSoftware(tc.profile,tc.selected,lookup);err==nil||got!=nil {t.Fatalf("expected fail-closed, got %v, %v",got,err)}
  })
 }
 if got,err:=resolveDeploymentSoftware(nil,nil,lookup);err!=nil||len(got)!=0 {t.Fatalf("unprofiled deployment without software: %v, %v",got,err)}
}
