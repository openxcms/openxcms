# 0009. License the engine under AGPL-3.0

- Status: Accepted
- Date: 2026-12-01

## Context

The intended adopters are state judicial branches and the vendors who host and support systems for them. Courts mostly run this kind of system as a hosted service, so a license that only requires sharing source on distribution would let a vendor run a modified version for courts without returning its changes. The project wants improvements made for one state to be available to every state.

## Decision

License this repository under the GNU Affero General Public License, version 3 only (`AGPL-3.0-only`). The text is in [`LICENSE`](../../LICENSE).

## Consequences

- Anyone who runs a modified version and lets users interact with it over a network (staff screens, the public portal, partner APIs) must offer those users the corresponding source of that version (AGPL section 13). This applies to courts and to vendors hosting for them.
- Unmodified deployments have no extra obligation beyond keeping the license notices.
- Contributors grant the patent license in AGPL section 11 for their contributions.
- Some government legal offices and vendors have policies against AGPL. Expect adopters to ask about it, and point them to this record.
- State configuration packs ([ADR 0010](0010-state-configuration-packs.md)) are configuration data read by the engine. Each state chooses the license for its own pack.
- Material adapted from other projects must have a license compatible with AGPL-3.0 and keep its attribution. DAWSON's CC0 material is compatible. Check every other source before copying code or schema.
