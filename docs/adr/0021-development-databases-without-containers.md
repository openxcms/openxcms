# 0021. Development databases run as local PostgreSQL clusters; one migration tool runs every set

- Status: Accepted
- Date: 2026-12-03
- Replaces: the open decision in `AGENTS.md` to add a `docker-compose` file for development
- Amended by: [ADR 0036](0036-postgresql-19.md): PostgreSQL 19, from the PostgreSQL apt repository
- Builds on: [ADR 0002](0002-command-processor-owns-the-primary.md), [ADR 0003](0003-postgresql-command-queue.md), [ADR 0005](0005-outbox-delivered-through-queue-database.md), [ADR 0018](0018-annotation-databases.md)

## Context

The write path (API → queue database → processor → primary → replica) has to be tested against real databases, each its own PostgreSQL instance, as in production. The plan was a `docker-compose` file. The development host has no container runtime, and adding one only to run PostgreSQL adds a daemon, its networking, and its storage to a machine that also serves the development site.

The repository also had migration sets for the primary and annotation databases but no tool to run them, and no queue database schema.

## Decision

- **Four local clusters.** `scripts/dev-db.sh create` uses the distribution's PostgreSQL 18 to create four clusters under `/var/lib/postgresql/openxcms`, each its own instance on 127.0.0.1: the primary (5433), a streaming replica of it made with `pg_basebackup` (5434), the queue database (5435), and the court's annotation database (5436). The distribution's default cluster stays disabled. All run with `synchronous_commit = on`, SCRAM passwords, and data checksums.
- **Roles as in production.** Each component has its own role: `openxcms_processor` (primary and queue), `openxcms_reader` (replica), `openxcms_api` (queue and annotation), `openxcms_migrate` (owns the schemas), and `openxcms_test` (a `openxcms_test` database on each cluster, where every test makes and drops its own schema). The API role cannot connect to the primary. The processor cannot update or delete receipts, document versions, filed documents, or audit entries. Passwords are generated once and kept in `/var/lib/openxcms/dev-db.env`, readable by root only; `scripts/dev-db.sh env` prints them as `export` lines.
- **Object storage.** Development document bytes go to `/var/lib/openxcms/objects` through `internal/objstore`: write-once files named by SHA-256, read back only after their digest is checked. Production uses an object store with object lock behind the same interface.
- **One migration tool.** `cmd/migrate -set primary|queue|annotation|dev-seed` applies a set's files in name order, each in its own transaction, and records each file's SHA-256 in `schema_migration`. It skips what is applied and stops on a file that changed after it ran. The development seed runs only with `OPENXCMS_ENV=DEV`.
- **The queue database schema** is `migrations/queue/`: `command` (append-only, unique per authority and request ID and per partition and sequence), `command_status` (processing metadata; a final outcome cannot change; pending and dead commands cannot be deleted), `command_partition` (64 partitions with their sequence and owner generation), and `delivery` with `delivery_attempt`. Triggers notify `openxcms_command_ready`, `openxcms_command_done`, and `openxcms_delivery_ready`.

## Consequences

- `tests/integration` runs the real write path on any machine with PostgreSQL 18: `source <(scripts/dev-db.sh env)` and `go test ./tests/integration/`. Without the variables, the database tests skip, as before.
- The scripts assume Debian or Ubuntu packaging and root. A `docker-compose` file can still be added later for other machines, using the same migration tool and roles.
- Only development uses these clusters. Production needs synchronous standbys, fenced promotion, and backups ([operations](../operations.md)).
