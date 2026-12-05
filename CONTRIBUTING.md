# Contributing

Thank you for helping build a case management system for state courts.

## Before you start

- Read [`AGENTS.md`](AGENTS.md) and the [canonical court-domain model](docs/court-domain-model.md). The same rules apply to people and coding agents.
- Check the [architecture decision records](docs/adr/README.md). To change an accepted decision, propose a new ADR that supersedes it.
- For a large change, open an issue first to agree on the approach.

## Changes

- One topic per pull request.
- Domain changes update the domain model in the same pull request.
- API and message changes update the OpenAPI document or the message schemas, with a version bump.
- Include tests. Integration tests run against the real write and read path (see `AGENTS.md`).
- Use only fictional data in code, tests, fixtures, and examples. Never commit real court records or personal data.

## State configuration

This repository contains the engine and fictional example definitions only. A state's case types, forms, calendars, and code lists belong in that state's configuration pack repository ([ADR 0010](docs/adr/0010-state-configuration-packs.md)).

## License

By contributing, you agree that your contributions are licensed under the [GNU Affero General Public License v3.0 only](LICENSE), including its patent license (section 11). Material adapted from another project must keep its attribution, and its license must be compatible with AGPL-3.0.

## Security

Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).
