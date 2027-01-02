package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"openxcms/internal/api"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/internal/store"
)

func TestEditorSchema(t *testing.T) {
	ctx := t.Context()
	url := os.Getenv("OPENXCMS_REPLICA_URL")
	if url == "" {
		t.Skip("requires replica")
	}
	db := configStore(t, ctx)
	replica, err := store.OpenReplica(ctx, url, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Pool.Close()
	for i, want := range []bool{true, false, true} {
		if i == 2 { // a copy that fell behind
			if _, err := db.Pool.Exec(ctx, `DELETE FROM editor_link WHERE relation_name='hearing'; UPDATE editor_column SET data_type='text' WHERE relation_name='court'`); err != nil {
				t.Fatal(err)
			}
		}
		if changed, err := dataarea.SyncSchema(ctx, replica, &store.Config{Pool: db.Pool}); err != nil || changed != want {
			t.Fatalf("sync %d changed the copy: %v %v", i, changed, err)
		}
	}
	// Every table and column is there, and every link from both ends.
	var columns, copied, backlinks, declared, links int
	if err = replica.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_attribute JOIN pg_class ON oid=attrelid WHERE relnamespace='public'::regnamespace AND relkind IN ('r','p') AND attnum>0 AND NOT attisdropped`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM editor_column),(SELECT count(*) FROM editor_backlink),(SELECT count(*) FROM editor_link),
 (SELECT count(DISTINCT (relation_name,constraint_name)) FROM editor_link WHERE declared)`).Scan(&copied, &backlinks, &links, &declared); err != nil {
		t.Fatal(err)
	}
	if copied != columns || backlinks != links || declared != 21 {
		t.Fatalf("%d of %d columns, %d backlinks for %d links, %d declared", copied, columns, backlinks, links, declared)
	}
	var count int
	if err = db.Pool.QueryRow(ctx, "SELECT count(*) FROM editor_link WHERE NOT declared").Scan(&count); err != nil {
		t.Fatal(err)
	}
	var expected int
	if err = replica.Pool.QueryRow(ctx, `SELECT coalesce(sum(cardinality(conkey)),0) FROM pg_constraint WHERE contype='f' AND connamespace='public'::regnamespace`).Scan(&expected); err != nil {
		t.Fatal(err)
	}
	if count != expected {
		t.Fatalf("got %d pairs, want %d", count, expected)
	}
}

// Designs and display properties belong to their author, and a stale or
// unknown design is refused.
func TestEditorDesignsArePrivate(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO editor_column VALUES ('example_case','id',1,'uuid',false,1)`); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	auth := severalAdmins{configarea.DevAdmin{Replica: wp.replica}}
	if err := dataarea.Mount(mux, st.Pool, auth, "../../ui"); err != nil {
		t.Fatal(err)
	}
	pages := sweepAll(t, mux)
	call := func(user, path string, body any, want int) []byte {
		t.Helper()
		method, b := "GET", []byte(nil)
		if body != nil {
			method = "POST"
			b, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/data/api/v1/data/"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		rec := httptest.NewRecorder()
		pages.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s status %d want %d", method, path, rec.Code, want)
		}
		return rec.Body.Bytes()
	}
	design := func(change map[string]any) map[string]any {
		d := map[string]any{"service": "", "source": "example_case", "name": "Example", "sql": "SELECT id FROM example_case;", "revision": 0}
		for k, v := range change {
			d[k] = v
		}
		return d
	}
	property := map[string]any{"object": "example_case.id", "key": "Alias", "value": "case"}
	for user, want := range map[string]int{"": 401, fiscalU: 403} {
		call(user, "schema", nil, want)
		call(user, "designs", design(nil), want)
		call(user, "attributes", property, want)
	}
	call(rosaU, "designs", design(nil), 200)
	call(rosaU, "designs", design(nil), 409)
	call(rosaU, "designs", design(map[string]any{"revision": 1, "sql": "SELECT id FROM example_case LIMIT 1;"}), 200)
	call(rosaU, "designs", design(map[string]any{"name": "Other", "source": "pg_authid"}), 409)
	call(rosaU, "designs", design(map[string]any{"name": "Other", "service": "unknown"}), 409)
	call(rosaU, "designs", design(map[string]any{"name": "Other", "sql": "DELETE FROM example_case"}), 400)
	call(rosaU, "attributes", property, 200)
	call(danielU, "designs", design(nil), 200)

	// A draft is replaced as its author types, and only they get it back.
	draft := func(sql string) map[string]any {
		return map[string]any{"key": "caseload", "body": map[string]any{"base": 0, "template": "caseload", "active": 0, "queries": []any{map[string]any{"name": "Example", "sql": sql}}}}
	}
	for user, want := range map[string]int{"": 401, fiscalU: 403} {
		call(user, "drafts?key=caseload", nil, want)
		call(user, "drafts", draft("SELECT 1"), want)
	}
	call(rosaU, "drafts", draft("SELECT 1"), 200)
	call(rosaU, "drafts", draft("SELECT id FROM example_case"), 200)
	for _, bad := range []map[string]any{draft("DELETE FROM example_case"), draft("SELECT " + strings.Repeat("1", 9000)), {"key": "caseload", "body": map[string]any{"queries": []any{}}}, {"key": "", "body": nil}, {"key": "caseload", "body": nil, "owner": danielU}} {
		call(rosaU, "drafts", bad, 400)
	}
	if got := string(call(rosaU, "drafts?key=caseload", nil, 200)); !strings.Contains(got, "SELECT id FROM example_case") {
		t.Fatalf("draft %s", got)
	}
	for user, key := range map[string]string{danielU: "caseload", rosaU: "caseflow"} {
		if got := string(call(user, "drafts?key="+key, nil, 200)); got != "null" {
			t.Fatalf("another draft: %s", got)
		}
	}
	call(danielU, "drafts", map[string]any{"key": "caseload", "body": nil}, 200)
	if got := string(call(rosaU, "drafts?key=caseload", nil, 200)); got == "null" {
		t.Fatal("someone else removed the draft")
	}
	call(rosaU, "drafts", map[string]any{"key": "caseload", "body": nil}, 200)
	if got := string(call(rosaU, "drafts?key=caseload", nil, 200)); got != "null" {
		t.Fatalf("draft kept: %s", got)
	}
	for user, want := range map[string][2]int{rosaU: {2, 1}, danielU: {1, 0}} {
		var got struct {
			Columns    []any
			Designs    []struct{ Revision int }
			Attributes [][]string
		}
		if err := json.Unmarshal(call(user, "schema", nil, 200), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Columns) != 1 || len(got.Designs) != 1 || got.Designs[0].Revision != want[0] || len(got.Attributes) != want[1] {
			t.Fatalf("unexpected schema for %s: %+v", user, got)
		}
	}
}
