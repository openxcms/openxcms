#!/usr/bin/env bash
# Development databases (ADR 0021): six local PostgreSQL clusters, each its
# own instance as in production, plus a write-once object store directory.
#
#   primary     127.0.0.1:5433  the court record; only the processor writes it
#   replica     127.0.0.1:5434  a streaming replica of the primary; staff reads
#   queue       127.0.0.1:5435  the queue database (ADR 0003)
#   annotation  127.0.0.1:5436  the court's annotation database (ADR 0018), and
#                               the one attorney offices share (ADR 0059),
#                               and the judges' own (ADR 0065)
#   public      127.0.0.1:5437  the public replica (ADR 0040): only the public
#                               projection's tables and columns, by logical
#                               replication from the primary; the portal's reads
#   config      127.0.0.1:5438  the configuration database "config" (ADR 0041):
#                               settings and their history for /config/
#
# Usage: scripts/dev-db.sh create|start|stop|status|env|migrate|upgrade|destroy --yes
#
#   create   create what is missing, start everything, set roles and
#            passwords, apply every migration set, and write the env file
#   migrate  apply new migrations to running clusters
#   env      print the env file: source it before tests or the processor
#   upgrade  move the clusters to this PostgreSQL major version: pg_upgrade
#            the primary, queue, and annotation databases (copying, so the
#            old clusters are kept in $DATA/pg<old>), then rebuild the replica
#            and the public replica
#   destroy  stop the clusters and delete their data (needs --yes)
#
# Run as root: the clusters run as the postgres user, and the env file with
# the generated passwords is readable by root only. Needs PostgreSQL 19,
# from the PostgreSQL apt repository (apt-get install postgresql-19; ADR
# 0036), and Go. Development only: never use these
# roles, passwords, or settings for court data.
set -euo pipefail

PG_MAJOR=19
PGBIN=${PGBIN:-/usr/lib/postgresql/$PG_MAJOR/bin}
DATA=${OPENXCMS_DB_DATA:-/var/lib/postgresql/openxcms}
STATE=${OPENXCMS_DEV_STATE:-/var/lib/openxcms}
ENVFILE=$STATE/dev-db.env
OBJECTS=$STATE/objects
OFFICE_FILES=$STATE/offices
SOCK=/var/run/postgresql
ROOT=$(cd "$(dirname "$0")/.." && pwd)

declare -A PORT=([primary]=5433 [replica]=5434 [queue]=5435 [annotation]=5436 [public]=5437 [config]=5438)
CLUSTERS=(primary replica queue annotation public config)

die() { echo "dev-db: $*" >&2; exit 1; }
as_pg() { runuser -u postgres -- "$@"; }
psql_su() { # cluster, then psql arguments; as the postgres superuser over the socket
  local c=$1; shift
  as_pg "$PGBIN/psql" -X -q -v ON_ERROR_STOP=1 -h "$SOCK" -p "${PORT[$c]}" "$@"
}
running() { as_pg "$PGBIN/pg_ctl" -D "$DATA/$1" status >/dev/null 2>&1; }

[ "$(id -u)" = 0 ] || die "run as root"
[ -x "$PGBIN/initdb" ] || die "PostgreSQL $PG_MAJOR is not installed (apt-get install postgresql-$PG_MAJOR)"

# Passwords persist in the env file, so re-running create keeps them.
ROLES=(openxcms_migrate openxcms_processor openxcms_reader openxcms_reporting openxcms_api openxcms_delivery openxcms_replication openxcms_test openxcms_public openxcms_external openxcms_reader_api openxcms_publication openxcms_config openxcms_office openxcms_judges)
load_env() { # read saved passwords, and generate any missing, in this shell
  if [ -f "$ENVFILE" ]; then set -a; . "$ENVFILE"; set +a; fi
  local r var
  for r in "${ROLES[@]}"; do
    var="PW_${r^^}"
    if [ -z "${!var:-}" ]; then printf -v "$var" '%s' "$(openssl rand -hex 24)"; fi
  done
}
pw() { local var="PW_${1^^}"; printf '%s' "${!var:?no password for $1}"; }

