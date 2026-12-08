package main
import "testing"
func TestComplianceCatalog(t *testing.T) {
	controls:=map[string]bool{}
	for _,c:=range complianceControls {if controls[c.ID] {t.Fatal("duplicate",c.ID)};controls[c.ID]=true}
	profiles:=map[string]bool{}
	for _,p:=range complianceProfiles {if profiles[p.ID]||len(p.Controls)==0 {t.Fatal(p.ID)};profiles[p.ID]=true;for _,c:=range p.Controls {if !controls[c] {t.Fatal(p.ID,c)}}}
	if !validComplianceReview("gdpr:privacy","reviewed","policy reference") || validComplianceReview("gdpr:secure-origin","reviewed","manual override") || validComplianceReview("gdpr:education","reviewed","outside scope") || validComplianceReview("gdpr:privacy","reviewed","") {t.Fatal("review validation")}
	for _,id:=range []string{"nist88:media-sanitization","irs1075:tax-data","govramp:state-cloud","ppra:pupil-rights","ccpa:consumer-rights","cisa-cpg:critical-operations"} {if !validComplianceReview(id,"gap","evidence reference") {t.Fatal(id)}}
	if checkResult(false,"good","bad").Status!="gap" {t.Fatal("check result")}
}
