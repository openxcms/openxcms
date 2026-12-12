# OPEN x CMS

An open-source case management system for U.S. state courts. One case engine serves five practice areas: criminal, civil, family, probate, and guardianship and conservatorship. Local procedure is configuration: versioned case type definitions kept in each state's configuration pack.

The project is in design. The first release is a [Guardian & Conservatorship pilot](docs/pilot-scope.md) at one court.

## Start here

- [`AGENTS.md`](AGENTS.md): architecture rules and how to work in this repository (for people and coding agents).
- [Architecture at a glance](docs/architecture.html): the system on one page.
- [Roadmap](docs/roadmap.md): what to build next.
- [Canonical court-domain model](docs/court-domain-model.md): shared vocabulary and records.
- [Architecture decision records](docs/adr/README.md): what was decided and why.
- [Case type definitions](docs/case-type-definitions.md): the configuration format the engine runs.
- [Civil and Criminal examples](docs/forms.md#civil-and-criminal-examples) show how to run fictional filings through the shared engine.

## Design documents

| Topic | Document |
| --- | --- |
| Database tables | [Candidate database model](docs/database-model.md) |
| Calendars and deadlines | [calendars-and-deadlines.md](docs/calendars-and-deadlines.md) |
| Person index | [person-index.md](docs/person-index.md) |
| Sealing, redaction, public access | [sealing-and-public-access.md](docs/sealing-and-public-access.md) |
| Money | [financial.md](docs/financial.md) |
| UI spec and generator | [ui-specification.md](docs/ui-specification.md) |
| Name, address, and other attribute history | [historization.md](docs/historization.md) |
| Forms, accessibility, language | [forms-and-ux.md](docs/forms-and-ux.md) |
| Data conversion | [data-conversion.md](docs/data-conversion.md) |
| Operations | [operations.md](docs/operations.md) |
| Threat model | [threat-model.md](docs/threat-model.md) |
| Research | [Reference systems](docs/reference-systems.md) · [Research library](docs/research/README.md) |

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`). If you run a modified version for users over a network, you must offer them its source. See [ADR 0009](docs/adr/0009-agpl-3-license.md).
