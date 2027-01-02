package integration

import (
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/engine"
	"openxcms/internal/publicview"
)

// Warrants, bonds, and protection orders are kept on the primary, shown on
// the case and in the case lists to the court's staff alone, and stay
// listed as open until they end (UI-45, UI-27). A dependency case shows its
// time limits (UI-42), the public finds a citation by its number (UI-46),
// and a party in many cases is listed (UI-47).
func TestStandingOrdersAndCaseLists(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	addOutsider(t, wp)
	wp.proc.Project = publicview.DefaultPolicy.Project
	felony := publishWithoutFilingGuards(t, wp, "criminal-felony-counts.v3")
	child := publishWithoutFilingGuards(t, wp, "dependency.v1")
	citation := publishWithoutFilingGuards(t, wp, "traffic-citation.v2")
	estate := publishWithoutFilingGuards(t, wp, "estate.v1")
	var clock atomic.Value
	clock.Store(pacific("2027-01-04 09:00"))
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	clerk, outside := wp.client(t, base, rosaU), wp.client(t, base, outsider)

	step := func(d *engine.Definition, id uuid.UUID, typ, event string, rev int, input map[string]any, at, want string) uuid.UUID {
		t.Helper()
		target, body := map[string]any{"caseId": id}, map[string]any{"event": event, "input": input}
		if typ == "case.open" {
			target = map[string]any{"court": "EXAMPLE-PROBATE", "caseType": d.CaseType.Code}
			body["caption"] = "Fictional " + d.CaseType.Code
		} else {
			body["expectedRevision"] = rev
		}
		clock.Store(pacific(at))
		_, cmd := clerk.command(map[string]any{"type": typ, "requestId": uuid.NewString(), "target": target, "input": body})
		ev := clerk.outcome(cmd)
		reason, _ := ev["reason"].(string)
		if want == "" && ev["outcome"] != "committed" || want != "" && (ev["outcome"] != "rejected" || !strings.Contains(reason, want)) {
			t.Fatalf("%s at %s: %v, want %q", event, at, ev, want)
		}
		if opened, ok := ev["caseId"].(string); ok {
			return uuid.MustParse(opened)
		}
		return id
	}
	order := map[string]any{"signed": true, "document": wp.document(t, "order")}
	rows := func(m map[string]any, key string) []any { r, _ := m[key].([]any); return r }
	listed := func(list string, id uuid.UUID) map[string]any {
		t.Helper()
		wp.waitReplica(t, "")
		var out []map[string]any
		clerk.do("GET", "/case-lists/"+list+"/cases", "", nil, &out)
		for _, r := range out {
			if r["id"] == id.String() {
				return r
			}
		}
		t.Fatalf("case %s is not in %s", id, list)
		return nil
	}

	cr := step(felony, uuid.Nil, "case.open", "file_charges", 0, map[string]any{
		"participants": []any{map[string]any{"id": "state", "role": "prosecution", "name": "State of Riverbend"}, map[string]any{"id": "vale", "role": "defendant", "name": "Rowan Vale"}},
		"counts":       []any{map[string]any{"defendant": "vale", "number": 1, "statute": "RC 12.04", "level": "felony", "offenseDate": "2027-10-01", "noArrestReason": "Summons"}}}, "2027-10-05 09:00", "")
	step(felony, cr, "case.event", "post_bond", 1, map[string]any{"participant": "vale", "detail": "Surety", "amount": "5000.00 USD"}, "2027-10-06 09:00", "")
	step(felony, cr, "case.event", "issue_warrant", 2, map[string]any{"participant": "vale", "detail": "Failure to appear", "order": order}, "2027-10-20 14:00", "")
	step(felony, cr, "case.event", "issue_warrant", 3, map[string]any{"participant": "vale", "detail": "Failure to appear", "order": order}, "2027-10-20 14:10", "already in effect")
	if r := listed("cr", cr); r["hasWarrant"] != true || r["hasBond"] != true || r["hasProtectionOrder"] != nil {
		t.Errorf("listed as %v", r)
	}
	var cs map[string]any
	clerk.do("GET", "/cases/"+cr.String(), "", nil, &cs)
	if len(rows(cs, "standingOrders")) != 2 || len(rows(cs, "warrants")) != 1 || rows(cs, "warrants")[0].(map[string]any)["who"] != "Rowan Vale" {
		t.Errorf("orders %v, warrants %v", cs["standingOrders"], cs["warrants"])
	}
	kinds := map[string]int{}
	for _, r := range rows(cs, "beforeClosing") {
		kinds[r.(map[string]any)["kind"].(string)]++
	}
	if kinds["Warrant"] != 1 || kinds["Bond"] != 1 || kinds["Task"] != 1 {
		t.Errorf("before closing %v", cs["beforeClosing"])
	}
	// Neither the public nor an account with no role learns of the warrant.
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM public_docket WHERE case_id = $1 AND text ILIKE '%warrant%'`, cr); n != 0 {
		t.Error("the public docket names the warrant")
	}
	if code := outside.do("GET", "/cases/"+cr.String(), "", nil, nil); code != 404 {
		t.Errorf("an outsider read the case: %d", code)
	}
	step(felony, cr, "case.event", "end_warrant", 3, map[string]any{"id": "warrant-1", "reason": "recalled"}, "2027-10-22 09:00", "")
	step(felony, cr, "case.event", "end_warrant", 4, map[string]any{"id": "warrant-1", "reason": "recalled"}, "2027-10-22 09:10", "ended on 2027-10-22")
	if r := listed("cr", cr); r["hasWarrant"] != nil || r["hasBond"] != true {
		t.Errorf("after the recall, listed as %v", r)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_standing WHERE case_id = $1 AND (kind = 'warrant' AND ended_on = '2027-10-22' AND end_reason = 'recalled'
		OR kind = 'bond' AND ended_on IS NULL AND amount_minor = 500000 AND currency = 'USD')`, cr); n != 2 {
		t.Errorf("rows on the primary: %d", n)
	}

	jv := step(child, uuid.Nil, "case.open", "file_petition", 0, map[string]any{"placed_on": "2027-06-01", "participants": []any{
		map[string]any{"id": "agency", "role": "agency", "name": "Riverbend Children's Services"}, map[string]any{"id": "child", "role": "child", "name": "Sky Lark"},
		map[string]any{"id": "parent", "role": "parent", "name": "Avery Lark"}}}, "2027-06-02 09:00", "")
	step(child, jv, "case.event", "issue_protection_order", 1, map[string]any{"participant": "parent", "detail": "No contact", "order": order}, "2027-06-03 09:00", "needs its last day")
	step(child, jv, "case.event", "issue_protection_order", 1, map[string]any{"participant": "parent", "detail": "No contact", "until": "2030-06-02", "order": order}, "2027-06-03 09:00", "")
	if r := listed("fl", jv); r["hasProtectionOrder"] != true {
		t.Errorf("listed as %v", r)
	}
	var dep map[string]any
	clerk.do("GET", "/cases/"+jv.String(), "", nil, &dep)
	if len(rows(dep, "unservedOrders")) != 1 {
		t.Errorf("not served yet %v", dep["unservedOrders"])
	}
	step(child, jv, "case.event", "serve_protection_order", 2, map[string]any{"id": "protection-order-1", "on": "2027-06-04"}, "2027-06-05 09:00", "")
	wp.waitReplica(t, "")
	var after map[string]any
	clerk.do("GET", "/cases/"+jv.String(), "", nil, &after)
	if len(rows(after, "unservedOrders")) != 0 || rows(after, "standingOrders")[0].(map[string]any)["served"] != "2027-06-04" {
		t.Errorf("served %v", after["standingOrders"])
	}
	due := map[string]any{}
	for _, d := range rows(dep, "openDeadlines") {
		due[d.(map[string]any)["rule"].(string)] = d.(map[string]any)["due"]
	}
	if len(due) != 3 || due["probable_cause_due"] != "2027-06-04" || due["adjudication_due"] == nil || due["permanency_due"] != "2028-06-01" {
		t.Errorf("time limits %v", due)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM public_case WHERE case_id = $1`, jv); n != 0 {
		t.Error("a dependency case is public")
	}

	ticket := func(number string) map[string]any {
		return map[string]any{"citationDate": "2027-08-01", "citation_number": number,
			"participants": []any{map[string]any{"id": "state", "role": "prosecution", "name": "State of Riverbend"}, map[string]any{"id": "driver", "role": "defendant", "name": "Quinn Harlow"}},
			"counts":       []any{map[string]any{"defendant": "driver", "number": 1, "statute": "RC 70.01", "level": "infraction", "offenseDate": "2027-08-01"}}}
	}
	step(citation, uuid.Nil, "case.open", "file_citation", 0, ticket("no good"), "2027-08-02 09:00", "not valid")
	tr := step(citation, uuid.Nil, "case.open", "file_citation", 0, ticket("RB-27-004512"), "2027-08-02 09:10", "")
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM public_case WHERE case_id = $1 AND words LIKE '% rb-27-004512%' AND caption NOT ILIKE '%4512%'`, tr); n != 1 {
		t.Error("the public search does not know the citation number, or the page shows it")
	}

	// An estate's letters, and another party record with the same name.
	people := func(rep string) map[string]any {
		return map[string]any{"participants": []any{map[string]any{"id": "decedent", "role": "decedent", "name": "Marlow Lark"},
			map[string]any{"id": "rep", "role": "personal_representative", "name": rep}}}
	}
	pr := step(estate, uuid.Nil, "case.open", "file_petition", 0, people("Avery LARK"), "2027-08-03 09:00", "")
	step(estate, pr, "case.event", "issue_letters", 1, map[string]any{"participant": "rep", "detail": "Full authority", "order": order}, "2027-08-04 09:00", "")
	wp.waitReplica(t, "")
	var est map[string]any
	clerk.do("GET", "/cases/"+pr.String(), "", nil, &est)
	if o := rows(est, "standingOrders"); len(o) != 1 || o[0].(map[string]any)["kind"] != "Letters" || o[0].(map[string]any)["status"] != "In effect" {
		t.Errorf("letters %v", o)
	}
	if m := rows(est, "sameName"); len(m) != 1 || m[0].(map[string]any)["caseId"] != jv.String() {
		t.Errorf("same name in other cases %v", m)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'party_name_legal' AND $1 <> ''`, "x"); n != 1 {
		t.Error("the name search has no index")
	}

	// Staff find the citation by its number, given in full.
	var hits []map[string]any
	find := func(c *apiClient, q string) int {
		t.Helper()
		hits = nil
		c.do("GET", "/search?q="+url.QueryEscape(q), "", nil, &hits)
		return len(hits)
	}
	if find(clerk, "rb-27-004512") != 1 || hits[0]["id"] != tr.String() || find(clerk, "RB-27-00451") != 0 || find(outside, "RB-27-004512") != 0 {
		t.Errorf("by citation number: %v", hits)
	}
	// By address: the driver, but not the parent with a protection order, nor
	// the estate's representative, who has the same name.
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO party_address (party_address_id, party_id, purpose, address, valid_during, recorded_during, source_kind, command_id)
		SELECT gen_random_uuid(), party_id, 'mailing', '12 Fictional Way, Testville', '[2027-01-01,)', '[2027-01-01,)', 'clerk_entry', gen_random_uuid()
		FROM case_participation WHERE participant_key IN ('driver', 'parent', 'rep')`); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	if find(clerk, "12 fictional way, test") != 1 || hits[0]["title"] != "Quinn Harlow" || strings.Contains(fmt.Sprint(hits), "Way") {
		t.Errorf("by address: %v", hits)
	}
	if n := find(clerk, "fictional way"); n != 0 {
		t.Errorf("a street without a number found %v", hits)
	}
	if n := find(wp.client(t, base, celia), "12 fictional way"); n != 0 {
		t.Errorf("a judge, without the right, found %v", hits)
	}

	// Parties in many cases. One party is put in all of them; the others
	// each have a record in one case.
	var state string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT party_id::text FROM case_participation WHERE case_id = $1 AND participant_key = 'state'`, cr).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE case_participation SET party_id = $1 WHERE participant_key IN ('state', 'agency', 'decedent')`, state); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	var lists []map[string]any
	clerk.do("GET", "/party-lists", "", nil, &lists)
	count := -1.0
	for _, l := range lists {
		if l["id"] == "frequent" {
			count, _ = l["count"].(float64)
		}
	}
	var frequent []map[string]any
	if code := clerk.do("GET", "/party-lists/frequent/parties", "", nil, &frequent); code != 200 || count != 1 || len(frequent) != 1 || frequent[0]["id"] != state {
		t.Errorf("parties in many cases: %d, counted %v, listed %d", code, count, len(frequent))
	}
	if code := outside.do("GET", "/party-lists/frequent/parties", "", nil, &frequent); code == 200 && len(frequent) != 0 {
		t.Errorf("an outsider's list: %v", frequent)
	}
}
