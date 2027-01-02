# Mapping the architecture to AWS

This page maps each part of the [architecture](architecture.html) to Amazon Web Services. It is a guide for a state that deploys OPEN x CMS on AWS, not a decision: a state chooses its cloud, and its deployment records the choice. The binding rules still apply wherever the system runs:

- **One writer.** Only the command processor connects to the primary ([ADR 0002](adr/0002-command-processor-owns-the-primary.md)).
- **A PostgreSQL queue, no broker.** Commands go to a separate PostgreSQL queue database ([ADR 0003](adr/0003-postgresql-command-queue.md)). Amazon SQS, Amazon MQ, and Kinesis do not replace it without a new ADR.
- **Every read from a replica**, each replica with one job ([ADR 0037](adr/0037-specialized-read-replicas.md)), and a read after a command waits for its commit LSN ([ADR 0036](adr/0036-postgresql-19.md)).
- **Write-once document bytes**, and **an annotation database per organization** ([ADR 0018](adr/0018-annotation-databases.md)).

## At a glance

| Part | AWS | Notes |
| --- | --- | --- |
| `cmd/api`, `cmd/processor`, `cmd/delivery`, `cmd/reader` | Amazon ECS on AWS Fargate (or Amazon EKS) | Long-running containers. Not Lambda: see [goroutines and Lambda](#goroutines-and-lambda). |
| Scheduled and event-driven jobs | AWS Lambda, Amazon EventBridge Scheduler | Purging processed commands, scanning staged uploads, rebuilding static sites. |
| Primary, synchronous standby | Amazon RDS for PostgreSQL Multi-AZ, or Amazon Aurora PostgreSQL | See [the court record database](#the-court-record-database). |
| Read replicas (workspace, reader, reporting) | RDS read replicas, or Aurora replicas behind custom endpoints | One replica per job. |
| Public replica | A separate RDS for PostgreSQL instance, subscribed by logical replication | Holds only the public projection ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)). |
| Queue database | Its own RDS for PostgreSQL Multi-AZ instance | Separate from the primary, `synchronous_commit = on`. |
| Annotation databases | One RDS instance per organization; Aurora Serverless v2 for small ones | Own credentials, keys, and backups. |
| Document bytes | Amazon S3 with Object Lock | Staged uploads in a separate bucket without lock. |
| Static front ends (workspace, forms, portal, binder, home page) | Amazon S3 behind Amazon CloudFront | Generated files only. |
| HTTPS and `wss://` | Application Load Balancer, AWS WAF, AWS Certificate Manager | ALB passes websockets through. |
| Sign-in (OIDC) | The state's identity provider, or Amazon Cognito | Choosing the provider is an open decision. |
| Secrets and keys | AWS Secrets Manager, AWS KMS | A key per annotation database. |
| Traces and metrics | AWS Distro for OpenTelemetry, AWS X-Ray, Amazon Managed Service for Prometheus, Amazon CloudWatch | |
| Notices by email or text | Amazon SES, AWS End User Messaging | Sent only by the delivery worker. |
| Backup and recovery | Automated backups with point-in-time recovery, AWS Backup, cross-region copies | |
| Criminal justice information | AWS GovCloud (US) | CJIS Security Policy. |

## The Go services

`cmd/api`, `cmd/processor`, `cmd/delivery`, and `cmd/reader` run as ECS services on Fargate, each its own task definition, IAM task role, and security group. EKS works as well for a state that already runs Kubernetes. The images are static Go binaries.

| Service | Placement | Scaling |
| --- | --- | --- |
| API | Private subnets behind the ALB. Reaches the queue database, the workspace and public replicas, and the court's annotation database. | On CPU and open websocket count. The ALB must keep idle websockets open longer than the API's heartbeat. |
| Processor | Private subnets with the only route to the primary. Its security group is the only one the primary's security group admits. | Two or more tasks. Partition advisory locks share the work, so more tasks than partitions add nothing. |
| Delivery | Private subnets with egress through a NAT gateway with fixed addresses that partners can allow. | On undelivered message age. |
| Reader service | Its own VPC or account, reaching only the reader replica (through AWS PrivateLink or VPC peering). | On request rate. |

Code review enforces that only `cmd/processor` constructs a primary connection. On AWS, the network enforces it as well: no other security group can reach the primary, and the primary's credentials are a Secrets Manager secret that only the processor's task role may read.

### Goroutines and Lambda

Inside each service the work runs in goroutines: one per partition lease in the processor, one per websocket in the API, a pool of senders in delivery. It is tempting to map each goroutine to a Lambda function. For the core services that does not work:

- **The processor holds state between commands.** It keeps a partition's advisory lock on one queue database session, listens for `NOTIFY` on another, and relies on that session to fence a stale worker. A Lambda invocation lasts at most 15 minutes and is frozen between invocations. A frozen worker keeps its session, and with it a lock it is no longer using, or loses the session and with it the ordering guarantee.
- **The API holds websockets.** The outcome of a command reaches the browser over the connection that the API instance holds, woken by `LISTEN` on the queue database. API Gateway WebSocket APIs with Lambda would move connection state into a separate store and add a hop to the 1-second outcome budget.
- **Connections cost more than the work.** Each invocation would open new PostgreSQL sessions. RDS Proxy cannot help, because advisory locks and `LISTEN` pin a session to one client.

