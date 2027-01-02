# Mapping the architecture to Azure

This page maps each part of the [architecture](architecture.html) to Microsoft Azure. It is a guide for a state that deploys OPEN x CMS on Azure, not a decision: a state chooses its cloud, and its deployment records the choice. The [AWS mapping](cloud-aws.md) covers the same ground for AWS. The binding rules still apply wherever the system runs:

- **One writer.** Only the command processor connects to the primary ([ADR 0002](adr/0002-command-processor-owns-the-primary.md)).
- **A PostgreSQL queue, no broker.** Commands go to a separate PostgreSQL queue database ([ADR 0003](adr/0003-postgresql-command-queue.md)). Azure Service Bus, Event Hubs, and Storage queues do not replace it without a new ADR.
- **Every read from a replica**, each replica with one job ([ADR 0037](adr/0037-specialized-read-replicas.md)), and a read after a command waits for its commit LSN ([ADR 0036](adr/0036-postgresql-19.md)).
- **Write-once document bytes**, and **an annotation database per organization** ([ADR 0018](adr/0018-annotation-databases.md)).

## At a glance

| Part | Azure | Notes |
| --- | --- | --- |
| `cmd/api`, `cmd/processor`, `cmd/delivery`, `cmd/reader` | Azure Container Apps (or Azure Kubernetes Service) | Long-running containers. Not Azure Functions: see [goroutines and Functions](#goroutines-and-functions). |
| Scheduled and event-driven jobs | Container Apps jobs, Azure Functions | Purging processed commands, scanning staged uploads. |
| Primary, synchronous standby | Azure Database for PostgreSQL flexible server, zone-redundant high availability | The standby takes no reads. |
| Read replicas (workspace, reader, reporting) | Flexible server read replicas | Five per source; cascading replicas add more. |
| Public replica | A separate flexible server, subscribed by logical replication | Holds only the public projection ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)). |
| Queue database | Its own flexible server, zone-redundant high availability | Separate from the primary, `synchronous_commit = on`. |
| Annotation databases | One flexible server per organization, Burstable tier for small ones | Own credentials, keys, and backups. |
| Document bytes | Azure Blob Storage with immutability policies | Staged uploads in a separate container without a policy. |
| Static front ends (workspace, forms, portal, binder, home page) | Blob Storage static website, or Azure Static Web Apps, behind Azure Front Door | Generated files only. |
| HTTPS and `wss://` | Azure Front Door with Web Application Firewall; the Container Apps ingress | Both pass websockets through. |
| Sign-in (OIDC) | Microsoft Entra ID for staff; Microsoft Entra External ID for attorneys and the public; or the state's provider | Choosing the provider is an open decision. |
| Secrets and keys | Azure Key Vault, managed identities | A key per annotation database. |
| Traces and metrics | Azure Monitor (Application Insights) through OpenTelemetry, Azure Monitor managed service for Prometheus, Azure Managed Grafana | |
| Notices by email or text | Azure Communication Services | Sent only by the delivery worker. |
| Backup and recovery | Automated backups with point-in-time recovery, geo-redundant backup, Azure Backup for blobs | |
| Criminal justice information | Azure Government | CJIS Security Policy. |

## The Go services

`cmd/api`, `cmd/processor`, `cmd/delivery`, and `cmd/reader` run as Container Apps in a Container Apps environment on a virtual network, each with its own managed identity. AKS works as well for a state that already runs Kubernetes. The images are static Go binaries.

| Service | Placement | Scaling |
| --- | --- | --- |
| API | External ingress behind Front Door. Reaches the queue database, the workspace and public replicas, and the court's annotation database. | KEDA rules on HTTP concurrency. Minimum two replicas. Websocket sessions stay on the replica that holds them. |
| Processor | Internal only, in the one subnet that the primary's network rules admit. | A fixed count of two or more. Partition advisory locks share the work. Do not scale to zero. |
| Delivery | Internal, with outbound traffic through a NAT gateway with fixed addresses that partners can allow. | On undelivered message age. |
| Reader service | Its own Container Apps environment and virtual network, reaching only the reader replica through a private endpoint. | On request rate. |

Code review enforces that only `cmd/processor` constructs a primary connection. On Azure, the network enforces it as well: the primary accepts connections only from the processor's subnet, and the primary's credentials are a Key Vault secret that only the processor's managed identity may read. With Microsoft Entra authentication for PostgreSQL, the primary can admit the processor's identity alone.

### Goroutines and Functions

