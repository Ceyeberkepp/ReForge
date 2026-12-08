# ReForge compliance readiness and permissions

## Scope

The Compliance Center provides selected readiness checks for 23 profiles including SOC 2, GDPR, HIPAA/HITECH, NIST SP 800-53/FISMA, SP 800-171, CMMC, FedRAMP, CJIS, FERPA, COPPA, CIPA, ISO/IEC 27001, PCI DSS, GLBA, Section 508, FIPS 140-3, NIST CSF, NIST SP 800-88, IRS Publication 1075, GovRAMP, PPRA, CCPA/CPRA and CISA Cybersecurity Performance Goals. The official reference for each is linked in the interface. These are not exhaustive control catalogs, legal determinations, certifications or authorizations. Confirm applicable contracts, jurisdictions and versions with the responsible organization.

Automatic checks inspect configuration (configured HTTPS origin, worker token length, LDAP transport policy), recent audit event existence, and gold image storage and checksum metadata. They do not verify external HTTPS, token entropy, full audit coverage, actual encryption or rehash every image. Unknown/failed queries must not be regarded as passes.

Manual reviews persist a status, evidence reference, reviewer identity and timestamp for each profile/control. Use references to separately secured documents; do not enter PHI, student records, CUI, passwords or other regulated data. Manual review is an attestation, never an automatic pass. An exported JSON snapshot includes all profiles and reviews; protect it as internal security information.

## Role permissions

All web catalog, deployment, directory, PXE, audit and compliance routes now require explicit resource permissions. Dashboard read includes aggregate inventory and deployment counts, while underlying detail routes require their own read grants. Resource read, write and delete permissions are separate. Assign read plus write/delete where operators need both. Deployment creation/control and PXE install grants are separate from other administrative resources. Full administrators retain access.

Existing non-admin groups may need updated grants after upgrading, because previously many console endpoints accepted any authenticated user. Legacy admin.pxe and pxe.install permissions retain their scoped compatibility mappings; to use least privilege, replace them with narrower resource-specific grants. PXE boot actions and worker authorization continue to use their existing distinct authorization mechanisms. User/group identity mutations are limited to full administrators to prevent delegation-based privilege escalation. Existing admin.users and admin.groups grants can still list their respective resources.

Compliance readers need compliance.read. Reviewers need both compliance.read and compliance.review to review evidence in the UI. Installation entitlement management uses installation.manage. The account settings page is accessible to any authenticated user.
