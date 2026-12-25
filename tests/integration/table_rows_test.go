package integration

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/api"
)

type tableAnswer struct {
	Tables map[string]struct {
		Rows               []map[string]any
		Allowed, Truncated bool
		Withheld           []string
	}
}

func readTables(t *testing.T, c *apiClient, names ...string) (tableAnswer, string) {
	t.Helper()
	code, b := body(c, "/table-rows?"+url.Values{"table": names}.Encode())
	var a tableAnswer
	if code != 200 || json.Unmarshal([]byte(b), &a) != nil {
		t.Fatalf("%s reads %v: %d %s", c.user, names, code, b)
	}
	return a, b
}

// The query editor's table rows are for the System Admin and follow
// case_disclosure and each table's rule. Rows of restricted cases are given to nobody.
func TestTableRowsFollowDisclosureAndRoles(t *testing.T) {
	wp := newWritePath(t)
	addOutsider(t, wp)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	judge, clerk, examiner := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, danielU)
	admin := wp.client(t, base, moU)
	caseID, filingID := accessCase(t, wp, judge, clerk, examiner)
	if _, id := clerk.command(map[string]any{"type": "hearing.set", "requestId": "rows-hearing", "target": map[string]string{"list": caseID}}); clerk.outcome(id)["outcome"] != "committed" {
		t.Fatal("hearing.set did not commit")
	}
	wp.waitReplica(t, "")

	// Every table of the schema has a rule.
	rows, err := wp.replica.Pool.Query(wp.ctx, `SELECT relname::text FROM pg_class WHERE relnamespace = current_schema()::regnamespace AND relkind IN ('r','p') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	all := api.TableNames()
	for _, name := range schema {
		if !slices.Contains(all, name) {
			t.Errorf("table %s has no rule in internal/api/tables.go", name)
		}
	}
	for _, name := range all {
		if !slices.Contains(schema, name) {
			t.Errorf("rule for %s, which is not a table", name)
		}
	}

	open, text := readTables(t, admin, all...)
	for _, name := range []string{"court_case", "case_caption", "case_number", "case_event", "case_participation", "party_name", "docket_entry", "hearing", "filing", "document_version", "app_user", "court"} {
		if len(open.Tables[name].Rows) == 0 {
			t.Errorf("the System Admin reads no %s", name)
		}
	}
	if !strings.Contains(text, caseID) || !strings.Contains(text, filingID) {
		t.Error("the open case is missing")
	}
	for _, name := range []string{"audit_entry", "command_receipt", "outbox", "schema_migration"} {
		if a := open.Tables[name]; a.Allowed || len(a.Rows) != 0 {
			t.Errorf("%s gives rows", name)
		}
	}
	for name, a := range open.Tables {
		for _, row := range a.Rows {
			for _, column := range append([]string{"oidc_subject", "storage_ref", "card_token"}, a.Withheld...) {
				if _, ok := row[column]; ok {
					t.Errorf("%s gives %s", name, column)
				}
			}
		}
	}
	for _, d := range open.Tables["filing_document"].Rows {
		if d["confidential"] != false {
			t.Errorf("a confidential document is listed: %v", d)
		}
	}
	if a := open.Tables["court_case"]; !slices.Contains(a.Withheld, "fields") {
		t.Error("court_case gives the case's answers")
	}
	// A docket entry for a confidential document, and a notice to a party
	// with a restricted address, are left out while the case stays open.
	count := func(name string) int {
		t.Helper()
		wp.waitReplica(t, "")
		a, _ := readTables(t, admin, name)
		return len(a.Tables[name].Rows)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := wp.primary.Pool.Exec(wp.ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"filing_document", "party_address"} { // append-only; this schema is the test's own
		exec(`ALTER TABLE ` + table + ` DISABLE TRIGGER USER`)
	}
	entries := count("docket_entry")
	var document string
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT document_version_id::text FROM docket_entry_document JOIN filing_document USING (document_version_id) WHERE NOT confidential LIMIT 1`).Scan(&document); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE filing_document SET confidential = true WHERE document_version_id::text = $1`, document)
	if n := count("docket_entry"); n >= entries {
		t.Errorf("%d of %d docket entries with a confidential document", n, entries)
	}
	exec(`UPDATE filing_document SET confidential = false WHERE document_version_id::text = $1`, document)
	exec(`INSERT INTO party_notice (notice_id, case_id, case_event_id, purpose, participant_key, role, party_id, recipient_name, method, address, created_at, command_id)
		SELECT gen_random_uuid(), a.case_id, e.case_event_id, 'test', 'x', 'petitioner', p.party_id, 'Fictional Party', 'mail', '1 Example Way', now(), gen_random_uuid()
		FROM (SELECT $1::uuid AS case_id) a JOIN case_event e USING (case_id) JOIN case_participation p USING (case_id) JOIN party_address pa USING (party_id) LIMIT 1`, caseID)
	notices := count("party_notice")
	exec(`UPDATE party_address SET restriction_id = gen_random_uuid() WHERE party_id IN (SELECT party_id FROM party_notice WHERE purpose = 'test')`)
	if n := count("party_notice"); notices == 0 || n >= notices {
		t.Errorf("%d of %d notices after the address was restricted", n, notices)
	}
	// Every other role is refused.
	for user, want := range map[string]int{rosaU: 403, danielU: 403, celia: 403, outsider: 403, marcus: 403, "": 403} {
		c := &apiClient{t: t, base: base, user: user}
		if code, b := body(c, "/table-rows?table=court"); code != want {
			t.Errorf("%q: %d %s", user, code, b)
		}
	}
	for path, want := range map[string]int{"/table-rows": 400, "/table-rows?table=pg_authid": 404, "/table-rows?table=court&table=court_case%3B--": 404} {
		if code, _ := body(admin, path); code != want {
			t.Errorf("%s: %d", path, code)
		}
	}

	// Each restriction takes the case out of every table: those reads are
	// audited one case at a time.
	partyID, _ := open.Tables["party"].Rows[0]["party_id"].(string)
	number, _ := open.Tables["case_number"].Rows[0]["number"].(string)
	hidden := func(what string) {
		t.Helper()
		_, text := readTables(t, admin, all...)
		for _, secret := range []string{caseID, partyID, number} {
			if strings.Contains(text, secret) {
				t.Errorf("%s: the System Admin still reads %s", what, secret)
			}
		}
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "rows-seal", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of February 1, 2027"}})
	hidden("sealed")
	mustCommit(t, wp, clerk, map[string]any{"type": "case.unseal", "requestId": "rows-unseal", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of February 2, 2027"}})
	if _, text := readTables(t, admin, "court_case"); !strings.Contains(text, caseID) {
		t.Error("the unsealed case is missing")
	}
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE filing SET confidential = true WHERE filing_id::text = $1`, filingID); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	hidden("confidential")
}
