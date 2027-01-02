# ADR 0030: The external reader service, appearances of counsel, and account enrollment

- Status: Accepted
- Date: 2026-12-04
- Extended by: [ADR 0059](0059-attorney-offices.md) (the attorney office service answers the reader's endpoints too)

## Context

Roadmap step 6 also asks for a read-only external query service for attorneys, limited to their appearances, with its own OIDC client ([authentication](../authentication.md)). The court record had no appearances of counsel, and nothing separated staff accounts from external ones. Accounts could be linked to a sign-in only by seed data. ADR 0029 left the workspace without a Sign out command. The court browser's workstation binding (ADR 0017) is also part of step 6, but it is deferred to later work.

## Decision

### Accounts and enrollment

1. **Every account is `staff` or `external`** (`app_user.kind`, migration `0018_external_access.sql`). The workspace's API signs in only staff (`api.StaffAccounts`), and the reader service only external accounts (`reader.Accounts`). A reader session is good only at the reader service, and a workspace session only at the workspace (`web_session.client`, queue migration `0006`).
2. **Enrollment is a set of ordinary audited commands** (`internal/accounts`), for the `account_manager` role:
   - `account.create` { kind, displayName, initials, roleTitle, email?, issuer, subject } enrolls a person the court has verified. The API derives the new account's ID, and the outcome carries it as `userId` (events 1.6).
   - `account.link` { issuer, subject } relinks an account.
   - `account.disable` and `account.enable` { reason } change its status.
   
   An issuer must be an https URL, and one sign-in links one account. A session checks on every request that its account is still active and still linked to the sign-in it began with. Relinking, or disabling an account, ends its sessions.

### Appearances

3. **An attorney's appearance is a court event** (`appearance.enter` { userId, participantKey } and `appearance.withdraw` { userId }, in `internal/casework`). The case type's staff or judicial officers enter it for a participant in the case. Each writes a case event, a docket entry, and the `appearance` row, and the entry also sends a court notice to the attorney. Only an active external account can appear.
4. **Counsel are participants in the disclosure rule.** `case_disclosure` now treats an attorney with an active appearance like the case's filer:
   - An open case is open to them.
   - A case opened from a confidential filing is `confidential` (each detail read audited).
   - A sealed case stays readable when the seal includes participants.
   - An expungement hides the case.
   
   A withdrawal ends access at once, on every read path.

### The reader service

5. **`cmd/reader` is a separate, read-only HTTPS service** (`internal/reader`), on its own origin, with its own OIDC client registration and its own MFA settings (`-oidc-acr`, `-oidc-amr`; one of them is required). Sign-in and sessions are the workspace's, shared as `internal/websession`. It answers:
   - `GET /api/v1/me`
   - `GET /api/v1/cases`: the reader's appearances
   - `GET /api/v1/cases/{id}`: heading, parties, docket, and hearings
   - `GET /api/v1/cases/{id}/documents/{id}`: a docket document, as an attachment
   
   It has no command endpoint and no websocket (`schemas/reader.openapi.yaml`). A document that any filing holds as confidential is neither listed nor served. A case the reader may not see answers 404, whether it exists or not.
6. **Its database access is limited by the database itself.**
   - **Replica:** the service reads the record only through `SECURITY DEFINER` functions named `external_*`. They take the reader's ID, apply `case_disclosure` as a viewer with no workspace roles, and return only the fields above. Execution is revoked from `PUBLIC`. Its role, `openxcms_external`, may execute those functions and read no table. A static test checks that the reader's SQL calls only them.
   - **Queue database:** its role, `openxcms_reader_api`, keeps sessions, and row-level security lets it see and add only `audit.read` commands.
   - **Audits:** a detail read or download of a sealed or confidential case is released only after its `audit.read` is in the queue. Otherwise it answers 503.

### Sign out

7. **The workspace's Sign out command** (File menu, `signOut` action) posts to `/api/v1/auth/signout`. Other tabs follow, and the browser then goes to the provider's `end_session_endpoint` if it has one, or signs in again. In development the stand-in has the same endpoint and ends the development session.

### Deferred

8. **The court browser's workstation binding is not built.** That means enrollment of a hardware-backed key, a short-lived client certificate, mTLS at the staff gateway, and binding the session to the certificate (ADR 0017, [authentication](../authentication.md#prove-which-browser-is-making-the-write)). Until it is, the workspace accepts commands from any browser with a valid staff session. Production writes must not be enabled before it is.

## Consequences

- An attorney's access follows the docket: it starts when the appearance is entered and ends when it is withdrawn, through the same rule every read path applies.
- The reader service can run on infrastructure outside the court's network with a role that cannot read any table. Its data still comes from a full streaming replica. A separate attorney read model, if the court wants one, remains open (authentication.md).
- Account enrollment has a workspace screen since [ADR 0057](0057-user-admin.md). Account managers may still send the commands through the API.
- The development deployment does not run the reader service, since it has no development identity provider exposed. It runs in the integration tests, against `internal/oidc/devissuer`.
