// Package integration checks the SQL migrations against a real PostgreSQL.
// Tests run only when OPENXCMS_ENV=DEV and OPENXCMS_TEST_DATABASE_URL points at
// a database where the test may create and drop a schema.
package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) {
	// Two runs share the databases: each knows its own sessions by this.
	_ = os.Setenv("PGAPPNAME", fmt.Sprintf("openxcms-test-%d", os.Getpid()))
	testenv.MainThen(m, func() int { dropSchemas(); return reportLost() })
}

func connect(t *testing.T) (*pgx.Conn, context.Context) {
	t.Helper()
	return connectTo(t, "OPENXCMS_TEST_DATABASE_URL")
}

// connectTo opens the test database named by an environment variable
// (scripts/dev-db.sh env sets them all) in a fresh schema of its own,
// dropped when the test ends.
func connectTo(t *testing.T, env string) (*pgx.Conn, context.Context) {
	t.Helper()
	url := os.Getenv(env)
	if url == "" {
		t.Skip("set " + env + " to run database tests (scripts/dev-db.sh env)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("natcms_test_%d", time.Now().UnixNano())
	for _, q := range []string{"CREATE SCHEMA " + schema, "SET search_path TO " + schema + ", public"} {
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		conn.Close(context.Background())
	})
	return conn, ctx
}

func apply(t *testing.T, ctx context.Context, conn *pgx.Conn, dir string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("../../migrations", dir, "*.sql"))
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatalf("no migrations in %s", dir)
	}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
}

