package integration

import (
	"context"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/migrate"
)

// The migration tool applies a set once, records each file's digest, skips
// what is applied, refuses a file changed after it ran, and applies the
// development seed only in development.
func TestMigrateTool(t *testing.T) {
	conn, ctx := connectTo(t, "OPENXCMS_TEST_QUEUE_URL")
	dir := migrate.Dir("../..")
	res, err := migrate.Apply(ctx, conn, dir, "queue")
	if err != nil || len(res.Applied) == 0 {
		t.Fatalf("first run: %+v %v", res, err)
	}
	res, err = migrate.Apply(ctx, conn, dir, "queue")
	if err != nil || len(res.Applied) != 0 || len(res.Skipped) == 0 {
		t.Fatalf("second run applied again: %+v %v", res, err)
	}
	changed := fstest.MapFS{"queue/0001_command.sql": {Data: []byte("SELECT 1; -- edited")}}
	if _, err := migrate.Apply(ctx, conn, changed, "queue"); err == nil || !strings.Contains(err.Error(), "changed after it was applied") {
		t.Fatalf("an edited migration was accepted: %v", err)
	}
	// A failing file leaves nothing behind and is not recorded.
	broken := fstest.MapFS{"x/0001_ok.sql": {Data: []byte("CREATE TABLE ok_table (id int)")}, "x/0002_bad.sql": {Data: []byte("CREATE TABLE half (id int); SELECT nope")}}
	if _, err := migrate.Apply(ctx, conn, broken, "x"); err == nil {
		t.Fatal("a failing migration succeeded")
	}
	var half, recorded int
	_ = conn.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE tablename = 'half'").Scan(&half)
	_ = conn.QueryRow(ctx, "SELECT count(*) FROM schema_migration WHERE set_name = 'x'").Scan(&recorded)
	if half != 0 || recorded != 1 {
		t.Fatalf("after a failed file: half table %d, recorded %d", half, recorded)
	}
	env := os.Getenv("OPENXCMS_ENV")
	os.Setenv("OPENXCMS_ENV", "PROD")
	_, err = migrate.Apply(ctx, conn, dir, "dev-seed")
	os.Setenv("OPENXCMS_ENV", env)
	if err == nil {
		t.Fatal("the development seed ran outside development")
	}
}

// The queue database keeps commands append-only, outcomes final, and
// pending or dead commands until they are reconciled, and it wakes
// processors and the API.
func TestQueueSchemaGuards(t *testing.T) {
	conn, ctx := connectTo(t, "OPENXCMS_TEST_QUEUE_URL")
	apply(t, ctx, conn, "queue")
	exec := func(q string, args ...any) error { _, err := conn.Exec(ctx, q, args...); return err }

	listener := listen(t, ctx, "openxcms_command_ready", "openxcms_command_done")
	insert := func(id, req string, seq int) {
		t.Helper()
		if err := exec(`INSERT INTO command (command_id, authority, request_id, content_sha256, command_type, partition_key, partition, seq, body)
			VALUES ($1, 'user-1', $2, sha256('x'), 'filing.submit', 'f-1', 7, $3, '{}')`, id, req, seq); err != nil {
			t.Fatal(err)
		}
		if err := exec(`INSERT INTO command_status (command_id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	const a, b = "00000000-0000-4000-8000-00000000000a", "00000000-0000-4000-8000-00000000000b"
	insert(a, "r-1", 1)
	listener.wait(t, "openxcms_command_ready", "7") // the partition
	for name, q := range map[string]string{
		"same request ID twice":       `INSERT INTO command (command_id, authority, request_id, content_sha256, command_type, partition_key, partition, seq, body) VALUES (gen_random_uuid(), 'user-1', 'r-1', sha256('y'), 'filing.submit', 'f-1', 7, 9, '{}')`,
		"same place in the partition": `INSERT INTO command (command_id, authority, request_id, content_sha256, command_type, partition_key, partition, seq, body) VALUES (gen_random_uuid(), 'user-1', 'r-9', sha256('y'), 'filing.submit', 'f-1', 7, 1, '{}')`,
		"no such partition":           `INSERT INTO command (command_id, authority, request_id, content_sha256, command_type, partition_key, partition, seq, body) VALUES (gen_random_uuid(), 'user-1', 'r-8', sha256('y'), 'filing.submit', 'f-1', 64, 1, '{}')`,
		"bad command type":            `INSERT INTO command (command_id, authority, request_id, content_sha256, command_type, partition_key, partition, seq, body) VALUES (gen_random_uuid(), 'user-1', 'r-7', sha256('y'), 'DROP TABLE', 'f-1', 7, 3, '{}')`,
		"editing a command":           `UPDATE command SET body = '{"x":1}' WHERE command_id = '` + a + `'`,
		"deleting a pending command":  `DELETE FROM command WHERE command_id = '` + a + `'`,
		"committed without an LSN":    `UPDATE command_status SET state = 'committed', finished_at = now() WHERE command_id = '` + a + `'`,
		"rejected without a reason":   `UPDATE command_status SET state = 'rejected', finished_at = now() WHERE command_id = '` + a + `'`,
		"finished without a time":     `UPDATE command_status SET state = 'rejected', reason = 'x' WHERE command_id = '` + a + `'`,
	} {
		if err := exec("BEGIN"); err != nil {
			t.Fatal(err)
		}
		if err := exec(q); err == nil {
			t.Errorf("%s was accepted", name)
		}
		_ = exec("ROLLBACK")
	}

	// An outcome is recorded once and announced; then it is final.
	if err := exec(`UPDATE command_status SET state = 'committed', commit_lsn = '0/16B3748', finished_at = now() WHERE command_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	listener.wait(t, "openxcms_command_done", a)
	if err := exec(`UPDATE command_status SET state = 'rejected', reason = 'changed my mind' WHERE command_id = $1`, a); err == nil {
		t.Error("a committed outcome was changed")
	}
	if err := exec(`UPDATE command_status SET attempts = attempts + 1 WHERE command_id = $1`, a); err != nil {
		t.Errorf("metadata of a finished command could not be updated: %v", err)
	}
	// A dead command stays until it is reconciled; a finished one may go.
	insert(b, "r-2", 2)
	if err := exec(`UPDATE command_status SET state = 'dead', last_error = 'x', finished_at = now() WHERE command_id = $1`, b); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM command WHERE command_id = $1`, b); err == nil {
		t.Error("a dead command was deleted")
	}
	if err := exec(`DELETE FROM command WHERE command_id = $1`, a); err != nil {
		t.Errorf("a finished command could not be purged: %v", err)
	}
}

type listener struct {
	conn *pgx.Conn
	ctx  context.Context
}

// listen opens a second connection, in the same schema, that listens.
func listen(t *testing.T, ctx context.Context, channels ...string) *listener {
	t.Helper()
	conn, err := pgx.Connect(ctx, os.Getenv("OPENXCMS_TEST_QUEUE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	for _, c := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+c); err != nil {
			t.Fatal(err)
		}
	}
	return &listener{conn: conn, ctx: ctx}
}

// wait waits for a notification with this payload. Other test runs announce
// theirs on the same channels, which are the database's, not the schema's.
func (l *listener) wait(t *testing.T, channel, payload string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
	defer cancel()
	for {
		n, err := l.conn.WaitForNotification(ctx)
		if err != nil {
			t.Fatalf("no %s notification for %s: %v", channel, payload, err)
		}
		if n.Channel == channel && n.Payload == payload {
			return
		}
	}
}