Inside each service the work runs in goroutines: one per partition lease in the processor, one per websocket in the API, a pool of senders in delivery. Mapping each to an Azure Function does not work for the core services, for the same reasons as on AWS ([Goroutines and Lambda](cloud-aws.md#goroutines-and-lambda)):

- The processor keeps a partition's advisory lock and a `LISTEN` session open between commands, and that session fences a stale worker. Function executions are short and may be stopped or moved between instances.
- The API holds each user's websocket and learns outcomes through `LISTEN` on the queue database. Azure Web PubSub with Functions would move that state elsewhere and add a hop to the 1-second outcome budget.
- Each execution would open new PostgreSQL sessions. PgBouncer, built into flexible server, runs in transaction mode, which breaks session advisory locks and `LISTEN`. Connect the processor and the API's listeners directly, on port 5432.

Functions and Container Apps jobs fit work with no session:

| Job | Trigger |
| --- | --- |
| Purge processed command rows after the retention window | Container Apps scheduled job |
| Scan a staged upload for malware and check its SHA-256 before the filing that uses it | Event Grid on the staging container (Microsoft Defender for Storage can scan on upload) |
| Rebuild the binder, the portal, or the home page | The deployment pipeline, not a running service |
| Alert on dead commands or replica lag | Azure Monitor alert rules and action groups |

## The court record database

[ADR 0036](adr/0036-postgresql-19.md) requires PostgreSQL 19, because the read-your-own-write wait uses `WAIT FOR LSN` on the replica. At the time of writing, Azure Database for PostgreSQL offers PostgreSQL 19 as a public preview in one region, not for production. Until it is generally available, a deployment either runs PostgreSQL 19 on virtual machines or records an ADR that allows an earlier version with a polling fallback in `store.Replica.WaitFor` (`pg_last_wal_replay_lsn()`).

Flexible server uses community PostgreSQL with physical streaming replication, so the design maps onto it directly:

| Role | Flexible server |
| --- | --- |
| Primary + synchronous standby | **Zone-redundant high availability.** The standby in another availability zone receives every commit synchronously, takes no reads, and is promoted on failure. Azure fences the old primary during failover. |
| Workspace replicas | Two read replicas in different zones, `max_standby_streaming_delay` low. The API lists both. |
| Public replica | A separate flexible server, not a read replica, that subscribes to the primary's `openxcms_public` publication. Set `wal_level = logical` on the primary (a restart), give `openxcms_publication` the `REPLICATION` attribute, and set `max_slot_wal_keep_size`. It does not count toward the primary's five read replicas. Steps in [the public replica](public-replica.md#production). |
| Reader replica | One read replica with a private endpoint in the reader service's virtual network. |
| Reporting replica | One read replica with `max_standby_streaming_delay = -1` and `hot_standby_feedback = off`. It can be a cascading replica of another replica, to keep its load off the primary's WAL senders. |

Each replica has its own server name, which maps directly to `OPENXCMS_REPLICA_URL`, `OPENXCMS_PUBLIC_URL`, `OPENXCMS_EXTERNAL_URL`, and the reporting URL. Flexible server's **virtual endpoints** give a writer name and one reader name. That single reader name suits only the workspace pool, not the specialized replicas. A primary has at most five direct replicas. The pool above uses four, since the public replica is a subscriber, not a read replica. Add more as cascading replicas.

Azure HorizonDB, a newer PostgreSQL service with shared storage, is Azure's counterpart to Aurora. The same caution applies as for [Aurora](cloud-aws.md#aurora-postgresql): prove the read-your-own-write wait on it before relying on it.

## The queue database

The queue database is its own flexible server with **zone-redundant high availability**, never a database on the primary's server. High availability gives the synchronous standby that durable acknowledgement needs, and `synchronous_commit = on` stays set. It needs `LISTEN`/`NOTIFY` and advisory locks, so the processor and the API connect directly, not through PgBouncer. The queue is on the path of every write, so alert on its oldest-command age per partition and on its storage.

## Annotation databases

Each organization's annotation database is its own flexible server, from the migrations in `migrations/annotation/`. It has its own Key Vault secret, customer-managed key, backups, and retention.

- Attorney offices share one annotation database and one `cmd/counsel` service, unless an office asks for its own ([ADR 0059](adr/0059-attorney-offices.md)). The service reaches that database, the reader replica, and the queue database's sessions.
- The court's annotation database is sized like the queue database.
- The judges have one of their own ([ADR 0065](adr/0065-judges-bench.md)), reached only by the API, with its own credentials and key. Few people should be able to restore its backups.
- A law firm or agency with few users can use the **Burstable** tier. A firm that holds its own database can run it in its own subscription and grant the API's managed identity access to that one secret.
- The API opens a connection only to the signed-in user's organization's database. Keep a table of organization → Key Vault secret in the API's configuration, never in the court record.

## Documents

| Need | Blob Storage |
| --- | --- |
| Write once, by SHA-256 | A container with **version-level immutability** and a time-based retention policy, locked once tested. The blob name is the digest. Legal holds cover litigation holds. |
| Staged uploads | A separate container without an immutability policy, with a lifecycle rule that deletes blobs the filing never used. |
| Encryption | A customer-managed key in Key Vault. Public access disabled, private endpoint only. |
| Access | Only the API (staging, downloads after the disclosure check) and the processor have role assignments. Downloads use short-lived user delegation SAS tokens, issued after the access check and its audit command. |

A locked time-based retention policy cannot be shortened. How destruction orders remove bytes is still an open decision. Decide it before locking the policy.

## Network and edge

- **Azure Front Door** serves the generated static files from Blob Storage or Static Web Apps and routes `/workspace/api/` to the API's ingress. Its **Web Application Firewall** policy filters requests. Front Door and the Container Apps ingress both carry websockets.
- **Virtual network**: the databases use private access (virtual network integration) or private endpoints, with no public address. Private endpoints serve Blob Storage and Key Vault.
- The public portal and the reader service can run in separate virtual networks or subscriptions. Each reaches only its own replica.

## Identity and secrets

- Staff, attorneys, and the public sign in with OIDC ([authentication](authentication.md)). **Microsoft Entra ID** suits court staff, often already in the state's tenant. **Microsoft Entra External ID** suits attorneys and the public. A state may use another provider. MFA is required for staff and attorneys, through Conditional Access.
- Services authenticate with **managed identities**. Database credentials live in **Key Vault**, or are replaced by Microsoft Entra authentication for PostgreSQL.
- Customer-managed keys in Key Vault encrypt the databases and Blob Storage. Each annotation database has its own key.

## Observability

- Each service exports OpenTelemetry traces to **Application Insights**, through the Azure Monitor OpenTelemetry exporter or an OpenTelemetry Collector. The correlation ID travels as before.
- **Azure Monitor managed service for Prometheus** scrapes the API's internal `/metrics`: oldest command age per partition, dead commands, replica lag (per replica), undelivered message age, and read wait. **Azure Managed Grafana** displays them.
- **Log Analytics** keeps service logs, which never hold case data or personal data. Alert rules page on dead commands, replica lag, and queue age.

## Backup and recovery

- Automated backups with point-in-time recovery on the primary, the queue database, and every annotation database, with **geo-redundant backup** to the paired region.
- A cross-region read replica of the primary can be promoted in a regional outage. Blob Storage uses geo-zone-redundant storage, or object replication, and **Azure Backup** for blobs (vaulted backup).
- The queue database's recovery point must match the primary's. A command acknowledged but lost from the queue is a lost filing. Test promotion of both together ([operations](operations.md#open-work-before-enabling-production-writes)).

## Compliance

- Guardianship and probate records are confidential but are not criminal justice information. A criminal deployment must meet the FBI CJIS Security Policy. Run it in **Azure Government** under the state's CJIS agreement with Microsoft.
- Azure services hold FedRAMP authorizations. Check each service above against the state's required level before using it.

## From development to Azure

| Development | Azure |
| --- | --- |
| `scripts/dev-db.sh` clusters on ports 5433–5437 | Flexible servers, one per role |
| `OPENXCMS_PRIMARY_URL` | The primary server, in the processor's Key Vault secret only |
| `OPENXCMS_REPLICA_URL` | The workspace replicas |
| `OPENXCMS_PUBLIC_URL` | The public replica server |
| `OPENXCMS_EXTERNAL_URL` | The reader replica |
| `OPENXCMS_QUEUE_*_URL` | The queue database, one role per service |
| `OPENXCMS_JUDGES_URL` | The judges' annotation database. Without it there is no bench. |
| `OPENXCMS_ANNOTATION_URL` | The court's annotation database. Other organizations' come from the organization table. |
| Write-once object store directory | The immutable Blob Storage container |
| nginx in front of `../websites/openxcms` | Front Door in front of Blob Storage and the API's ingress |
| `cmd/migrate` | A Container Apps job run once per release. Only the processor's deployment runs primary migrations. |
