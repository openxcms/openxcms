package integration

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/migrate"
	"openxcms/internal/publicreplica"
	"openxcms/internal/store"
)

// subscribePublicReplica gives the write path a public replica (ADR 0040):
// the test's schema on the public cluster, made from the public set, and
// subscribed by logical replication to a publication of the primary
// schema's projection. The public API then reads only that. Publication,
// subscription, slot, and schema are dropped when the test ends.
func subscribePublicReplica(t *testing.T, wp *writePath) {
	t.Helper()
	for _, env := range []string{"OPENXCMS_TEST_PUBLIC_URL", "OPENXCMS_TEST_PUBLICATION_SOURCE"} {
		if os.Getenv(env) == "" {
			t.Skip("set " + env + " to run public replica tests (scripts/dev-db.sh env)")
		}
	}
	ctx, name := wp.ctx, wp.schema
	// The primary: the publication, and the publication role's read of the
	// projection for the first copy.
	if err := publicreplica.Publish(ctx, wp.primary.Pool, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = publicreplica.Unpublish(context.Background(), wp.primary.Pool, name) })
	tables := make([]string, len(publicreplica.Tables))
	for i, tb := range publicreplica.Tables {
		tables[i] = tb.Name
	}
	if _, err := wp.primary.Pool.Exec(ctx, "GRANT USAGE ON SCHEMA "+name+" TO openxcms_publication; GRANT SELECT ON "+
		strings.Join(tables, ", ")+" TO openxcms_publication"); err != nil {
		t.Fatal(err)
	}
	// The public replica: the same schema, the public set, the subscription.
	conn, err := pgx.Connect(ctx, os.Getenv("OPENXCMS_TEST_PUBLIC_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+name+"; SET search_path TO "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		// The subscription first: it drops its slot, which would otherwise
		// keep WAL on the primary.
		if err := publicreplica.Unsubscribe(bg, conn, name); err != nil {
			t.Errorf("drop subscription: %v", err)
		}
		_, _ = conn.Exec(bg, "DROP SCHEMA "+name+" CASCADE")
		conn.Close(bg)
	})
	if _, err := migrate.Apply(ctx, conn, migrate.Dir("../.."), "public"); err != nil {
		t.Fatal(err)
	}
	if err := publicreplica.Subscribe(ctx, conn, name, name, os.Getenv("OPENXCMS_TEST_PUBLICATION_SOURCE")); err != nil {
		t.Fatal(err)
	}
	if wp.public, err = store.OpenPublic(ctx, os.Getenv("OPENXCMS_TEST_PUBLIC_URL"), store.Options{SearchPath: name, Tracer: faults{}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wp.public.Pool.Close)
}

// columns lists each table's columns in schema, in order.
func columns(t *testing.T, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, ctx context.Context, schema string) map[string][]string {
	t.Helper()
	rows, err := db.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = $1 ORDER BY table_name, ordinal_position`, schema)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for rows.Next() {
		var tb, col string
		if err := rows.Scan(&tb, &col); err != nil {
			t.Fatal(err)
		}
		out[tb] = append(out[tb], col)
	}
	return out
}

// The public replica holds the projection's tables and columns and nothing
// else; it follows the projection as cases open and are sealed, and the
// public API reads it alone (no court-record table is on that server).
func TestPublicReplicaHoldsOnlyTheProjection(t *testing.T) {
	wp := newWritePath(t)
	subscribePublicReplica(t, wp)
	wp.proc.Project = pilotPolicy.Project

	// What crosses: on the primary, every public_* table is published or
	// deliberately left behind, with every column; the replica has exactly
	// the published tables and columns.
	primary := columns(t, wp.primary.Pool, wp.ctx, wp.schema)
	published := map[string]bool{}
	for _, tb := range publicreplica.Tables {
		published[tb.Name] = true
		if !slices.Equal(primary[tb.Name], tb.Columns) {
			t.Errorf("%s: the primary has %v, the publication sends %v; publish the new column or record why it stays",
				tb.Name, primary[tb.Name], tb.Columns)
		}
	}
	for tb := range primary {
		if strings.HasPrefix(tb, "public_") && !published[tb] && publicreplica.Excluded[tb] == "" {
			t.Errorf("projection table %s is neither published nor excluded", tb)
		}
	}
	replica := columns(t, wp.public.Pool, wp.ctx, wp.schema)
	delete(replica, "schema_migration")
	if len(replica) != len(publicreplica.Tables) {
		t.Errorf("the public replica has tables %v", replica)
	}
	for _, tb := range publicreplica.Tables {
		if !slices.Equal(replica[tb.Name], tb.Columns) {
			t.Errorf("%s on the public replica: %v", tb.Name, replica[tb.Name])
		}
	}
	var pubCols []string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT attnames FROM pg_publication_tables WHERE pubname = $1 AND tablename = 'public_case'`, wp.schema).
		Scan(&pubCols); err != nil || !slices.Equal(pubCols, publicreplica.Tables[0].Columns) {
		t.Errorf("publication of public_case: %v %v", pubCols, err)
	}
	// The public role on the public replica reaches no court-record table,
	// because there is none.
	var court *string
	if err := wp.public.Pool.QueryRow(wp.ctx, `SELECT to_regclass('court_case')::text`).Scan(&court); err != nil || court != nil {
		t.Errorf("court_case on the public replica: %v %v", court, err)
	}

	base := startAPI(t, wp)
	judge, clerk, manager := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	pub := &apiClient{t: t, base: base}
	caseID, _ := accessCase(t, wp, judge, clerk, manager)
	onReplica := func(table string) int {
		return wp.count(t, wp.public.Pool, `SELECT count(*) FROM `+table+` WHERE case_id::text = $1`, caseID)
	}

	// Opened: the projection reaches the public replica and the portal.
	eventually(t, "the opened case reaches the public replica", func() bool { return onReplica("public_case") == 1 })
	var number string
	if err := wp.public.Pool.QueryRow(wp.ctx, `SELECT number FROM public_case WHERE case_id::text = $1`, caseID).Scan(&number); err != nil {
		t.Fatal(err)
	}
	if onReplica("public_party") == 0 {
		t.Error("no public parties on the public replica")
	}
	if code, b := body(pub, "/public/cases/"+caseID); code != 200 || !strings.Contains(b, number) {
		t.Errorf("public case from the public replica: %d %s", code, b)
	}
	if _, b := body(pub, "/public/search?q="+number); !strings.Contains(b, caseID) {
		t.Errorf("public search on the public replica: %s", b)
	}

	// Sealed: the deletes cross, and the portal no longer finds the case.
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "pr-seal", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of February 1, 2027"}})
	eventually(t, "the seal reaches the public replica", func() bool {
		return onReplica("public_case")+onReplica("public_party")+onReplica("public_docket")+onReplica("public_hearing") == 0
	})
	if code, _ := body(pub, "/public/cases/"+caseID); code != 404 {
		t.Errorf("sealed case from the public replica: %d", code)
	}
	if _, b := body(pub, "/public/search?q="+number); strings.Contains(b, caseID) {
		t.Errorf("sealed case in public search: %s", b)
	}

	// Unsealed: it comes back.
	mustCommit(t, wp, judge, map[string]any{"type": "case.unseal", "requestId": "pr-unseal", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of February 2, 2027"}})
	eventually(t, "the unsealed case returns to the public replica", func() bool { return onReplica("public_case") == 1 })
}
