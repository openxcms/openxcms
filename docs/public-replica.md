# The public replica

The public portal reads a **public replica**: a separate PostgreSQL server that holds only the tables and columns the portal needs, kept current from the primary by logical replication ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)). This page records what crosses, how to set it up, how to change it, and what remains before production.

## What crosses, and what does not

The processor keeps the **public projection** on the primary under the court's publication policy, in the transaction of each change to a case ([ADR 0028](adr/0028-sealing-audited-reads-and-the-public-projection.md), [sealing and public access](sealing-and-public-access.md#public-view)). The primary publishes that projection, and nothing else, as the `openxcms_public` publication. [`internal/publicreplica.Tables`](../internal/publicreplica/publicreplica.go) defines it.

| Table | Columns published | Read by (`internal/api/public.go`) |
| --- | --- | --- |
| `public_case` | `case_id`, `number`, `caption`, `type`, `status`, `filed`, `county`, `judge`, `words` | Search, advanced search, case page, party and hearing pages. `words` is the lowercase prefix-search text. |
| `public_party` | `case_id`, `party_id`, `name`, `role` | Party search, the case page's parties, the party page |
| `public_hearing` | `hearing_id`, `case_id`, `type`, `starts_at`, `time_zone`, `courtroom`, `judge`, `status` | Hearing search, the case page's hearings, the hearing page |
| `public_docket` | `case_id`, `number`, `entered`, `text` | The case page's docket |

**Left behind:** `public_projection_state`, the processor's record of which policy built the projection, and every court-record table (`court_case`, `party`, `filing`, `document_version`, `audit_entry`, and the rest). The portal reads every published column today. A column the portal stops reading should leave the publication.

The publication carries inserts, updates, deletes, and truncates. A seal or an expungement deletes the case's projection rows on the primary, and those deletes reach the public replica like any other change.

```text
 processor ──► primary (wal_level = logical)
                 │  public_* rows rewritten with each change, under the policy
                 │
                 ├── streaming ──► workspace replica   (staff reads, the whole record)
                 │
                 └── publication openxcms_public ──► public replica   (only the four tables)
                     (column lists, slot openxcms_public)    ▲
                                                              │ openxcms_public role
                                                       public API ◄── portal
```

## Steps to create it

### Development

`scripts/dev-db.sh create` does all of this for a new setup. For an existing setup, `scripts/dev-db.sh migrate` does it the first time it runs (and `scripts/deploy-dev.sh` runs it). The primary and the streaming replica each restart once.

1. **Logical WAL on the primary.** Set `wal_level = logical` and `max_wal_senders = 10`. The streaming replica's `max_wal_senders` is raised first, because a standby must allow at least as many as its primary.
2. **The publication role.** Create `openxcms_publication` on the primary as `LOGIN REPLICATION`. Add `host replication openxcms_publication all reject` at the top of `pg_hba.conf` and reload. Physical replication connections match `replication` lines and logical ones do not, so the role cannot take a base backup.
3. **The public cluster.** Initialize `public` on port 5437 with `max_logical_replication_workers = 8` and `max_worker_processes = 16`. Create the roles `openxcms_migrate`, `openxcms_public`, and `openxcms_test` there. Grant `pg_create_subscription` to `openxcms_migrate` and `openxcms_test`. Create the databases `openxcms_public` and `openxcms_test`.
4. **Publish.** Run `cmd/migrate -set primary -publish` as the tables' owner. It applies the primary's migrations, then creates `openxcms_public` with the column lists, or runs `ALTER PUBLICATION … SET TABLE` if the publication already exists.
5. **The replica's tables.** Run `cmd/migrate -set public` on the public cluster ([`migrations/public/`](../migrations/public/)). These tables have no foreign keys: the primary keeps integrity, and the replica applies each row change as the primary made it. The indexes belong to the replica and are chosen for the portal's queries.
6. **Grants.** On the primary, give `openxcms_publication` SELECT on the published tables only, so the subscription can make its initial copy. On the public replica, give `openxcms_public` SELECT on the projection tables, but not on `schema_migration`.
7. **Subscribe.** Run `cmd/migrate -set public -subscribe '<conninfo>'`, with the connection string to the primary as `openxcms_publication`. This creates the `openxcms_public` subscription, which also creates a slot of the same name on the primary. The subscription copies the current projection, then streams changes. Running it again refreshes the publication's table list.
8. **Point the API at it.** Set `OPENXCMS_PUBLIC_URL` to the public replica as `openxcms_public` (`/var/lib/openxcms/dev-db.env`). Restart the API. The portal at `/workspace/portal/` then reads the public replica through the public API.

Check it:

