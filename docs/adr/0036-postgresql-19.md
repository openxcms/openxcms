# 0036. PostgreSQL 19, from the PostgreSQL apt repository

- Status: Accepted
- Date: 2026-12-04
- Amends: [ADR 0021](0021-development-databases-without-containers.md), which used the distribution's PostgreSQL 18

## Context

The development databases ran the distribution's PostgreSQL 18 (ADR 0021). PostgreSQL 19 adds `WAIT FOR LSN`, which blocks on a standby until it has replayed a given LSN. That is exactly the read-your-own-write wait the API does after a command (`store.Replica.WaitFor`), which on 18 can only poll `pg_last_wal_replay_lsn()`. Ubuntu 26.04 ships only PostgreSQL 18; 19 comes from the PostgreSQL project's own apt repository (apt.postgresql.org).

## Decision

- **PostgreSQL 19** for every cluster: primary, replica, queue, and annotation databases. Production deployments target 19 as well.
- **From the PostgreSQL apt repository.** The development host adds `apt.postgresql.org` (`/etc/apt/sources.list.d/pgdg.sources`, signed by the PostgreSQL Debian repository key, fingerprint `B97B 0AFC AA1A 47F0 44F2 44A0 7FCC 7D46 ACCC 4CF8`) and installs `postgresql-19`. Package installs create no default cluster (`/etc/postgresql-common/createcluster.d/openxcms-no-main.conf`).
- **`scripts/dev-db.sh upgrade`** moves existing clusters to the script's major version: `pg_upgrade --copy` of the primary, queue, and annotation databases, a new replica made from the upgraded primary, and statistics gathered where the upgrade did not keep them. The old clusters stay in `/var/lib/postgresql/openxcms/pg<old>` until someone removes them. `start` refuses a cluster of another major version and says to run `upgrade`.

## Consequences

- A new machine needs the PostgreSQL apt repository before `scripts/dev-db.sh create`.
- Packages now come from a second source: PostgreSQL updates, including `libpq5`, arrive through it rather than Ubuntu's security updates.
- 19.0 is a first release of its major version; take its minor releases promptly.
- The replica wait blocks on the server instead of polling: `store.Replica.WaitFor` runs `WAIT FOR LSN … WITH (TIMEOUT …, NO_THROW)`, so it needs PostgreSQL 19 on every replica. A wait holds its connection until the replica catches up, so at most half the replica pool may wait at once.
