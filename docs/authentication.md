# Authentication for staff and external readers

For the guardianship pilot, require two independent proofs before accepting a user-initiated write. The clerk or judge signs in with a personal phishing-resistant credential, and the court's enrolled, single-purpose Chromium browser proves possession of its own key. The command processor still decides whether that person may perform that action on that case. These are production recommendations for the pilot court to evaluate.

| Audience | How they connect | What the CMS permits |
| --- | --- | --- |
| Clerks, examiners and judges | Court browser on a managed workstation, workforce OpenID Connect (OIDC) sign-in and a personal security key | Reads within their authority. Commands also require proof from the enrolled browser and the applicable role, case and field permissions. |
| Attorneys and other approved external readers | Ordinary browser, separately registered OIDC application and MFA | Read-only access through the external query API. Each attorney sees only the records and fields the court permits for their active appearances. Other readers need their own court-approved relationship. |
| General public | Ordinary browser, anonymous public portal | Only the public projection. The portal ignores any staff or attorney session, and guardianship records are confidential by default. [Public portal decision](adr/0016-public-pages-and-public-projection.md) |

**Built (ADR 0029):** the workspace's OIDC sign-in in `cmd/api -auth oidc` (`internal/oidc`). It uses the authorization code flow with PKCE, verifies issuer, audience, expiry, nonce and signature, and checks the configured `acr` or `amr` assurance. It keeps a server-side session with idle and absolute timeouts and same-origin checks for every write, and asks for a fresh sign-in before break-glass access. When a session cannot be read, because a database is down, the answer is 503 "try again", never "sign in". Sockets close with their session. The page warns two minutes before a session ends and offers to stay signed in, up to the absolute limit ([ADR 0062](adr/0062-workspace-at-any-width-and-session-warning.md)). Sign out is in the workspace's File menu.

**Built (ADR 0030):**
- The external reader service, `cmd/reader`. It has its own OIDC client and only external accounts sign in. It reads only cases with an active appearance, through `external_*` database functions, as a role that can read no table, and audits restricted reads before releasing them.
- Appearances of counsel, entered and withdrawn as court events.
- Account enrollment and linking by issuer and subject (`account.*` commands), from the workspace's [User Admin](roles.md#user-admin).

**Not built (deferred):** the court browser's workstation key, client certificate, and mTLS binding described below. Until it is built, any browser with a valid staff session can send commands, so production writes must not be enabled.

## Prove who is at the keyboard

Federate staff sign-in to the court's workforce identity provider. Issue each staff member a FIDO2/WebAuthn hardware security key with user verification required (PIN or local biometric). This works at a shared counter because each clerk brings their own credential. For attorneys, accept a user-verified WebAuthn passkey or security key at a court-approved provider. At enrollment, verify the person against the personnel or attorney registry and link the verified OIDC issuer and subject to their court account. An email address or bar number alone is insufficient proof. Keep appearances, staff roles and judicial assignments under court control. [NIST authenticator guidance](https://pages.nist.gov/800-63-4/sp800-63b.html) · [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html)

Give the staff workspace and external reader service separate origins, OIDC client registrations, audiences and host-only session cookies. Use the authorization code flow with PKCE (S256) and exact redirect URIs. At the server, validate the issuer, signature, audience, expiry, nonce and the provider's agreed MFA assurance claim. Keep tokens server-side and use Secure, HttpOnly, SameSite cookies with CSRF protection for commands. End a shared-workstation session at handoff, enforce idle and absolute timeouts, and expire its websocket access with it. Require fresh user verification for signing an identified order, disbursing money or invoking time-limited break-glass access with a recorded reason. [OAuth security best current practice](https://www.rfc-editor.org/rfc/rfc9700.html) · [Threat model](threat-model.md)

## Prove which browser is making the write

1. **Enroll the installation.** On a court-managed workstation, generate a non-exportable, hardware-backed key for the court browser. Issue a short-lived client certificate after verifying device enrollment and the approved signed build. Use OS-enforced application identity and key access controls so only that browser can request use of the key for the court origin. A certificate available to every process on a managed device proves too little. User-Agent strings, custom headers and secrets embedded in Chromium can all be copied.
2. **Verify each request at the staff gateway.** Require mutual TLS (mTLS) and bind the authenticated staff session to the verified certificate. Check that binding and current enrollment on every command request. If TLS terminates at a proxy, drop client-supplied certificate headers, authenticate the proxy-to-API connection and close every direct route around it. Restrict browser navigation and extensions, disable remote debugging in the production build, and use signed Chromium security updates. Enable writes on an OS only after testing that a second browser on that same device cannot use the key.
3. **Authorize the command twice along its path.** Before enqueueing, the API checks the staff session, browser proof and command eligibility. Derive the actor and submitting authority on the server and carry a reference to the verified authentication evidence with the command. The processor rechecks current authority, including role and record rights, assignment and required step-up, in the primary transaction. Record the decision and correlation ID in the audit trail. Only the processor connects to the primary. [Command processor decision](adr/0002-command-processor-owns-the-primary.md) · [Workspace rights](roles.md)