start_one() {
  running "$1" && return
  local v; v=$(cat "$DATA/$1/PG_VERSION")
  [ "$v" = "$PG_MAJOR" ] || die "$1 is a PostgreSQL $v cluster; run: scripts/dev-db.sh upgrade"
  as_pg "$PGBIN/pg_ctl" -D "$DATA/$1" -l "$DATA/$1.log" -w -t 60 start >/dev/null
  echo "started $1 on ${PORT[$1]}"
}

init_one() { # a fresh cluster with our settings: cluster [directory]
  local c=$1 dir=${2:-$DATA/$1}
  [ -f "$dir/PG_VERSION" ] && return
  as_pg "$PGBIN/initdb" -D "$dir" -U postgres --auth-local=peer --auth-host=scram-sha-256 \
    --encoding=UTF8 --locale=C.UTF-8 --data-checksums >/dev/null
  cat >>"$dir/postgresql.conf" <<EOF

# OPEN x CMS development ($c)
port = ${PORT[$c]}
listen_addresses = '127.0.0.1'
unix_socket_directories = '$SOCK'
password_encryption = scram-sha-256
synchronous_commit = on
wal_level = $( [ "$c" = primary ] && echo logical || echo replica )
max_wal_senders = 10
EOF
  if [ "$c" = public ]; then # the public replica's subscription and its table copies
    printf 'max_logical_replication_workers = 8\nmax_worker_processes = 16\n' >>"$dir/postgresql.conf"
  fi
  echo "initialized $c"
}

init_replica() {
  [ -f "$DATA/replica/PG_VERSION" ] && return
  as_pg env PGPASSWORD="$(pw openxcms_replication)" \
    "$PGBIN/pg_basebackup" -h 127.0.0.1 -p "${PORT[primary]}" -U openxcms_replication \
    -D "$DATA/replica" -R -X stream --checkpoint=fast >/dev/null
  printf '\n# OPEN x CMS development (replica)\nport = %s\nhot_standby = on\n' "${PORT[replica]}" >>"$DATA/replica/postgresql.conf"
  echo "initialized replica from primary"
}

role() { # cluster role [attributes]
  local c=$1 r=$2 attrs=${3:-}
  psql_su "$c" -d postgres -c "DO \$\$ BEGIN
      IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '$r') THEN CREATE ROLE $r LOGIN $attrs; END IF;
    END \$\$;" -c "ALTER ROLE $r LOGIN $attrs PASSWORD '$(pw "$r")'"
}

database() { # cluster database owner
  local c=$1 db=$2 owner=$3
  if ! psql_su "$c" -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname = '$db'" | grep -q 1; then
    psql_su "$c" -d postgres -c "CREATE DATABASE $db OWNER $owner"
  fi
  psql_su "$c" -d "$db" -c "REVOKE ALL ON DATABASE $db FROM PUBLIC" -c "REVOKE CREATE ON SCHEMA public FROM PUBLIC" \
    -c "ALTER SCHEMA public OWNER TO $owner"
}

# The primary publishes the public projection by logical replication (ADR
# 0040). Clusters made before it need wal_level = logical and more WAL
# senders; the standby must allow at least as many senders as the primary,
# so it changes first. Each restarts once.
ensure_logical() {
  if [ "$(psql_su primary -d postgres -tAc 'SHOW wal_level')" != logical ]; then
    if [ -f "$DATA/replica/PG_VERSION" ] && ! grep -q '^max_wal_senders = 10' "$DATA/replica/postgresql.conf"; then
      printf '\n# OPEN x CMS development (ADR 0040)\nmax_wal_senders = 10\n' >>"$DATA/replica/postgresql.conf"
      if running replica; then as_pg "$PGBIN/pg_ctl" -D "$DATA/replica" -l "$DATA/replica.log" -m fast -w restart >/dev/null; fi
    fi
    psql_su primary -d postgres -c "ALTER SYSTEM SET wal_level = logical" -c "ALTER SYSTEM SET max_wal_senders = 10"
    as_pg "$PGBIN/pg_ctl" -D "$DATA/primary" -l "$DATA/primary.log" -m fast -w restart >/dev/null
    echo "restarted primary with wal_level = logical"
  fi
  # The publication role may stream the publication only, never take a
  # physical copy of the whole primary (logical replication connections do
  # not match "replication" lines, so this line stops only physical ones).
  local hba=$DATA/primary/pg_hba.conf line='host replication openxcms_publication all reject'
  if ! grep -qxF "$line" "$hba"; then
    as_pg sed -i "1i $line" "$hba"
    psql_su primary -d postgres -tAc "SELECT pg_reload_conf()" >/dev/null
  fi
}

