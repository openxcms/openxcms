# ADR 0029: OIDC sign-in with server-side sessions

- Status: Accepted
- Date: 2026-12-04

## Context

Roadmap step 6 asks for OIDC sign-in for staff and attorneys, with MFA and separate clients for the staff workspace and the external reader service ([authentication](../authentication.md)). Until now `cmd/api` accepted only the development server's session cookie, which names a user ID, and refused to run outside development. The court has not chosen its identity providers yet (an open decision), so sign-in cannot depend on any one provider.

## Decision

1. **The API is a provider-neutral OIDC client** (`internal/oidc`). It uses the authorization code flow with PKCE (S256) and an exact redirect URI. It reads the provider's discovery document and published keys, and verifies the ID token's signature (RS256, RS384, RS512, PS256, ES256, ES384; never `none` or HMAC), issuer, audience and authorized party, expiry, issue time, and nonce. It fetches the keys again when it sees an unknown key ID, at most once a minute. A deployment configures the issuer, client ID, redirect URI, and client secret (`OPENXCMS_OIDC_CLIENT_SECRET`) with `cmd/api -auth oidc`. The external reader service will register its own client and run as its own instance.
2. **MFA is a configured assurance check.** A sign-in must carry one of the court's `acr` values (`-oidc-acr`) or include every configured `amr` method (`-oidc-amr`, by default `hwk`, a hardware key). Otherwise the API refuses it and starts no session.
3. **The account is found by issuer and subject**, against `app_user (oidc_issuer, oidc_subject)` on the replica, and must be active. An email address or other claim never links an account. Linking at enrollment is an administrator's task and is not built yet. Development users are seeded with their links.
4. **Sessions are kept server-side in the queue database** (`web_session`, queue migration `0005`), the API's one writable database, so every API instance sees the same sessions. The browser holds a random 256-bit token in an `HttpOnly`, `Secure`, `SameSite=Lax` cookie, and the database keeps only its SHA-256 hash. No provider tokens are stored. A session ends at sign-out, after `-session-idle` without use (30 minutes by default), at `-session-max` after sign-in (12 hours), or as soon as the account is disabled. Each request checks all four. A sign-in in progress (`oidc_signin`) is used once, lasts ten minutes, and is tied to the browser that began it by a short-lived cookie, so a provider's answer cannot be replayed into another browser. Rows are not the court record, and the processor never reads them.
5. **With sign-in, the API gates every request** except the public API and `/auth/`. Without a session it answers 401 with `signIn`, and the workspace sends the browser there, then back to the same page. A request that changes state must come from the workspace's origin (`Sec-Fetch-Site: same-origin`, or a matching `Origin`), or it answers 403. That covers commands, uploads, annotations, and sign-out (CSRF). Development user switching (`/dev/`) is closed.
6. **Break-glass needs a fresh sign-in.** If the user last proved who they are longer ago than the step-up window (5 minutes), `access.breakGlass` answers 401 with `stepUp`. The workspace then asks the provider to sign the same user in again (`prompt=login`, `max_age=0`), on the same session.
7. **A socket lasts as long as its session.** Every 30 seconds an open websocket checks its session again, and closes with a policy violation once the session has ended.
8. **In development, the stand-in follows the signed-in user.** With sign-in, the gateway passes the stand-in only a development session for the signed-in user, never the browser's own cookies. `internal/oidc/devissuer` is a development provider for tests. It signs in fictional users by subject and claims `hwk` and `pin`. Development keeps `-auth dev`, so the demo's user switcher works.

## Consequences

- Any conformant OIDC provider works, so the choice of provider (still open) changes configuration, not code.
- Each authenticated request costs a queue-database read, and a write at most every 30 seconds, plus a replica check that the account is still active.
- `cmd/api` can now run outside development, but only with `-auth oidc` and with no fallback or clock shift.
- Still to come: a sign-out command in the workspace's menus (the endpoint exists), enrollment that links an account to a provider's subject, and the court browser's mTLS binding of a session to an enrolled workstation (ADR 0017). The external reader service, with its own client, also remains.