Lambda fits work with no session, run on a schedule or an event:

| Job | Trigger |
| --- | --- |
| Purge processed command rows after the retention window | EventBridge Scheduler |
| Scan a staged upload for malware and check its SHA-256 before the filing that uses it | S3 event on the staging bucket |
| Rebuild the binder, the portal, or the home page | CodeBuild or a deployment pipeline, not a running service |
| Alert on dead commands or replica lag | CloudWatch alarm → Amazon SNS |

The delivery worker could run as a scheduled Lambda that claims a batch with `SKIP LOCKED`, but it would lose the `LISTEN` wake-up and add up to a minute of latency. Keep it a container unless that latency is acceptable.

## The court record database

[ADR 0036](adr/0036-postgresql-19.md) requires PostgreSQL 19, because the read-your-own-write wait uses `WAIT FOR LSN` on the replica. At the time of writing, AWS offers PostgreSQL 19 only in the RDS Database Preview Environment, not for production. Until it is generally available, a deployment either runs PostgreSQL 19 on Amazon EC2 or records an ADR that allows an earlier version with a polling fallback in `store.Replica.WaitFor` (`pg_last_wal_replay_lsn()`).

There are two managed choices.

### RDS for PostgreSQL (closest to the design)

| Role | RDS |
| --- | --- |
| Primary + synchronous standby | A **Multi-AZ DB instance**. The standby in a second Availability Zone receives every write synchronously, takes no reads, and is promoted on failure, which is what [ADR 0037](adr/0037-specialized-read-replicas.md) asks of the standby. |
| Workspace replicas | Two RDS read replicas in different Availability Zones, `max_standby_streaming_delay` low. The API lists both. |
| Public replica | A separate RDS instance, not a read replica, that subscribes to the primary's `openxcms_public` publication. Set `rds.logical_replication = 1` in the primary's parameter group (a reboot), grant `rds_replication` to `openxcms_publication`, and set `max_slot_wal_keep_size`. Steps in [the public replica](public-replica.md#production). |
| Reader replica | One read replica, reachable from the reader service's VPC through PrivateLink. |
| Reporting replica | One read replica with `max_standby_streaming_delay = -1` and `hot_standby_feedback = off`, in its own parameter group. |

The other RDS read replicas are PostgreSQL streaming replicas, so `WAIT FOR LSN`, `pg_last_wal_replay_lsn()`, and the replica-lag metric work as in development. Each replica has its own endpoint, which maps directly to `OPENXCMS_REPLICA_URL`, `OPENXCMS_PUBLIC_URL`, `OPENXCMS_EXTERNAL_URL`, and the reporting URL. A **Multi-AZ DB cluster** (one writer, two readable standbys) also works, but its standbys are its failover targets: do not route reads to them, or a report can slow commits.

### Aurora PostgreSQL

Aurora replaces streaming replication with a shared storage volume that keeps six copies across three Availability Zones. A commit is acknowledged after a quorum of the copies has it, so acknowledged writes survive the loss of an Availability Zone without a synchronous standby, and Aurora fences the old writer when it fails over.

| Role | Aurora |
| --- | --- |
| Primary | The writer instance. |
| Standby | A reader in promotion tier 0 that belongs to no custom endpoint, so it takes no reads and is the first to be promoted. |
| Workspace, public, reader, reporting | Readers grouped by **custom endpoints**, one per job. Readers have their own instance classes and parameter groups. |
| Reporting, alternatively | An Aurora clone, refreshed on a schedule, for exports that may lag by hours. |

Aurora readers do not replay the write-ahead log as a streaming standby does. Before choosing Aurora, verify that `WAIT FOR LSN` and `pg_last_wal_replay_lsn()` give a meaningful answer on an Aurora reader. If they do not, `store.Replica.WaitFor` needs an Aurora implementation, for example one based on `aurora_replica_status()`, and the change needs an ADR and the replica-lag tests in `tests/integration`. Aurora also follows community PostgreSQL major versions later than RDS does.

Choose RDS to run the design as it is tested today. Choose Aurora for faster failover and storage that grows on its own, after the read-your-own-write wait is proven on it.

## The queue database

The queue database is its own RDS for PostgreSQL **Multi-AZ** instance, never a schema on the primary. Multi-AZ gives the synchronous standby that durable acknowledgement needs, and `synchronous_commit = on` stays set in its parameter group. It needs `LISTEN`/`NOTIFY` and advisory locks, which RDS supports. Connect the processor and the API directly, not through RDS Proxy. The queue is on the path of every write, so alarm on its oldest-command age per partition and on its free storage.

## Annotation databases

Each organization's annotation database is its own RDS instance, from the migrations in `migrations/annotation/`. It has its own Secrets Manager secret, KMS key, backup plan, and retention.

- Attorney offices share one annotation database and one `cmd/counsel` service, unless an office asks for its own ([ADR 0059](adr/0059-attorney-offices.md)). The service reaches that database, the reader replica, and the queue database's sessions.
- The court's annotation database is sized like the queue database.
- The judges have one of their own ([ADR 0065](adr/0065-judges-bench.md)), reached only by the API, with its own credentials and key. Few people should be able to restore its backups.
- A law firm or agency with few users can use **Aurora Serverless v2**, which can scale to zero when idle. A firm that holds its own database can run it in its own AWS account and grant the API's role access to that one secret.
- The API opens a connection only to the signed-in user's organization's database. Keep a table of organization → secret ARN in the API's configuration, never in the court record.

## Documents

| Need | S3 |
| --- | --- |
| Write once, by SHA-256 | A bucket with versioning and **Object Lock**. The key is the digest. The retention mode and period follow the court's retention schedule. |
| Staged uploads | A separate bucket without Object Lock, with a lifecycle rule that expires objects the filing never used. |
| Encryption | SSE-KMS with the court's key. Block all public access. |
| Access | Only the API (staging, downloads after the disclosure check) and the processor (sealing references) have IAM permissions. Downloads use short-lived presigned URLs, issued after the access check and its audit command. |

Object Lock in compliance mode cannot be shortened, even by the account's root user. How destruction orders remove bytes is still an open decision. Decide it before choosing between compliance and governance mode.

## Network and edge

- **CloudFront** serves the generated static files from S3 (origin access control) and routes `/workspace/api/` to the ALB. Generated front ends and the binder are static and need no server.
- **ALB** terminates TLS with an ACM certificate and passes websocket upgrades to the API. **AWS WAF** sits on CloudFront.
- **VPC**: the databases are in private subnets with no internet route. VPC endpoints serve S3, Secrets Manager, KMS, and CloudWatch, so traffic stays off the internet.
- The public portal and the reader service can run in separate VPCs or accounts. Each reaches only its own replica.

## Identity and secrets

- Staff, attorneys, and the public sign in with OIDC ([authentication](authentication.md)). The state's existing provider is usually the right one. Amazon Cognito user pools can serve as the provider, or broker the state's provider. MFA is required for staff and attorneys.
- Services authenticate with IAM task roles. Database passwords live in Secrets Manager with rotation. RDS IAM database authentication is optional.
- KMS keys encrypt RDS, S3, and the secrets. Each annotation database has its own key.

## Observability

- Each service exports OpenTelemetry traces to an **AWS Distro for OpenTelemetry** collector, sidecar or daemon, which sends them to **AWS X-Ray**. The correlation ID travels as before.
- **Amazon Managed Service for Prometheus** scrapes the API's internal `/metrics`: oldest command age per partition, dead commands, replica lag (per replica), undelivered message age, and read wait. **Amazon Managed Grafana** displays them.
- **CloudWatch Logs** keeps service logs, which never hold case data or personal data. CloudWatch alarms page on dead commands, replica lag, and queue age.

## Backup and recovery

- Automated backups with point-in-time recovery on the primary, the queue database, and every annotation database. **AWS Backup** copies them to a second region and a separate account.
- The primary, its replicas, and S3 can be copied to a second region: a cross-region read replica (RDS) or an **Aurora Global Database**, and **S3 Replication** of the locked bucket.
- The queue database's recovery point must match the primary's. A command acknowledged but lost from the queue is a lost filing. Test promotion of both together ([operations](operations.md#open-work-before-enabling-production-writes)).

## Compliance

- Guardianship and probate records are confidential but are not criminal justice information. A criminal deployment must meet the FBI CJIS Security Policy. Run it in **AWS GovCloud (US)** under the state's CJIS agreement with AWS.
- AWS services hold FedRAMP authorizations. Check each service above against the state's required level before using it.

## From development to AWS

| Development | AWS |
| --- | --- |
| `scripts/dev-db.sh` clusters on ports 5433–5437 | RDS or Aurora instances, one per role |
| `OPENXCMS_PRIMARY_URL` | The writer endpoint, in the processor's secret only |
| `OPENXCMS_REPLICA_URL` | The workspace replicas (or Aurora custom endpoint) |
| `OPENXCMS_PUBLIC_URL` | The public replica instance |
| `OPENXCMS_EXTERNAL_URL` | The reader replica |
| `OPENXCMS_QUEUE_*_URL` | The queue database, one role per service |
| `OPENXCMS_JUDGES_URL` | The judges' annotation database. Without it there is no bench. |
| `OPENXCMS_ANNOTATION_URL` | The court's annotation database. Other organizations' come from the organization table. |
| Write-once object store directory | The S3 Object Lock bucket |
| nginx in front of `../websites/openxcms` | CloudFront in front of S3 and the ALB |
| `cmd/migrate` | An ECS task run once per release. Only the processor's deployment runs primary migrations. |