# The public replica: its cluster, roles, and databases.
ensure_public() {
  ensure_logical
  role primary openxcms_publication REPLICATION
  init_one public
  start_one public
  role public openxcms_migrate; role public openxcms_test; role public openxcms_public
  # Making a subscription needs pg_create_subscription (PostgreSQL 16+).
  psql_su public -d postgres -c "GRANT pg_create_subscription TO openxcms_migrate, openxcms_test"
  database public openxcms_public openxcms_migrate
  database public openxcms_test openxcms_test
}

# The configuration database (ADR 0041): its cluster, roles, and database.
ensure_config() {
  init_one config
  start_one config
  role config openxcms_migrate; role config openxcms_test; role config openxcms_config
  database config config openxcms_migrate
  database config openxcms_test openxcms_test
}

# The annotation database attorney offices share (ADR 0059). An office with a
# service of its own has a database like it, elsewhere.
ensure_offices() {
  role annotation openxcms_office
  database annotation openxcms_annotation_offices openxcms_migrate
}

# The office service reads and writes the offices' tables and nothing else.
# Row security keeps each office to itself; what an office has logged,
# received, or stored may not be rewritten.
grants_offices() {
  psql_su annotation -d openxcms_annotation_offices \
    -c "GRANT CONNECT ON DATABASE openxcms_annotation_offices TO openxcms_office" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_office" \
    -c "REVOKE ALL ON ALL TABLES IN SCHEMA public FROM openxcms_office" \
    -c "DO \$\$ DECLARE t text; BEGIN
          FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND (tablename = 'office' OR tablename LIKE 'office\\_%') LOOP
            EXECUTE format('GRANT SELECT, INSERT ON %I TO openxcms_office', t);
            IF t NOT IN ('office', 'office_activity', 'office_custody', 'office_document_version', 'office_note', 'office_note_seen') THEN
              EXECUTE format('GRANT UPDATE ON %I TO openxcms_office', t);
            END IF;
          END LOOP; END \$\$;" \
    -c "GRANT UPDATE (next_matter, next_receipt) ON office TO openxcms_office" \
    -c "GRANT DELETE ON office_note, office_note_seen TO openxcms_office" \
    -c "GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO openxcms_office"
}

# The judges' annotation database (ADR 0065): a role and a database of its
# own, so the court staff's annotations and the judges' never meet.
ensure_judges() {
  role annotation openxcms_judges
  database annotation openxcms_annotation_judges openxcms_migrate
}

# Row security keeps each bench to its judge and those the judge lets in.
grants_judges() {
  psql_su annotation -d openxcms_annotation_judges \
    -c "GRANT CONNECT ON DATABASE openxcms_annotation_judges TO openxcms_judges" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_judges" \
    -c "REVOKE ALL ON ALL TABLES IN SCHEMA public FROM openxcms_judges" \
    -c "DO \$\$ DECLARE t text; BEGIN
          FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'judge\\_%' AND tablename NOT IN ('judge_base', 'judge_paper') LOOP
            EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO openxcms_judges', t);
          END LOOP; END \$\$;"
}

# The publication role's connection string to a primary database, for a
# subscription.
publication_source() { # database
  printf 'host=127.0.0.1 port=%s dbname=%s user=openxcms_publication password=%s sslmode=disable' "${PORT[primary]}" "$1" "$(pw openxcms_publication)"
}

url() { # role cluster database
  printf 'postgres://%s:%s@127.0.0.1:%s/%s?sslmode=disable' "$1" "$(pw "$1")" "${PORT[$2]}" "$3"
}

migrate() { # set cluster database [migrate flags]
  local set=$1 c=$2 db=$3; shift 3
  (cd "$ROOT" && go run ./cmd/migrate -set "$set" -url "$(url openxcms_migrate "$c" "$db")" "$@" | tail -n 1)
}