```sh
source <(scripts/dev-db.sh env)
psql "$OPENXCMS_PUBLIC_URL" -c '\dt'                       # the four public_* tables, and schema_migration
psql -h /var/run/postgresql -p 5433 -U postgres -d openxcms_primary \
  -c "SELECT tablename, attnames FROM pg_publication_tables WHERE pubname = 'openxcms_public'" \
  -c "SELECT slot_name, active, confirmed_flush_lsn FROM pg_replication_slots"
psql -h /var/run/postgresql -p 5437 -U postgres -d openxcms_public \
  -c "SELECT srrelid::regclass, srsubstate FROM pg_subscription_rel"   # r = ready
```

### Production

The same steps apply, with these differences:

- **Network.** The subscription connects from the public replica to the primary. Allow only that connection, as `openxcms_publication`, to the court database. Use `sslmode=verify-full` in the connection string. The public API may sit in an outer zone and needs to reach only the public replica.
- **Managed services.** On Amazon RDS or Aurora, set `rds.logical_replication = 1` in the primary's parameter group, which requires a reboot. Make the public replica a separate RDS instance, not an RDS read replica ([AWS](cloud-aws.md)). On Azure Database for PostgreSQL flexible server, set `wal_level = logical` on the primary and make the public replica a separate flexible server ([Azure](cloud-azure.md)). On both, grant the provider's replication role in place of the `REPLICATION` attribute (`rds_replication`, or `azure_pg_admin` with `REPLICATION`).
- **WAL retention.** Set `max_slot_wal_keep_size` on the primary, so a public replica that stays down cannot fill the primary's disk. If the replica falls further behind than that limit, the slot is invalidated. Resubscribe the replica: drop the subscription, empty the tables, and run `-subscribe` again.
- **Failover.** Configure the synchronous standby to carry the slot: use a failover-enabled subscription (`failover = true`), with `sync_replication_slots = on` and `synchronized_standby_slots` on the standby, PostgreSQL 17+. Otherwise the public replica must be resubscribed after a promotion.
- **Credentials.** The publication role can decode the primary's whole WAL through a slot of its own, with any installed output plugin. Protect its password like the primary's. Keep it only in the subscription, which only a superuser can read.

## Changing what crosses

A projection change touches three places, in one commit:

1. a primary migration that adds the column or table to the projection, and the processor code that fills it (`internal/publicview`);
2. `publicreplica.Tables`, or `publicreplica.Excluded` with the reason it stays behind;
3. a public-set migration that adds the column or table to the replica.

Deploy in this order: the public set's migration, then the primary's with `-publish`, then `-subscribe`, which refreshes the subscription and copies any new table. The replica must have a column before the publication sends it, because a subscription stops when it receives a column its table lacks. Logical replication never carries schema changes.

[`TestPublicReplicaHoldsOnlyTheProjection`](../tests/integration/public_replica_test.go) fails if the three places disagree, or if a `public_*` table on the primary is neither published nor excluded. [`TestReplicaMigrationsMatchTables`](../internal/publicreplica/publicreplica_test.go) checks the replica's migrations against `Tables` without a database.

## Tests

- **Unit** (`internal/publicreplica`): the publication's SQL, identifier validation, literal quoting, and the replica's migrations against `Tables`.
- **Integration** (`tests/integration/public_replica_test.go`): the test's own schema on the primary is published, and the same schema on the public cluster is subscribed, each with its own publication and slot. The test checks that:
  - the primary, the publication, and the replica agree on tables and columns;
  - the public role finds no `court_case` on the public replica;
  - an opened case reaches the replica and the public API;
  - a seal removes it from both;
  - an unseal brings it back.

  The test drops the subscription, slot, publication, and schema when it finishes. It needs `OPENXCMS_TEST_PUBLIC_URL` and `OPENXCMS_TEST_PUBLICATION_SOURCE`, which `scripts/dev-db.sh env` sets.

## Change log

| Date | Change |
| --- | --- |
| 2026-12-16 | Created. Added the `public` migration set, `internal/publicreplica`, `cmd/migrate -publish` and `-subscribe`, the fifth development cluster (5437), and `wal_level = logical` on the primary. Pointed `OPENXCMS_PUBLIC_URL` at the public replica and added the integration test ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)). |

## Open work

- [ ] Export per-replica lag metrics for the public replica. Use `pg_stat_subscription` on the replica, and the slot's `confirmed_flush_lsn` and retained WAL on the primary. Alert when either grows ([operations](operations.md)).
- [ ] Set `max_slot_wal_keep_size` in development and production, and test the invalidation and resubscription path.
- [ ] Carry the slot through primary failover (failover slots), and add it to the standby-promotion rehearsal.
- [ ] Require TLS (`verify-full`) on the subscription's connection in production configuration.
- [ ] Add a readiness check: the public API reports not ready when its subscription is disabled or far behind.
- [ ] Measure portal search on the public replica at pilot volume. Add replica-only indexes, such as trigram indexes on `words` and `name`, if it misses the 200 ms read budget.
- [ ] Decide whether bulk data for researchers and the press is exported from the public replica ([sealing and public access](sealing-and-public-access.md#public-view)).