Apply the staff gate to **every user operation that changes CMS state**, including intake, uploads, annotations, bookmarks, administration and any future websocket command. External accounts receive read-only authority even on a court workstation. For electronic intake, the pilot can receive a packet through an approved intake channel and have an authorized clerk register it through the court browser. The development forms page's direct `filing.submit` action would need to be disabled for external clients in production. Confirm the receipt and filing-time procedure with the pilot court before choosing the channel. [Filing workflow](forms.md) · [Pilot intake scope](pilot-scope.md)

### Windows browser issuance

Issue a personalized CEF package for each staff recipient. GitHub Actions compiles a fresh random UUID into the application DLL and pairs it with an opaque assignment ticket and the DLL digest. A copied package presents the same UUID, so the gateway must give the identifier no authentication weight. At production enrollment, verify the signed package and its assigned recipient before binding the issuance record to the workstation's hardware-backed key. On replacement, retire the prior enrollment and its bound sessions. The prototype implements package identification. Signing, enrollment and enforcement at the gateway remain production work. [Windows browser procedure](../CEF/README.md) · [ADR 0017](adr/0017-personalized-windows-court-browser.md)

## Limit what external readers can see

Give the external query service a read-only database role. Initially it can use tightly scoped views on a replica. If the court needs to keep internal data off the external read infrastructure entirely, build a separate attorney read model with an explicit allowlist of records, fields and approved document renditions. A physical streaming standby copies the full database. A smaller dataset requires selective publication or projection. One option consistent with the existing architecture is to populate it from committed outbox deliveries through the queue database. Give external clients API access only. [Read and outbox architecture](adr/0005-outbox-delivered-through-queue-database.md) · [PostgreSQL replication models](https://www.postgresql.org/docs/current/logical-replication.html)

The query service must still check the reader's current court, case relationship and effective restrictions at every disclosure. For example, counsel with an active appearance on one guardianship case may see its hearing date while a confidential care plan remains withheld. Apply the decision to search suggestions, docket and history, calendars, exports, websocket messages and downloads, including previously issued document links. Keep the anonymous public projection separate. [Disclosure rules](sealing-and-public-access.md) · [Canonical access rule](court-domain-model.md)

On sealing or withdrawal of an appearance, invalidate affected grants, cached results and download access. Track the last applied restriction change against a trusted checkpoint of committed changes. Withhold protected results when freshness cannot be established, including during replay, rebuild or failover. A read requiring audit may release data only after the server's audit command commits to the queue database. Give the external service a narrowly scoped way to enqueue that audit event with server-derived fields. The reader has no general command endpoint. [Audited reads](adr/0002-command-processor-owns-the-primary.md)

### Attorney offices

The [judges' bench](judges-bench.md) uses the workspace's own sign-in. A bench belongs to a holder of the judge role, and only that judge can let someone else in.

The [attorney office service](attorney-offices.md) signs people in the same way, with its own OIDC client and MFA. The court says who the person is and which cases they may read. The office says who its members are and their roles. [Supervision agencies](supervision-agencies.md) use the same sign-in. A supervised person signs in too, and an officer gives their account access to one case.

## Operate and verify the pilot

Provision staff from an approved roster. Register a second personal security key or provide supervised, identity-verified recovery with an accessible hardware option. On a lost key, revoke it and end its sessions. On a lost workstation, revoke its browser certificate and bound sessions. On staff departure, disable the account and remove its roles. On attorney suspension or withdrawal, revoke the affected access and recheck live subscriptions. Keep authentication failures and revocations traceable by correlation ID, with credentials, tokens and case details excluded from operational logs.

| Pilot exercise | Required result |
| --- | --- |
| A clerk submits a permitted update, then tries the same operation from stock Chromium on the enrolled machine using the same session. | The court-browser request reaches the queue. The second request fails before enqueueing. A revoked browser certificate also fails. |
| An attorney with a valid passkey attempts a direct command or filing submission, including from the court browser. | No user command is queued. The attorney can still read the permitted case through the external API. |
| A clerk loses the relevant role after acceptance but before processing. | The processor rejects the pending command with no case change. |
| An appearance ends or a record is sealed while the external projection is paused. | Withhold affected reads, including search hits, live updates and downloads. After replay, only currently permitted data is visible. |
| The queue database is unavailable during an otherwise authorized restricted read. | No protected content is released. |

Select the workforce and attorney identity providers, supported workstation OS, enrollment and recovery owners, session limits and external data scope with the pilot court. Record accepted architectural choices in an ADR after the browser key-isolation and disclosure tests pass.