grants() {
  # Primary: the processor reads and writes every table; readers only read
  # (they use the replica, where the same roles exist).
  psql_su primary -d openxcms_primary \
    -c "GRANT CONNECT ON DATABASE openxcms_primary TO openxcms_processor, openxcms_reader" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_processor, openxcms_reader" \
    -c "GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO openxcms_processor" \
    -c "GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO openxcms_processor" \
    -c "GRANT SELECT ON ALL TABLES IN SCHEMA public TO openxcms_reader" \
    -c "DO \$\$ DECLARE t text; BEGIN
          -- The record's history is append-only, even for the processor.
          FOREACH t IN ARRAY ARRAY['audit_entry', 'case_event', 'command_receipt', 'document_version', 'filing_document',
                                    'obligation', 'payment', 'waiver_scope', 'ledger_transaction', 'ledger_entry', 'party_notice', 'service_record',
                                    'civil_judgment_payment', 'criminal_count_change', 'criminal_plea', 'criminal_arrest', 'access_change'] LOOP
            IF to_regclass('public.' || t) IS NOT NULL THEN
              EXECUTE format('REVOKE UPDATE, DELETE ON %I FROM openxcms_processor', t);
            END IF;
          END LOOP; END \$\$;"
  # The public API's role reads the public projection and nothing else (ADR 0028).
  psql_su primary -d openxcms_primary \
    -c "GRANT CONNECT ON DATABASE openxcms_primary TO openxcms_public" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_public" \
    -c "REVOKE ALL ON ALL TABLES IN SCHEMA public FROM openxcms_public" \
    -c "DO \$\$ DECLARE t text; BEGIN
          FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'public\\_%' LOOP
            EXECUTE format('GRANT SELECT ON %I TO openxcms_public', t);
          END LOOP; END \$\$;"
  # The external reader service's role calls the external_* functions and
  # reads nothing else (ADR 0030).
  psql_su primary -d openxcms_primary \
    -c "GRANT CONNECT ON DATABASE openxcms_primary TO openxcms_external" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_external" \
    -c "REVOKE ALL ON ALL TABLES IN SCHEMA public FROM openxcms_external" \
    -c "DO \$\$ DECLARE f regprocedure; BEGIN
          FOR f IN SELECT p.oid::regprocedure FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
                   WHERE n.nspname = 'public' AND p.proname LIKE 'external\\_%' LOOP
            EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO openxcms_external', f);
          END LOOP; END \$\$;"
  # Queue: the API appends commands and reads outcomes; the processor
  # claims, records outcomes, and purges finished commands.
  psql_su queue -d openxcms_queue \
    -c "GRANT CONNECT ON DATABASE openxcms_queue TO openxcms_api, openxcms_processor" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_api, openxcms_processor" \
    -c "GRANT SELECT ON command, command_status, command_partition TO openxcms_api, openxcms_processor" \
    -c "GRANT INSERT ON command, command_status TO openxcms_api" \
    -c "GRANT UPDATE (next_seq) ON command_partition TO openxcms_api" \
    -c "GRANT UPDATE ON command_status TO openxcms_processor" \
    -c "GRANT UPDATE (owner_generation) ON command_partition TO openxcms_processor" \
    -c "GRANT DELETE ON command TO openxcms_processor" \
    -c "GRANT SELECT, INSERT, UPDATE ON delivery, delivery_attempt TO openxcms_processor" \
    -c "GRANT SELECT ON delivery TO openxcms_api" \
    -c "DO \$\$ BEGIN
          -- Signed-in sessions, the API's alone (ADR 0029).
          IF to_regclass('public.web_session') IS NOT NULL THEN
            GRANT SELECT, INSERT, UPDATE, DELETE ON web_session, oidc_signin TO openxcms_api;
          END IF; END \$\$;" \
    -c "GRANT CONNECT ON DATABASE openxcms_queue TO openxcms_delivery" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_delivery" \
    -c "GRANT SELECT, UPDATE ON delivery TO openxcms_delivery" \
    -c "GRANT SELECT, INSERT ON delivery_attempt TO openxcms_delivery"
  # The external reader service keeps its sessions and enqueues read audits,
  # and row security lets it see and add audit.read commands only (ADR 0030).
  psql_su queue -d openxcms_queue \
    -c "GRANT CONNECT ON DATABASE openxcms_queue TO openxcms_reader_api" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_reader_api" \
    -c "GRANT SELECT, INSERT, UPDATE, DELETE ON web_session, oidc_signin TO openxcms_reader_api" \
    -c "GRANT SELECT, INSERT ON command, command_status TO openxcms_reader_api" \
    -c "GRANT SELECT, UPDATE (next_seq) ON command_partition TO openxcms_reader_api" \
    -c "ALTER TABLE command ENABLE ROW LEVEL SECURITY" \
    -c "DROP POLICY IF EXISTS command_write_path ON command" \
    -c "CREATE POLICY command_write_path ON command TO openxcms_api, openxcms_processor USING (true) WITH CHECK (true)" \
    -c "DROP POLICY IF EXISTS command_read_audits ON command" \
    -c "CREATE POLICY command_read_audits ON command TO openxcms_reader_api USING (command_type = 'audit.read') WITH CHECK (command_type = 'audit.read')"
  # The delivery worker confirms mailed notices: it may submit service.record
  # as the court mail service, and see only those commands (ADR 0032).
  psql_su queue -d openxcms_queue \
    -c "GRANT SELECT, INSERT ON command TO openxcms_delivery" -c "GRANT INSERT ON command_status TO openxcms_delivery" \
    -c "GRANT SELECT, UPDATE (next_seq) ON command_partition TO openxcms_delivery" \
    -c "DROP POLICY IF EXISTS command_mail_service ON command" \
    -c "CREATE POLICY command_mail_service ON command TO openxcms_delivery USING (command_type = 'service.record' AND authority = 'service:mail') WITH CHECK (command_type = 'service.record' AND authority = 'service:mail')"
  # The publication role reads what the publication sends, to copy it to a
  # new subscription, and nothing else (ADR 0040).
  psql_su primary -d openxcms_primary \
    -c "GRANT CONNECT ON DATABASE openxcms_primary TO openxcms_publication" \
    -c "GRANT CONNECT ON DATABASE openxcms_test TO openxcms_publication" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_publication" \
    -c "REVOKE ALL ON ALL TABLES IN SCHEMA public FROM openxcms_publication" \
    -c "DO \$\$ DECLARE t text; BEGIN
          FOR t IN SELECT tablename FROM pg_publication_tables WHERE pubname = 'openxcms_public' AND schemaname = 'public' LOOP
            EXECUTE format('GRANT SELECT ON %I TO openxcms_publication', t);
          END LOOP; END \$\$;"
  # The public replica: the public role reads its tables, which are all
  # there is (ADR 0040).
  psql_su public -d openxcms_public \
    -c "GRANT CONNECT ON DATABASE openxcms_public TO openxcms_public" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_public" \
    -c "GRANT SELECT ON ALL TABLES IN SCHEMA public TO openxcms_public" \
    -c "REVOKE SELECT ON schema_migration FROM openxcms_public"
  # Configuration: the service reads every table and adds changes, but may
  # not rewrite or remove one (ADR 0041).
  psql_su config -d config \
    -c "GRANT CONNECT ON DATABASE config TO openxcms_config" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_config" \
    -c "GRANT SELECT, INSERT, UPDATE ON config_item, config_value TO openxcms_config" \
    -c "GRANT SELECT, INSERT, UPDATE (next_run, last_sent, retry_at) ON data_schedule TO openxcms_config" \
    -c "GRANT SELECT, INSERT, DELETE ON editor_column, editor_link TO openxcms_config" \
    -c "GRANT SELECT ON editor_backlink TO openxcms_config" \
    -c "GRANT SELECT, INSERT, UPDATE (value) ON editor_attribute TO openxcms_config" \
    -c "GRANT SELECT, INSERT ON editor_design TO openxcms_config" \
    -c "GRANT SELECT, INSERT, UPDATE, DELETE ON editor_draft TO openxcms_config" \
    -c "GRANT SELECT, INSERT ON config_change, report_copy, data_link, integration_revision, integration_run TO openxcms_config" \
    -c "GRANT SELECT, INSERT, UPDATE ON integration_next TO openxcms_config" \
    -c "REVOKE UPDATE, DELETE, TRUNCATE ON config_change, report_copy, data_link, integration_revision, integration_run FROM openxcms_config"
  # Annotation: written directly by the API (ADR 0018).
  psql_su annotation -d openxcms_annotation_court \
    -c "GRANT CONNECT ON DATABASE openxcms_annotation_court TO openxcms_api" \
    -c "GRANT USAGE ON SCHEMA public TO openxcms_api" \
    -c "GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO openxcms_api" \
    -c "DO \$\$ DECLARE t text; BEGIN -- the court keeps no attorney office's work (ADR 0059) and no judge's papers (ADR 0065)
          FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND (tablename = 'office' OR tablename LIKE 'office\\_%' OR tablename LIKE 'judge\\_%') LOOP
            EXECUTE format('REVOKE ALL ON %I FROM openxcms_api', t);
          END LOOP; END \$\$;"
  grants_offices
  grants_judges
}

