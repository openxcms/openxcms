# Threat model

This is the starting threat model. Review it before building authorization, before the pilot, and whenever a new integration or practice area is added.

## What we protect

| Asset | Why it matters |
| --- | --- |
| Integrity of the court record | Dockets, orders, and judgments have legal effect. Undetected alteration is the worst outcome. |
| Sealed and confidential records | Juvenile, family, guardianship, protective-order, and sealed criminal records. Disclosure can endanger people. |
| Protected addresses | Victims and protected parties whose location must stay secret. |
| Money held for others | Restitution, bail, and trust funds. |
| Availability | Courts have legal deadlines. An outage can affect people's rights. |
| Each organization's own notes | Lawyers' notes and bookmarks are their work product, and staff notes may name sensitive concerns. They are kept in that organization's own annotation database ([ADR 0018](adr/0018-annotation-databases.md)). |

## Threats

| Threat | Main controls |
| --- | --- |
| **Insiders browsing records** (staff looking at sealed, high-profile, or acquaintances' cases) | Case-level authorization from assignments and roles, not office-wide access. Audit of every access to restricted material. "Break-glass" access that requires a stated reason, is limited in time, and is reviewed after the fact. Regular reports of unusual access patterns. |
| **Alteration of the record** | Only the command processor writes to the primary. Append-only events and docket. Immutable document versions with digests and object lock. Database roles that cannot `UPDATE` or `DELETE` history tables. |
| **Account takeover** | OIDC with MFA for all staff and attorneys. Short sessions for staff. Re-authentication for signing orders and disbursing money. |
| **Leakage through side paths** (search, exports, notices, websocket events, person links, logs) | Access filtering in the query service on every path. Tests per restriction type and path. No case data in logs. |
| **Compromise of the public-facing database** (the portal's server, its role, or its grants) | The public replica holds only the four `public_*` tables, by logical replication of the processor's policy-filtered projection, so it holds no record that is not already public ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)). The public role reads only those tables. The publication role cannot take a physical copy (`pg_hba.conf` rejects it), but it can decode the primary's WAL through a slot of its own, so its credential is kept only in the subscription, which a superuser alone can read, and is protected like the primary's. [Public replica](public-replica.md) |
| **Misconfiguration, or a configuration change nobody can trace** | Settings change only in the configuration area, by a `system_admin`, with a reason. Each value is checked against the catalog, and the change is recorded append-only in its own database ([ADR 0041](adr/0041-configuration-area-and-database.md)). Logging offers no statement kind that would write case data. Credentials are named, never entered. Cross-site posts are refused. OIDC with MFA is required before it runs outside development. [Configuration area](configuration-area.md) |
| **Malicious uploads** | Filed documents are stored as received but never rendered in staff browsers as active content. Malware scanning and content-type checks at intake. PDFs and SVGs from filers are converted for display in a sandbox. |
| **Partner integrations** (e-filing providers, justice partners) | Mutual TLS or signed messages per partner. Each partner is authorized only for its agreed exchanges and data. |
| **One attorney office reads another's work product** (offices may share a database) | PostgreSQL applies the office to every statement: row security is forced, a query with no office named finds nothing, and references between records include the office. The service's role owns no table and cannot bypass row security. Files are in a directory for each office. An office the person does not belong to answers 404. Tests run as that role. Offices that share a database share its backups, so an office that needs its own keys or deletion gets its own database ([ADR 0059](adr/0059-attorney-offices.md)). |
| **A judge's private notes reach staff, a party, or another judge** ([the judges' bench](judges-bench.md)) | The notes are in a database of their own. Row security is forced and names both the judge and the reader. Only the judge shares, and a grant can end by itself. No administrator has a way in through the service. A case the reader may not see takes its notes with it. Changes from another site are refused. Someone with superuser rights to the server, or to a backup, could still read them. |
| **Health and supervision details reach the wrong person** ([supervision agencies](supervision-agencies.md)) | The same row security as attorney offices. Support staff cannot open assessments, tests, treatment, or violations. Treatment details need the person's consent in force. The supervised person's page shows a fixed list of fields, never notes or violations. A person who opens someone else's case gets 404. A CJIS and a 42 CFR part 2 review remain before real data. |
| **Annotations taken for the record, or read across organizations** (the annotation databases are written directly, without the command path) | An annotation database holds no court transaction: nothing official is read from it, and code review refuses any court transaction routed through one. The API checks before every write that the user may see the record, and for an annotation, may edit the field. Each organization has its own annotation database, with its own credentials. The API opens only the signed-in user's organization's, and court staff never read a law firm's. Rows are disclosed only to users who may see the record now. Rate limits per account. |
| **Payment fraud** | Card data never reaches the system. Disbursements require separation of duties. |
| **Denial of service** around deadlines | Rate limits per account and partner. Capacity tests at filing-deadline peaks. Closures recorded so outages do not cost filers their deadlines. |

## Compliance anchors

- **CJIS Security Policy** for any deployment that handles criminal justice information: personnel screening, MFA, encryption, audit, and incident response.
- **WCAG 2.1 AA** under the DOJ ADA Title II rule.
- **PCI DSS** for the payment integration, kept small by tokenization.
- State records-retention schedules and court rules on confidentiality.

## Open items

- Choose the identity providers for staff, attorneys, and the public with the pilot court.
- Define break-glass approval and review with the pilot court's administration.
- Commission an independent penetration test before the pilot goes live.
