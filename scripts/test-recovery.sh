#!/usr/bin/env bash
# Rehearse only on new, socket-only clusters. Run as a non-root user with
# PostgreSQL 19 on PATH. Never use the development or production URLs.
set -euo pipefail
[[ ${OPENXCMS_ENV:-} == DEV ]] || exit 0
root=$(mktemp -d)
cleanup() {
  for dir in "$root"/*/standby "$root"/*/writer; do
    if [[ -f $dir/postmaster.pid ]]; then pg_ctl -D "$dir" -m fast -w stop; fi
  done
  rm -rf -- "$root"
}
trap cleanup EXIT
export PGUSER=postgres PGDATABASE=postgres
unset PGSERVICE PGHOSTADDR PGOPTIONS
for db in primary queue; do
  dir=$root/$db
  mkdir "$dir"
  export PGHOST=$dir PGPORT=55431
  initdb -D "$dir/writer" -U postgres --auth-local=trust --auth-host=reject --locale=C.UTF-8 >/dev/null
  cat >>"$dir/writer/postgresql.conf" <<CONF
listen_addresses = ''
unix_socket_directories = '$dir'
port = 55431
CONF
  pg_ctl -D "$dir/writer" -l "$dir/writer.log" -w start
  psql -X -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS btree_gist'
  for file in migrations/"$db"/*.sql; do
    psql -Xq -v ON_ERROR_STOP=1 -1 -f "$file"
  done
  pg_basebackup -D "$dir/standby" -R --checkpoint=fast
  echo 'port = 55432' >>"$dir/standby/postgresql.conf"
  pg_ctl -D "$dir/standby" -l "$dir/standby.log" -w start
  echo "synchronous_standby_names = '*'" >>"$dir/writer/postgresql.conf"
  pg_ctl -D "$dir/writer" reload
  for attempt in {1..60}; do
    if [[ $(psql -XAtc 'SELECT sync_state FROM pg_stat_replication') == sync ]]; then break; fi
    sleep 0.5
  done
  [[ $(psql -XAtc 'SELECT sync_state FROM pg_stat_replication') == sync ]]
  if [[ $db == queue ]]; then
    table=command
    fields="partition_key, partition, seq, body"
    values="'example', 0, 1, '{}'"
  else
    table=command_receipt
    fields=outcome
    values="'committed'"
  fi
  timeout 30 psql -X -v ON_ERROR_STOP=1 -c "SET synchronous_commit = on;
    INSERT INTO $table (command_id, authority, request_id, content_sha256, command_type, $fields)
    VALUES ('10000000-0000-0000-0000-000000000001','example','drill',sha256('example'), 'case.event', $values)"
  pg_ctl -D "$dir/writer" -m immediate -w stop
  pg_ctl -D "$dir/standby" -w promote
  export PGPORT=55432
  check="SELECT count(*) FROM $table WHERE authority='example' AND request_id='drill'"
  [[ $(psql -XAtc "$check") == 1 ]]
  pg_dump -Fc -f "$dir/db.dump"
  createdb restored
  pg_restore --exit-on-error --dbname=restored "$dir/db.dump"
  [[ $(psql -XAt -d restored -c "$check") == 1 ]]
  pg_ctl -D "$dir/standby" -m fast -w stop
  echo "$db promotion and restore passed"
done
