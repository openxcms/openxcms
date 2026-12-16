// Package publicreplica defines the public replica (ADR 0040): a separate
// PostgreSQL server that holds only the tables and columns the public
// portal reads, kept current from the primary by logical replication.
//
// The primary publishes the public projection (the public_* tables the
// processor keeps under the court's publication policy, ADR 0028) with an
// explicit column list per table. The public replica subscribes to that
// publication and holds nothing else: no court_case, no party, no filing,
// no audit. A role or query mistake in the public API therefore cannot
// reach the court record, because the court record is not on the server.
//
// Tables is the one source of truth for what crosses. The primary set's
// migrations define the projection, the public set's migrations
// (migrations/public) define the replica's copy, and the tests check that
// both agree with Tables, and that every projection column is either
// published or deliberately left behind (Excluded).
package publicreplica

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Publication is the name of the publication on the primary and of the
// subscription on the public replica.
const Publication = "openxcms_public"

// Table is one published table and the columns that cross.
type Table struct {
	Name    string
	Columns []string
}

// Tables are what the public API (internal/api/public.go) reads: the
// projection's cases, parties, hearings, and docket entries.
var Tables = []Table{
	{"public_case", []string{"case_id", "number", "caption", "type", "status", "filed", "county", "judge", "words"}},
	{"public_party", []string{"case_id", "party_id", "name", "role"}},
	{"public_hearing", []string{"hearing_id", "case_id", "type", "starts_at", "time_zone", "courtroom", "judge", "status"}},
	{"public_docket", []string{"case_id", "number", "entered", "text"}},
}

// Excluded are public_* tables on the primary that never cross, with why.
var Excluded = map[string]string{
	"public_projection_state": "the processor's record of which policy built the projection",
}

var ident = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Validate checks that every name is a plain lowercase identifier, so the
// SQL built from them needs no quoting.
func Validate(name string) error {
	if !ident.MatchString(name) || len(name) > 63 {
		return fmt.Errorf("publicreplica: %q is not a plain identifier", name)
	}
	return nil
}

// tableList is the publication's table list in schema, with column lists:
// "s.public_case (case_id, …), …".
func tableList(schema string) string {
	parts := make([]string, len(Tables))
	for i, t := range Tables {
		parts[i] = fmt.Sprintf("%s.%s (%s)", schema, t.Name, strings.Join(t.Columns, ", "))
	}
	return strings.Join(parts, ", ")
}

// PublishSQL is the statement that makes publication name publish Tables
// from schema: CREATE when it is new, ALTER … SET TABLE when it exists, so
// a changed column list takes effect on the next run. Deletes and updates
// cross too, so a seal leaves the replica when it leaves the projection.
func PublishSQL(name, schema string, exists bool) string {
	if exists {
		return fmt.Sprintf("ALTER PUBLICATION %s SET TABLE %s", name, tableList(schema))
	}
	return fmt.Sprintf("CREATE PUBLICATION %s FOR TABLE %s WITH (publish = 'insert, update, delete, truncate')", name, tableList(schema))
}

// DB is a connection or a pool.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Publish creates or updates the publication on the primary, for the
// tables in the connection's current schema. It runs as the tables' owner
// (the migration role), with the primary migrations.
func Publish(ctx context.Context, db DB, name string) error {
	if err := Validate(name); err != nil {
		return err
	}
	var schema string
	var exists bool
	if err := db.QueryRow(ctx, `SELECT current_schema(), EXISTS (SELECT 1 FROM pg_publication WHERE pubname = $1)`, name).Scan(&schema, &exists); err != nil {
		return err
	}
	if err := Validate(schema); err != nil {
		return err
	}
	_, err := db.Exec(ctx, PublishSQL(name, schema, exists))
	return err
}

// Unpublish drops the publication, if there is one.
func Unpublish(ctx context.Context, db DB, name string) error {
	if err := Validate(name); err != nil {
		return err
	}
	_, err := db.Exec(ctx, "DROP PUBLICATION IF EXISTS "+name)
	return err
}

// Subscribe creates subscription name on the public replica for the
// primary's publication, or refreshes it so tables a changed publication
// added are copied. source is the connection string to the primary as the
// publication role. The first run copies the projection as it is, then
// changes stream as they commit. It needs a role with
// pg_create_subscription and CREATE on the database (the migration role);
// the replica's tables must exist first (migrations/public). The slot on
// the primary takes the subscription's name.
func Subscribe(ctx context.Context, db DB, name, publication, source string) error {
	for _, n := range []string{name, publication} {
		if err := Validate(n); err != nil {
			return err
		}
	}
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_subscription WHERE subname = $1)`, name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		if _, err := db.Exec(ctx, fmt.Sprintf("ALTER SUBSCRIPTION %s CONNECTION %s", name, quote(source))); err != nil {
			return err
		}
		_, err := db.Exec(ctx, fmt.Sprintf("ALTER SUBSCRIPTION %s REFRESH PUBLICATION", name))
		return err
	}
	// CREATE SUBSCRIPTION takes no parameters: the connection string is
	// quoted as a literal.
	_, err := db.Exec(ctx, fmt.Sprintf("CREATE SUBSCRIPTION %s CONNECTION %s PUBLICATION %s WITH (slot_name = %s, copy_data = true)",
		name, quote(source), publication, name))
	return err
}

// Unsubscribe drops the subscription and its slot on the primary. A slot
// left behind keeps WAL on the primary until its disk fills.
func Unsubscribe(ctx context.Context, db DB, name string) error {
	if err := Validate(name); err != nil {
		return err
	}
	_, err := db.Exec(ctx, "DROP SUBSCRIPTION IF EXISTS "+name)
	return err
}

// quote is a SQL string literal.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