write_env() {
  install -d -m 700 "$STATE"
  install -d -m 700 "$OBJECTS" "$OFFICE_FILES"
  umask 077
  cat >"$ENVFILE" <<EOF
# Written by scripts/dev-db.sh. Development only; readable by root only.
PW_OPENXCMS_MIGRATE=$(pw openxcms_migrate)
PW_OPENXCMS_PROCESSOR=$(pw openxcms_processor)
PW_OPENXCMS_READER=$(pw openxcms_reader)
PW_OPENXCMS_REPORTING=$(pw openxcms_reporting)
PW_OPENXCMS_API=$(pw openxcms_api)
PW_OPENXCMS_DELIVERY=$(pw openxcms_delivery)
PW_OPENXCMS_REPLICATION=$(pw openxcms_replication)
PW_OPENXCMS_TEST=$(pw openxcms_test)
PW_OPENXCMS_PUBLIC=$(pw openxcms_public)
PW_OPENXCMS_EXTERNAL=$(pw openxcms_external)
PW_OPENXCMS_READER_API=$(pw openxcms_reader_api)
PW_OPENXCMS_PUBLICATION=$(pw openxcms_publication)
PW_OPENXCMS_CONFIG=$(pw openxcms_config)
PW_OPENXCMS_OFFICE=$(pw openxcms_office)
PW_OPENXCMS_JUDGES=$(pw openxcms_judges)
# The processor, and only the processor, connects to the primary (ADR 0002).
OPENXCMS_PRIMARY_URL=$(url openxcms_processor primary openxcms_primary)
OPENXCMS_REPLICA_URL=$(url openxcms_reader replica openxcms_primary)
OPENXCMS_REPORTING_URL=$(url openxcms_reporting replica openxcms_primary)
OPENXCMS_QUEUE_API_URL=$(url openxcms_api queue openxcms_queue)
OPENXCMS_QUEUE_PROCESSOR_URL=$(url openxcms_processor queue openxcms_queue)
OPENXCMS_QUEUE_DELIVERY_URL=$(url openxcms_delivery queue openxcms_queue)
OPENXCMS_ANNOTATION_URL=$(url openxcms_api annotation openxcms_annotation_court)
# The judges' bench, served by the API (ADR 0065).
OPENXCMS_JUDGES_URL=$(url openxcms_judges annotation openxcms_annotation_judges)
# The public API reads the public replica, which holds only the public
# projection (ADR 0040).
OPENXCMS_PUBLIC_URL=$(url openxcms_public public openxcms_public)
# The external reader service (ADR 0030): external_* functions on the
# replica, and its sessions and read audits in the queue database.
OPENXCMS_EXTERNAL_URL=$(url openxcms_external replica openxcms_primary)
OPENXCMS_QUEUE_READER_URL=$(url openxcms_reader_api queue openxcms_queue)
# The attorney office service (ADR 0059): the database offices share, and
# the directory of their files, one folder an office.
OPENXCMS_OFFICES_URL=$(url openxcms_office annotation openxcms_annotation_offices)
OPENXCMS_OFFICE_FILES=$OFFICE_FILES
# The configuration service (ADR 0041).
OPENXCMS_CONFIG_URL=$(url openxcms_config config config)
OPENXCMS_OBJECTS=$OBJECTS
# Integration tests: each test makes and drops its own schema here.
OPENXCMS_TEST_DATABASE_URL=$(url openxcms_test primary openxcms_test)
OPENXCMS_TEST_REPLICA_URL=$(url openxcms_test replica openxcms_test)
OPENXCMS_TEST_QUEUE_URL=$(url openxcms_test queue openxcms_test)
OPENXCMS_TEST_ANNOTATION_URL=$(url openxcms_test annotation openxcms_test)
OPENXCMS_TEST_CONFIG_URL=$(url openxcms_test config openxcms_test)
# The public replica tests subscribe a schema of their own to the primary.
OPENXCMS_TEST_PUBLIC_URL=$(url openxcms_test public openxcms_test)
OPENXCMS_TEST_PUBLICATION_SOURCE='$(publication_source openxcms_test)'
EOF
  echo "wrote $ENVFILE"
}

