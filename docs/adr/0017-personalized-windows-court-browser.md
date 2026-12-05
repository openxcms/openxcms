# 0017. Issue a personalized Windows court browser with CEF

- Status: Accepted
- Date: 2026-12-03

## Context

Clerks and judges need a single-purpose Chromium browser for the staff workspace. Operations needs to trace each distributed package to its assigned recipient and build. Attorneys and public users access their existing read services from ordinary browsers.

## Decision

Use Chromium Embedded Framework for the native Windows client. Issue one build per recipient through a manually dispatched GitHub Actions workflow. Generate a random UUIDv4 for each compilation run and compile it into the application DLL. Record the opaque assignment ticket, UUID, source revision, workflow run and attempt, CEF version and DLL digest in the issuance receipt. Keep the person's identity in the court's issuance register.

## Consequences

Copying the application also copies the UUID. The identifier supports inventory, replacement and incident investigation. Staff write access still requires verified staff identity, proof from an enrolled installation and authorization for the particular command. After a CEF security update, operations must issue and track replacement packages for affected recipients. [Authentication design](../authentication.md) · [Windows client and issuance procedure](../../CEF/README.md)
