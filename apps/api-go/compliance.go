package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm/clause"
)

type ComplianceReview struct {
	ID string `gorm:"primaryKey;size:96" json:"id"`
	Status string `gorm:"size:24" json:"status"`
	Evidence string `gorm:"type:text" json:"evidence"`
	Reviewer string `gorm:"size:160" json:"reviewer"`
	UpdatedAt time.Time `json:"updated_at"`
}
type complianceControl struct {
	ID string `json:"id"`
	Title string `json:"title"`
	Guidance string `json:"guidance"`
	Mode string `json:"mode"`
}
type complianceProfile struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Scope string `json:"scope"`
	Source string `json:"source"`
	Controls []string `json:"controls"`
}
// Selected ReForge-relevant readiness checks, not exhaustive control catalogs.
var complianceControls = []complianceControl{
	{"secure-origin","HTTPS origin configuration","Configure the intended HTTPS origin; independently verify TLS and certificate trust.","automatic"},
	{"worker-auth","Worker credential configuration","Configure a worker token of at least 32 characters; verify random generation, rotation and storage separately.","automatic"},
	{"ldap-policy","Insecure directory transport policy","Keep insecure LDAP disabled; validate certificate and actual LDAP integration.","automatic"},
	{"audit-activity","Audit trail activity","Check whether audit events were recorded during the last 30 days; independently verify completeness and retention.","automatic"},
	{"image-integrity","Gold image metadata and availability","Review file presence and SHA-256 checksum syntax; this is not a rehash or malware scan.","automatic"},
	{"access-review","Access and least privilege review","Review named users, role assignments, privileged access, MFA and periodic offboarding.","manual"},
	{"risk","Risk assessment and scope","Document applicability, boundaries, assets, threats, risk owners and treatments.","manual"},
	{"retention","Data retention and disposal","Document approved retention, deletion, media sanitization and recovery exceptions.","manual"},
	{"encryption","Encryption and key management","Verify transport and at-rest encryption, key protection and applicable validated cryptographic modules.","manual"},
	{"backup","Backup and restore testing","Review protected backups, restore results, recovery objectives and continuity procedures.","manual"},
	{"incident","Incident response","Verify incident handling, escalation, exercises and applicable notification timeframes.","manual"},
	{"change","Change and vulnerability management","Document patching, secure releases, vulnerability remediation and approved imaging changes.","manual"},
	{"privacy","Privacy rights and data handling","Document purpose, lawful authority, data minimization, rights processes and notices where applicable.","manual"},
	{"vendors","Third-party and contract review","Review supplier agreements, data processing terms, BAAs or applicable outsourcing contracts.","manual"},
	{"physical","Physical and media protection","Review physical access, device custody, secure transfer and removable media controls.","manual"},
	{"authorization","Independent authorization or assessment","Record required assessor, authority approval, system security plan and remediation tracking.","manual"},
	{"training","Workforce training","Document workforce security and privacy training, accountability and applicable screening.","manual"},
	{"education","Student record access and disclosure","Review legitimate educational interest, authorized disclosure, parent/student rights and appropriate records.","manual"},
	{"children","Children's privacy and online safety","Assess applicability; review child data collection, consent and school internet safety requirements.","manual"},
	{"payment","Payment environment scope","Identify cardholder data boundaries, segmentation and controls; avoid storing payment data in images.","manual"},
	{"accessibility","Accessibility review","Document applicable accessibility testing and remediation against the required standard.","manual"},
	{"federal-data","Government data classification","Identify CUI, CJI, federal tax information or other restricted data and contract-specific obligations.","manual"},
	{"media-sanitization","Media sanitization evidence","Document media type, data sensitivity, approved sanitization technique, verification, disposition and chain of custody. Reimaging alone is not proof of sanitization.","manual"},
	{"tax-data","Federal tax information safeguards","Confirm applicable IRS safeguards, authorized data access, incident escalation and handling of tax information in media and backups.","manual"},
	{"state-cloud","State and local cloud assurance","Record the applicable jurisdiction and contract, exact cloud offering, scope of independent verification and monitoring obligations.","manual"},
	{"pupil-rights","Pupil rights and parental notices","Review applicability to protected student surveys, notices, consent and opt-out procedures; avoid collecting student survey data in imaging records.","manual"},
	{"consumer-rights","Consumer privacy requests","Review applicable state privacy rights, identity verification, deletion, opt-out and retention procedures.","manual"},
	{"critical-operations","Critical infrastructure resilience","Review network segmentation, MFA, incident readiness, asset inventory and operational recovery drills.","manual"},
}
var complianceProfiles = []complianceProfile{
	{"soc2","SOC 2","Service organization trust services readiness","https://www.aicpa-cima.com/resources/download/get-description-criteria-for-your-organizations-soc-2-r-report",[]string{"secure-origin","worker-auth","audit-activity","image-integrity","access-review","risk","backup","incident","change","vendors","privacy","retention","encryption"}},
	{"gdpr","GDPR","EU personal data processing","https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng/",[]string{"secure-origin","ldap-policy","access-review","risk","privacy","retention","encryption","backup","incident","vendors"}},
	{"hipaa","HIPAA / HITECH","US health information safeguards","https://www.hhs.gov/hipaa/for-professionals/security/laws-regulations/index.html",[]string{"secure-origin","ldap-policy","audit-activity","access-review","risk","encryption","backup","incident","vendors","physical","training"}},
	{"nist53","NIST SP 800-53 / FISMA","US federal security and privacy controls","https://csrc.nist.gov/pubs/sp/800/53/r5/upd1/final",[]string{"secure-origin","worker-auth","ldap-policy","audit-activity","image-integrity","access-review","risk","encryption","backup","incident","change","physical","authorization","training","federal-data"}},
	{"nist171","NIST SP 800-171","Protection of CUI in nonfederal systems","https://csrc.nist.gov/Pubs/sp/800/171/r3/final",[]string{"secure-origin","worker-auth","audit-activity","access-review","risk","encryption","change","incident","physical","training","federal-data"}},
	{"cmmc","CMMC","US defense contractor assessment readiness; verify contract requirements","https://dodcio.defense.gov/CMMC/",[]string{"worker-auth","audit-activity","access-review","risk","encryption","change","incident","authorization","federal-data"}},
	{"fedramp","FedRAMP","US federal cloud offering assessment readiness","https://www.fedramp.gov/2026/providers/rev5/controls/assessment-authorization-and-monitoring/",[]string{"secure-origin","worker-auth","audit-activity","access-review","risk","encryption","backup","incident","change","authorization","vendors","federal-data"}},
	{"cjis","CJIS","US criminal justice information security","https://www.fbi.gov/services/cjis",[]string{"secure-origin","audit-activity","access-review","encryption","incident","physical","training","federal-data","authorization"}},
	{"ferpa","FERPA","US education record privacy","https://studentprivacy.ed.gov/frequently-asked-questions",[]string{"access-review","education","privacy","retention","vendors","incident"}},
	{"coppa","COPPA","Children's online privacy where applicable","https://www.ftc.gov/legal-library/browse/rules/childrens-online-privacy-protection-rule-coppa",[]string{"children","privacy","retention","vendors","access-review"}},
	{"cipa","CIPA","School/library internet safety where applicable","https://www.fcc.gov/consumers/guides/childrens-internet-protection-act",[]string{"children","training","risk","authorization"}},
	{"iso27001","ISO/IEC 27001","Information security management system readiness","https://www.iso.org/standard/27001",[]string{"risk","access-review","audit-activity","encryption","backup","incident","change","vendors","physical","training","authorization"}},
	{"pci","PCI DSS","Cardholder data environment readiness","https://www.pcisecuritystandards.org/",[]string{"payment","secure-origin","audit-activity","access-review","encryption","change","incident","physical","authorization"}},
	{"glba","GLBA Safeguards Rule","Financial institutions and applicable education financial aid data","https://www.ftc.gov/business-guidance/resources/ftc-safeguards-rule-what-your-business-needs-know",[]string{"risk","access-review","encryption","incident","vendors","training","change"}},
	{"section508","Section 508","US federal ICT accessibility readiness","https://www.section508.gov/",[]string{"accessibility","authorization","risk"}},
	{"fips","FIPS 140-3","Validated cryptographic module review","https://csrc.nist.gov/pubs/fips/140-3/final",[]string{"encryption","authorization","federal-data"}},
	{"nistcsf","NIST CSF","Cybersecurity risk management","https://www.nist.gov/cyberframework",[]string{"risk","access-review","audit-activity","change","incident","backup","vendors"}},
	{"nist88","NIST SP 800-88","Media sanitization and endpoint disposal readiness","https://csrc.nist.gov/pubs/sp/800/88/r2/final",[]string{"media-sanitization","physical","retention","access-review","audit-activity"}},
	{"irs1075","IRS Publication 1075","Federal tax information safeguards for agencies","https://www.irs.gov/privacy-disclosure/encryption-requirements-of-publication-1075",[]string{"tax-data","federal-data","access-review","encryption","audit-activity","incident","physical","media-sanitization","authorization"}},
	{"govramp","GovRAMP","State, local and education cloud assurance readiness","https://govramp.org/government-cloud-security",[]string{"state-cloud","risk","access-review","audit-activity","encryption","incident","backup","change","authorization","vendors"}},
	{"ppra","PPRA","Student and parental rights in applicable education programs","https://studentprivacy.ed.gov/topic/protection-pupil-rights-amendment-ppra",[]string{"pupil-rights","privacy","education","retention","training"}},
	{"ccpa","CCPA / CPRA","California consumer privacy law where applicable","https://www.cppa.ca.gov/regulations/consumer_privacy_act.html",[]string{"consumer-rights","privacy","risk","retention","vendors","access-review","authorization"}},
	{"cisa-cpg","CISA Cybersecurity Performance Goals","Voluntary critical infrastructure cybersecurity readiness","https://www.cisa.gov/cross-sector-cybersecurity-performance-goals",[]string{"critical-operations","worker-auth","secure-origin","access-review","backup","incident","change","training"}},
}
type liveComplianceCheck struct {
	Status string `json:"status"`
	Evidence string `json:"evidence"`
}
func checkResult(ok bool, good,bad string) liveComplianceCheck {
	if ok { return liveComplianceCheck{"pass",good} }
	return liveComplianceCheck{"gap",bad}
}
func (a *App) complianceReport(w http.ResponseWriter,r *http.Request) {
	now:=time.Now().UTC()
	origin,err:=url.Parse(a.cfg.AllowedOrigin)
	checks:=map[string]liveComplianceCheck{
		"secure-origin":checkResult(err==nil && origin.Scheme=="https" && origin.Host!="","HTTPS origin configured; actual TLS not verified","Allowed origin is not HTTPS"),
		"worker-auth":checkResult(len(a.cfg.WorkerToken)>=32,"Token meets configured length check; entropy not assessed","Worker token missing or shorter than 32 characters"),
		"ldap-policy":checkResult(!a.cfg.AllowInsecureLDAP,"Insecure LDAP is disabled in configuration","Insecure LDAP is permitted"),
	}
	var count int64
	if err:=a.db.Model(&AuditEvent{}).Where("at >= ?",now.Add(-30*24*time.Hour)).Count(&count).Error;err!=nil {
		checks["audit-activity"]=liveComplianceCheck{"unknown","Audit query failed"}
	} else { checks["audit-activity"]=checkResult(count>0,fmt.Sprintf("%d audit events in the last 30 days",count),"No events found in the last 30 days") }
	var images []GoldImage
	if err:=a.db.Select("id","image_path","checksum").Find(&images).Error;err!=nil {
		checks["image-integrity"]=liveComplianceCheck{"unknown","Image catalog query failed"}
	} else if len(images)==0 { checks["image-integrity"]=liveComplianceCheck{"unknown","No gold images to assess"} } else {
		bad:=0
		for _,i:=range images {
			if contentFileState(i.ImagePath)!="stored" || len(i.Checksum)!=64 || strings.IndexFunc(strings.ToLower(i.Checksum),func(r rune)bool{return !strings.ContainsRune("0123456789abcdef",r)})>=0 {bad++}
		}
		checks["image-integrity"]=checkResult(bad==0,fmt.Sprintf("%d images have a stored file and checksum metadata",len(images)),fmt.Sprintf("%d of %d images missing files or valid checksum metadata",bad,len(images)))
	}
	var reviews []ComplianceReview
	if err:=a.db.Order("id").Find(&reviews).Error;err!=nil {writeJSON(w,503,map[string]string{"detail":"compliance reviews unavailable"});return}
	if reviews==nil {reviews=[]ComplianceReview{}}
	writeJSON(w,200,map[string]any{"profiles":complianceProfiles,"controls":complianceControls,"checks":checks,"reviews":reviews,"checked_at":now,"disclaimer":"Selected readiness checks only; not certification, authorization, legal advice or exhaustive compliance."})
}
func validComplianceReview(id,status,evidence string) bool {
	if len(evidence)>4000 || strings.TrimSpace(evidence)=="" {return false}
	if status!="reviewed"&&status!="gap"&&status!="not_applicable" {return false}
	// Scope manual attestations to a specific profile and control.
	for _,p:=range complianceProfiles {for _,c:=range p.Controls {if id==p.ID+":"+c {
		for _,control:=range complianceControls {if control.ID==c {return control.Mode=="manual"}}
	}}}
	return false
}
func (a *App) saveComplianceReview(w http.ResponseWriter,r *http.Request) {
	id:=chi.URLParam(r,"id")
	var input struct {Status string `json:"status"`;Evidence string `json:"evidence"`}
	d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,16384))
	d.DisallowUnknownFields()
	if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF||!validComplianceReview(id,input.Status,input.Evidence) {
		writeJSON(w,400,map[string]string{"detail":"valid manual control, review status and evidence reference required"});return
	}
	u:=a.currentUser(r)
	if u==nil {writeJSON(w,403,map[string]string{"detail":"permission denied"});return}
	row:=ComplianceReview{ID:id,Status:input.Status,Evidence:strings.TrimSpace(input.Evidence),Reviewer:u.Username,UpdatedAt:time.Now().UTC()}
	if err:=a.db.Clauses(clause.OnConflict{Columns:[]clause.Column{{Name:"id"}},DoUpdates:clause.AssignmentColumns([]string{"status","evidence","reviewer","updated_at"})}).Create(&row).Error;err!=nil {writeJSON(w,503,map[string]string{"detail":"could not save review"});return}
	a.audit(r,"review","compliance",id,true,input.Status)
	writeJSON(w,200,row)
}