create() {
  load_env
  install -d -o postgres -g postgres -m 700 "$DATA"
  for c in primary queue annotation; do init_one "$c"; start_one "$c"; done
  role primary openxcms_replication REPLICATION
  init_replica
  start_one replica
  for c in primary queue annotation; do
    role "$c" openxcms_migrate
    role "$c" openxcms_test
    database "$c" openxcms_test openxcms_test
  done
  role primary openxcms_processor; role primary openxcms_reader; role primary openxcms_public; role primary openxcms_external
  role queue openxcms_api; role queue openxcms_processor; role queue openxcms_delivery; role queue openxcms_reader_api
  role annotation openxcms_api
  database primary openxcms_primary openxcms_migrate
  database queue openxcms_queue openxcms_migrate
  database annotation openxcms_annotation_court openxcms_migrate
  ensure_public
  ensure_config
  ensure_offices
  ensure_judges
  # Extensions the primary's migrations use, installed once in public. Tests
  # that migrate schemas at the same time would collide on installing one.
  for db in openxcms_primary openxcms_test; do
    psql_su primary -d "$db" -c "CREATE EXTENSION IF NOT EXISTS btree_gist SCHEMA public"
    psql_su primary -d "$db" -c "CREATE EXTENSION IF NOT EXISTS pg_trgm SCHEMA public"
  done
  write_env
  run_migrations
  echo "ready: source <(scripts/dev-db.sh env)"
}