// The Deployment managers group can be removed after someone messaged it.
func TestSeedRemovesAMessagedGroup(t *testing.T) {
	conn, ctx := connect(t)
	apply(t, ctx, conn, "primary")
	files, err := filepath.Glob("../../migrations/dev-seed/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	const group, daniel, rosa = "44444444-5555-4666-8777-888888888888", "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22", "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11"
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), "0009a") {
			for _, sender := range []string{daniel, rosa} {
				if _, err := conn.Exec(ctx, `INSERT INTO message (message_id, sender_id, recipient_group_id, body, request_id) VALUES (gen_random_uuid(), $1, $2, 'Fictional note', gen_random_uuid())`, sender, group); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := conn.Exec(ctx, `INSERT INTO message_read (user_id, group_id, read_through) VALUES ($1, $2, now())`, daniel, group); err != nil {
				t.Fatal(err)
			}
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, string(b)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	var kept int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM message WHERE body = 'Fictional note' AND (sender_id, recipient_user_id) IN (($1, $2), ($2, $1))`, daniel, rosa).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("%d messages kept, %v", kept, err)
	}
}

func TestMigrationsAndDevSeed(t *testing.T) {
	conn, ctx := connect(t)
	apply(t, ctx, conn, "primary")
	apply(t, ctx, conn, "dev-seed")

	for table, want := range map[string]int{"app_user": 23, "app_group": 5, "user_group": 6, "group_role": 4, "court": 1, "message": 2, "user_permission": 2, "user_role": 11} {
		var n int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s has %d rows, want %d", table, n, want)
		}
	}

	const rosa, daniel, team = "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11", "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22", "3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31"
	rejects := map[string]string{
		"message to a user and a group": `INSERT INTO message (message_id, sender_id, recipient_user_id, recipient_group_id, body, request_id)
			VALUES (gen_random_uuid(), '` + rosa + `', '` + daniel + `', '` + team + `', 'x', gen_random_uuid())`,
		"message to yourself": `INSERT INTO message (message_id, sender_id, recipient_user_id, body, request_id)
			VALUES (gen_random_uuid(), '` + rosa + `', '` + rosa + `', 'x', gen_random_uuid())`,
		"duplicate request": `INSERT INTO message (message_id, sender_id, recipient_group_id, body, request_id)
			VALUES (gen_random_uuid(), '` + daniel + `', '` + team + `', 'again', '0a1b2c3d-0000-4000-9000-000000000001')`,
		"membership of an unknown user": `INSERT INTO user_group (group_id, user_id) VALUES ('` + team + `', gen_random_uuid())`,
		"bad permission name":           `INSERT INTO user_permission (user_id, permission) VALUES ('` + rosa + `', 'Annotate!')`,
		"bad role name":                 `UPDATE user_role SET role = 'Clerk!' WHERE user_id = '` + rosa + `'`,
		"second role":                   `INSERT INTO user_role (user_id, role) VALUES ('` + rosa + `', 'judge')`,
		"bad group role name":           `INSERT INTO group_role (group_id, role) VALUES ('` + team + `', 'Judge!')`,
		"role of no group":              `INSERT INTO group_role (group_id, role) VALUES (gen_random_uuid(), 'judge')`,
		"group role twice":              `INSERT INTO group_role (group_id, role) VALUES ('8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42', 'clerk')`,
	}
	for name, q := range rejects {
		if _, err := conn.Exec(ctx, "BEGIN"); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, q); err == nil {
			t.Errorf("%s was accepted", name)
		}
		_, _ = conn.Exec(ctx, "ROLLBACK")
	}

	// A user holds their own role and their groups' roles.
	var held string
	if err := conn.QueryRow(ctx, `SELECT string_agg(role, ',' ORDER BY role) FROM (
			SELECT role FROM user_role WHERE user_id = $1
			UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = $1) r`, daniel).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != "configuration_manager,examiner,hearing_coordinator" {
		t.Errorf("Daniel holds %q, want configuration_manager,examiner,hearing_coordinator", held)
	}
}

// The annotation database (ADR 0018) is created from its own migration set,
// alone: it needs no table from the primary, so the court and each outside
// organization can have their own. Its rows identify users and court records
// by ID only.
func TestAnnotationDatabase(t *testing.T) {
	conn, ctx := connect(t)
	apply(t, ctx, conn, "annotation")
	for _, table := range []string{"app_user", "app_group", "court_case", "message"} {
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Errorf("the annotation database has a %s table", table)
		}
	}

	const rosa, daniel = "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11", "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22"
	rejects := map[string]string{
		"note on an unknown table": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id)
			VALUES (gen_random_uuid(), 'payment', gen_random_uuid(), 'x', '` + rosa + `', gen_random_uuid())`,
		"empty note": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id)
			VALUES (gen_random_uuid(), 'court_case', gen_random_uuid(), '', '` + rosa + `', gen_random_uuid())`,
		"annotation that is a flag": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_flag, column_name)
			VALUES (gen_random_uuid(), 'court_case', gen_random_uuid(), 'x', '` + rosa + `', gen_random_uuid(), true, 'judge')`,
		"annotation with a bad column": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, column_name)
			VALUES (gen_random_uuid(), 'court_case', gen_random_uuid(), 'x', '` + rosa + `', gen_random_uuid(), 'judge; drop')`,
		// Bookmarks (0004) have no text, are not flags or annotations, and
		// are one per user and row. Only bookmarks reach hearings and accounts.
		"bookmark with text": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark)
			VALUES (gen_random_uuid(), 'court_case', gen_random_uuid(), 'x', '` + rosa + `', gen_random_uuid(), true)`,
		"bookmark that is a flag": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark, is_flag)
			VALUES (gen_random_uuid(), 'court_case', gen_random_uuid(), '', '` + rosa + `', gen_random_uuid(), true, true)`,
		"bookmark twice": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark)
			VALUES (gen_random_uuid(), 'hearing', '0b0b0b0b-0000-4000-9000-00000000000b', '', '` + rosa + `', gen_random_uuid(), true)`,
		"note on a hearing": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id)
			VALUES (gen_random_uuid(), 'hearing', gen_random_uuid(), 'x', '` + rosa + `', gen_random_uuid())`,
		"bookmark on an unknown table": `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark)
			VALUES (gen_random_uuid(), 'message', gen_random_uuid(), '', '` + rosa + `', gen_random_uuid(), true)`,
	}
	// One bookmark on a hearing, so that a second is a duplicate.
	if _, err := conn.Exec(ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark)
		VALUES (gen_random_uuid(), 'hearing', '0b0b0b0b-0000-4000-9000-00000000000b', '', '`+rosa+`', gen_random_uuid(), true)`); err != nil {
		t.Fatalf("bookmark on a hearing: %v", err)
	}
	for name, q := range rejects {
		if _, err := conn.Exec(ctx, "BEGIN"); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, q); err == nil {
			t.Errorf("%s was accepted", name)
		}
		_, _ = conn.Exec(ctx, "ROLLBACK")
	}

	// A note on a case, seen by its author only.
	if _, err := conn.Exec(ctx, `WITH n AS (
			INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id)
			VALUES (gen_random_uuid(), 'court_case', gen_random_uuid(), 'Called the conservator.', '`+rosa+`', gen_random_uuid())
			RETURNING note_id)
		INSERT INTO user_note_seen (note_id, user_id) SELECT note_id, '`+rosa+`' FROM n`); err != nil {
		t.Fatal(err)
	}
	// An annotation, and its removal (an empty value), are both accepted.
	for _, value := range []string{"Hon. T. Annotated", ""} {
		if _, err := conn.Exec(ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, column_name)
			VALUES (gen_random_uuid(), 'court_case', '00000000-0000-4000-8000-0000000000c1', $1, '`+rosa+`', gen_random_uuid(), 'judge')`, value); err != nil {
			t.Fatalf("annotation %q: %v", value, err)
		}
	}
	// Annotations and bookmarks are never unread notices; the note is.
	var unseen int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM user_note n
		WHERE n.user_id <> $1 AND n.column_name IS NULL AND NOT n.is_bookmark AND NOT EXISTS (SELECT 1 FROM user_note_seen s WHERE s.note_id = n.note_id AND s.user_id = $1)`, daniel).Scan(&unseen); err != nil {
		t.Fatal(err)
	}
	if unseen != 1 {
		t.Fatalf("Daniel has %d unseen notes, want 1", unseen)
	}

	// Recipients are users and groups of the organization, by ID: a flag to
	// one that the database has never heard of is still stored.
	if _, err := conn.Exec(ctx, `WITH n AS (
			INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_flag)
			VALUES (gen_random_uuid(), 'party', gen_random_uuid(), 'Check the address.', '`+rosa+`', gen_random_uuid(), true)
			RETURNING note_id)
		INSERT INTO user_note_recipient (note_id, group_id) SELECT note_id, gen_random_uuid() FROM n`); err != nil {
		t.Fatalf("flag to a group: %v", err)
	}
}
