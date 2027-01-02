package integration

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/queue"
	"openxcms/internal/reports"
)

// openCase files a petition, accepts it, and returns the case.
func openCase(t *testing.T, wp *writePath, filer, clerk, manager *apiClient) (caseID, filingID string) {
	t.Helper()
	d := mustJSON(t, "../../definitions/examples/conservatorship-estate.v3.yaml")
	mustCommit(t, wp, manager, map[string]any{"type": "caseType.publish", "requestId": "pub", "target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}, "input": map[string]any{"definition": d}})
	filed := mustCommit(t, wp, filer, map[string]any{"type": "filing.submit", "requestId": "pet", "input": wp.packet(t, "GC-PETITION-PACKET")})
	filingID = filed["filingId"].(string)
	opened := mustCommit(t, wp, clerk, map[string]any{"type": "filing.accept", "requestId": "acc", "target": map[string]string{"list": "filing-" + filingID}})
	return opened["caseId"].(string), filingID
}

// settle enqueues a command and waits for the running processor's outcome.
func (wp *writePath) settle(t *testing.T, authority, typ, key string, target, input any) (st queue.Status) {
	t.Helper()
	tb, _ := json.Marshal(target)
	ib, _ := json.Marshal(input)
	cmd, err := queue.Enqueue(wp.ctx, wp.queue, queue.Submission{Authority: authority, RequestID: uuid.NewString(), PartitionKey: key,
		Body: queue.Body{Type: typ, Target: tb, Input: ib}})
	if err != nil {
		t.Fatal(err)
	}
	for range 2000 {
		if st = wp.status(t, cmd.ID); st.State != "pending" && st.State != "processing" {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	return st
}

// Every command, sent with a target or an input that makes no sense, is
// refused with a reason a person can read. None is retried as a failure,
// and none changes the record.
func TestCommandsRefuseNonsense(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	caseID, filingID := openCase(t, wp, wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager))
	before := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_event`)
	const nobody = "00000000-0000-4000-8000-000000000000"
	account, group := "5b0b5d0e-6d6f-4a5e-9a41-0f0c5e0a7a11", "9c1f0b7e-2f45-4c1b-8a3a-4e1a2b3c4d5e"
	for _, typ := range slices.Sorted(maps.Keys(handlers(wp.lib))) {
		key, target, unknown := caseID, map[string]any{"caseId": caseID}, map[string]any{"caseId": nobody}
		switch {
		case strings.HasPrefix(typ, "account."):
			key, target, unknown = "account:"+account, map[string]any{"userId": account}, map[string]any{"userId": nobody}
		case strings.HasPrefix(typ, "group."):
			key, target, unknown = "group:"+group, map[string]any{"groupId": group}, map[string]any{"groupId": nobody}
		case strings.HasPrefix(typ, "role."):
			key, target, unknown = "role:new", map[string]any{"role": "no_such_role"}, map[string]any{"role": 7}
		case strings.HasPrefix(typ, "filing.") || strings.HasPrefix(typ, "review.") || typ == "task.assign":
			key, target, unknown = filingID, map[string]any{"filingId": filingID}, map[string]any{"filingId": nobody}
		case typ == "caseType.publish":
			key, target, unknown = "caseType:EXAMPLE-PROBATE:GC-CONS-ESTATE", map[string]any{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}, map[string]any{"court": "NOWHERE", "caseType": "GC-CONS-ESTATE"}
		}
		long := strings.Repeat("ñ", 5001)
		for _, c := range []struct {
			name          string
			target, input any
		}{
			{"a target that is text", "x", map[string]any{}},
			{"a target that does not exist", unknown, map[string]any{}},
			{"an input that is text", target, "x"},
			{"an input nobody asked for", target, map[string]any{"noSuchField": true}},
			{"long text everywhere", target, map[string]any{"text": long, "reason": long, "note": long, "description": long, "name": long, "displayName": long}},
		} {
			for _, who := range []string{rosaU, configManager, moU} {
				t.Run(fmt.Sprintf("%s/%s/%s", typ, c.name, who[:4]), func(t *testing.T) {
					st := wp.settle(t, who, typ, key, c.target, c.input)
					if st.State == "committed" && harmless[typ] {
						return
					}
					if st.State != "rejected" || len(st.Reason) < 10 || strings.Contains(st.Reason, "SQLSTATE") {
						t.Errorf("%s %q %q", st.State, st.Reason, st.LastError)
					}
				})
			}
		}
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_event`); n != before+2 { // the hearing set, and vacated
		t.Errorf("%d events became %d", before, n)
	}
}

// harmless commands need no input, and ignore the selection a screen sends.
var harmless = map[string]bool{"hearing.set": true, "hearing.vacate": true}

// Notes, flags, annotations, and bookmarks refuse what they cannot keep, at
// exact limits counted in characters, and reach every kind of record.
func TestAnnotationsAtTheirLimits(t *testing.T) {
	wp := newWritePath(t)
	if wp.annot == nil {
		t.Skip("set OPENXCMS_TEST_ANNOTATION_URL (scripts/dev-db.sh env)")
	}
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	filer, clerk, examiner := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager)
	caseID, filingID := openCase(t, wp, filer, clerk, examiner)
	lsn := mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "h", "target": map[string]string{"list": caseID}})["lsn"].(string)
	wp.waitReplica(t, lsn)
	one := func(sql string) (id string) {
		t.Helper()
		if err := wp.primary.Pool.QueryRow(wp.ctx, sql, caseID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	party := one(`SELECT party_id::text FROM case_participation WHERE case_id = $1 ORDER BY from_at, participant_key LIMIT 1`)
	hearing := one(`SELECT hearing_id::text FROM hearing WHERE case_id = $1`)
	task := "filing-" + filingID
	enye := func(n int) string { return strings.Repeat("ñ", n) }
	list := func(n int) (out []any) {
		for range n {
			out = append(out, map[string]any{"kind": "user", "id": rosaU})
		}
		return out
	}
	change := func(col, val string) map[string]any { return map[string]any{"column": col, "value": val} }
	n := 0
	for _, c := range []struct {
		name, typ, table, id string
		input                map[string]any
		reason               string // "" commits
	}{
		{"a note of 4,000 characters", "note.add", "court_case", caseID, map[string]any{"text": enye(4000)}, ""},
		{"a note one longer", "note.add", "court_case", caseID, map[string]any{"text": enye(4001)}, "Notes are limited to 4000 characters."},
		{"a note of spaces", "note.add", "court_case", caseID, map[string]any{"text": " \n\t\u00a0"}, "The message is empty."},
		{"a note that is a number", "note.add", "party", party, map[string]any{"text": 7}, "The message is empty."},
		{"a note on a hearing", "note.add", "hearing", hearing, map[string]any{"text": "x"}, "Notes can be added to a known case, party, or task."},
		{"a note with recipients", "note.add", "court_case", caseID, map[string]any{"text": "x", "recipients": list(1)}, "Only flags have recipients."},
		{"a note on a party", "note.add", "party", party, map[string]any{"text": "Fictional: speaks Ñuu Savi."}, ""},
		{"a flag to 20 people", "note.flag", "task", task, map[string]any{"text": "x", "recipients": list(20)}, ""},
		{"a flag to 21", "note.flag", "task", task, map[string]any{"text": "x", "recipients": list(21)}, "A flag can name at most 20 users and groups."},
		{"a flag to text", "note.flag", "task", task, map[string]any{"text": "x", "recipients": "everyone"}, "Recipients must be a list."},
		{"a flag to nobody known", "note.flag", "task", task, map[string]any{"text": "x", "recipients": []any{map[string]any{"kind": "user", "id": "' OR true --"}}}, "A recipient is not a known user or group."},
		{"a flag to a kind that is not one", "note.flag", "task", task, map[string]any{"text": "x", "recipients": []any{map[string]any{"kind": "court", "id": rosaU}}}, "A recipient is not a known user or group."},
		{"an annotation of 500 characters", "annotation.set", "party", party, map[string]any{"changes": []any{change("phone", enye(500)), change("address", "Fictional Way 1")}}, ""},
		{"an annotation one longer", "annotation.set", "party", party, map[string]any{"changes": []any{change("phone", enye(501))}}, "Annotations are limited to 500 characters."},
		{"the same field twice", "annotation.set", "party", party, map[string]any{"changes": []any{change("name", "a"), change("name", "b")}}, `"name" cannot be annotated.`},
		{"a field in capitals", "annotation.set", "party", party, map[string]any{"changes": []any{change("Name", "a")}}, `"Name" cannot be annotated.`},
		{"a case's field on a party", "annotation.set", "party", party, map[string]any{"changes": []any{change("judge", "a")}}, `"judge" cannot be annotated.`},
		{"no changes", "annotation.set", "court_case", caseID, map[string]any{"changes": []any{}}, "Send between one and 4 changes."},
		{"an annotation of a task", "annotation.set", "task", task, map[string]any{"changes": []any{change("name", "a")}}, "Only cases and parties can be annotated."},
		{"an annotation withdrawn", "annotation.set", "party", party, map[string]any{"changes": []any{change("phone", "  ")}}, ""},
		{"a hearing bookmarked", "bookmark.set", "hearing", hearing, map[string]any{"on": true}, ""},
		{"a party bookmarked", "bookmark.set", "party", party, map[string]any{"on": true}, ""},
		{"a task bookmarked", "bookmark.set", "task", task, map[string]any{"on": true}, ""},
		{"a case bookmarked", "bookmark.set", "court_case", caseID, map[string]any{"on": true}, ""},
		{"a bookmark on or off in words", "bookmark.set", "party", party, map[string]any{"on": "true"}, "A bookmark names a case, party, hearing, task, or account, and whether it is on."},
		{"a bookmark with a note", "bookmark.set", "party", party, map[string]any{"on": true, "text": "x"}, "A bookmark has only a table, a row, and whether it is on."},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.input["table"] = c.table
			if c.typ == "bookmark.set" {
				c.input["row"] = c.id
			}
			n++
			code, id := clerk.command(map[string]any{"type": c.typ, "requestId": fmt.Sprint("limit-", n), "target": map[string]string{"list": c.id}, "input": c.input})
			if code != http.StatusAccepted {
				t.Fatalf("%d", code)
			}
			ev := clerk.outcome(id)
			if got, _ := ev["reason"].(string); got != c.reason || (ev["outcome"] == "committed") != (c.reason == "") {
				t.Errorf("%v %q", ev["outcome"], got)
			}
		})
	}
	var marks []map[string]any
	clerk.do("GET", "/bookmarks", "", nil, &marks)
	var order []string
	for _, m := range marks {
		order = append(order, m["table"].(string))
	}
	if got := strings.Join(order, " "); got != "court_case party hearing task" {
		t.Errorf("bookmarks by kind: %s", got)
	}
	for _, path := range []string{"/dashboard/flags", "/dashboard/annotations", "/dashboard/changes", "/notices", "/parties/" + party, "/hearings/" + hearing} {
		if code := examiner.do("GET", path, "", nil, nil); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
	}
}