upgrade() {
  load_env
  local old c
  old=$(cat "$DATA/primary/PG_VERSION" 2>/dev/null) || die "no clusters in $DATA; run create"
  if [ "$old" = "$PG_MAJOR" ]; then echo "already PostgreSQL $PG_MAJOR"; return; fi
  local oldbin=/usr/lib/postgresql/$old/bin keep=$DATA/pg$old
  local ups=(primary queue annotation) # the clusters pg_upgrade carries over
  if [ -f "$DATA/config/PG_VERSION" ]; then ups+=(config); fi
  [ -x "$oldbin/pg_ctl" ] || die "PostgreSQL $old's programs are needed to upgrade (apt-get install postgresql-$old)"
  [ ! -e "$keep" ] || die "$keep exists: an earlier upgrade's clusters; move or remove it"
  # The public replica is made again from the projection, so its
  # subscription and slot go first: a logical slot left on the primary would
  # stop pg_upgrade.
  if as_pg "$oldbin/pg_ctl" -D "$DATA/public" status >/dev/null 2>&1; then
    as_pg "$oldbin/pg_ctl" -D "$DATA/public" -m fast -w stop >/dev/null && echo "stopped public (PostgreSQL $old)"
  fi
  if as_pg "$oldbin/pg_ctl" -D "$DATA/primary" status >/dev/null 2>&1; then
    psql_su primary -d postgres -tAc "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_type = 'logical'" >/dev/null
  fi
  rm -rf "$DATA/public"
  for c in replica primary queue annotation config; do
    if as_pg "$oldbin/pg_ctl" -D "$DATA/$c" status >/dev/null 2>&1; then
      as_pg "$oldbin/pg_ctl" -D "$DATA/$c" -m fast -w stop >/dev/null && echo "stopped $c (PostgreSQL $old)"
    fi
  done
  for c in "${ups[@]}"; do
    rm -rf "$DATA/$c.new"
    init_one "$c" "$DATA/$c.new"
    # pg_upgrade writes its logs and sockets in its working directory.
    (cd "$DATA" && as_pg "$PGBIN/pg_upgrade" -b "$oldbin" -B "$PGBIN" -d "$DATA/$c" -D "$DATA/$c.new" --copy >"$DATA/$c.upgrade.log") ||
      die "pg_upgrade of $c failed; see $DATA/$c.upgrade.log and $DATA/$c.new/pg_upgrade_output.d (the old cluster is untouched)"
    # Its delete_old_cluster.sh names the path the new cluster is about to
    # take: running it would delete live data. Each run writes the script
    # anew, so it goes, and the extension updates are kept per cluster.
    rm -f "$DATA/delete_old_cluster.sh"
    if [ -f "$DATA/update_extensions.sql" ]; then mv "$DATA/update_extensions.sql" "$DATA/$c.update_extensions.sql"; fi
    echo "upgraded $c"
  done
  install -d -o postgres -g postgres -m 700 "$keep"
  for c in "${ups[@]}"; do mv "$DATA/$c" "$keep/$c"; mv "$DATA/$c.new" "$DATA/$c"; done
  # The replica is a copy of the primary: made again from the new one.
  rm -rf "$DATA/replica"
  for c in "${ups[@]}"; do
    start_one "$c"
    if [ -f "$DATA/$c.update_extensions.sql" ]; then # extensions to the new release's versions
      psql_su "$c" -d postgres -f "$DATA/$c.update_extensions.sql" && rm -f "$DATA/$c.update_extensions.sql"
    fi
  done
  init_replica
  start_one replica
  # Planner statistics carry over; gather any an upgrade does not keep.
  for c in "${ups[@]}"; do
    as_pg "$PGBIN/vacuumdb" -h "$SOCK" -p "${PORT[$c]}" --all --analyze-in-stages --missing-stats-only >/dev/null
  done
  run_migrations # makes the public replica again, and subscribes it
  echo "upgraded to PostgreSQL $PG_MAJOR; the PostgreSQL $old clusters are kept in $keep until you remove them"
}

run_migrations() {
  load_env
  role primary openxcms_reporting
  psql_su primary -d openxcms_primary -c "GRANT openxcms_reader TO openxcms_reporting"
  role primary openxcms_public # added with the public projection (ADR 0028)
  role primary openxcms_external; role queue openxcms_reader_api # added with the external reader service (ADR 0030)
  write_env
  ensure_public # added with the public replica (ADR 0040)
  ensure_config # added with the configuration database (ADR 0041)
  ensure_offices # added with the attorney office service (ADR 0059)
  ensure_judges # added with the judges' bench (ADR 0065)
  write_env
  migrate primary primary openxcms_primary -publish
  if [ "${OPENXCMS_ENV:-}" = DEV ]; then OPENXCMS_ENV=DEV migrate dev-seed primary openxcms_primary; fi
  migrate queue queue openxcms_queue
  migrate annotation annotation openxcms_annotation_court
  migrate annotation annotation openxcms_annotation_offices
  migrate annotation annotation openxcms_annotation_judges
  migrate public public openxcms_public
  migrate config config config
  grants
  # Subscribed after the grants, so the first copy may read the projection.
  migrate public public openxcms_public -subscribe "$(publication_source openxcms_primary)"
}

case "${1:-}" in
  create) create ;;
  start) for c in "${CLUSTERS[@]}"; do [ -d "$DATA/$c" ] && start_one "$c"; done ;;
  stop) for c in public replica primary queue annotation config; do
          running "$c" && as_pg "$PGBIN/pg_ctl" -D "$DATA/$c" -m fast -w stop >/dev/null && echo "stopped $c"
        done; true ;;
  status) for c in "${CLUSTERS[@]}"; do
            if running "$c"; then echo "$c: running on ${PORT[$c]}"; else echo "$c: stopped"; fi
          done ;;
  env) [ -f "$ENVFILE" ] || die "no env file; run create first"; grep -v '^#' "$ENVFILE" | sed 's/^/export /' ;;
  migrate) run_migrations ;;
  upgrade) upgrade ;;
  destroy) [ "${2:-}" = --yes ] || die "destroy deletes every development database; add --yes"
           "$0" stop; rm -rf "$DATA" "$ENVFILE"; echo "removed $DATA and $ENVFILE (objects kept in $OBJECTS)" ;;
  *) sed -n '2,32p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