var reportIDs = strings.Fields(`caseload filings pendingAge clearance caseFlow filingCohorts hearingOutcomes hearingDemand timeToDisposition
	hearingCertainty upcomingHearings judgeWorkload guardianship protectiveOrders nodsCases cspCaseload oversight filingReviews`)

// Every report answers over the court's own records, for each role.
func TestEveryReportAnswers(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	clerk, examiner := wp.client(t, base, rosaU), wp.client(t, base, configManager)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), clerk, examiner)
	wp.waitReplica(t, mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "h", "target": map[string]string{"list": caseID}})["lsn"].(string))
	for _, id := range reportIDs {
		for _, c := range []*apiClient{clerk, examiner, wp.client(t, base, moU)} {
			t.Run(id+" as "+c.user[:4], func(t *testing.T) {
				var res reports.Result
				if code := c.do("GET", "/reports/"+id+"?asOf=2027-02-03", "", nil, &res); code != http.StatusOK && code != http.StatusForbidden {
					t.Errorf("%d", code)
				}
			})
		}
	}
	for id, want := range map[string]int{"caseloads": http.StatusNotFound, "se%C3%B1al": http.StatusNotFound, "caseload%00": http.StatusBadRequest} {
		if code := clerk.do("GET", "/reports/"+id, "", nil, nil); code != want {
			t.Errorf("an unknown report %s: %d", id, code)
		}
	}
}
