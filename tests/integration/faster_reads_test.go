package integration

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/api"
	"openxcms/internal/olap"
	"openxcms/internal/queue"
	"openxcms/internal/reports"
)

// The reads of ADR 0066: each is checked against the rule or the plain
// computation it replaced.

// manyCases copies a case once for every way a filing and a restriction can
// stand on it, some with a break-glass grant.
func manyCases(t *testing.T, wp *writePath, caseID string) {
	t.Helper()
	for _, q := range []string{
		`CREATE TABLE shape AS SELECT gen_random_uuid() AS c, gen_random_uuid() AS f, * FROM
			unnest(ARRAY['none', 'open', 'confidential']) filed,
			unnest(ARRAY['none', 'seal', 'seal participants', 'seal nobody', 'seal ended', 'expunge', 'expunge ended', 'document']) kept,
			unnest(ARRAY[true, false]) granted`,
		`INSERT INTO filing SELECT (jsonb_populate_record(x, jsonb_build_object('filing_id', s.f, 'case_id', NULL, 'request_id', s.f, 'command_id', s.f, 'receipt_number', 'R-' || s.f, 'confidential', s.filed = 'confidential'))).*
			FROM shape s, filing x WHERE s.filed <> 'none' AND x.filing_id = (SELECT filing_id FROM court_case WHERE case_id = '` + caseID + `')`,
		`INSERT INTO court_case SELECT (jsonb_populate_record(x, jsonb_build_object('case_id', s.c, 'filing_id', CASE WHEN s.filed <> 'none' THEN s.f END))).*
			FROM shape s, court_case x WHERE x.case_id = '` + caseID + `'`,
		`INSERT INTO disclosure_restriction (restriction_id, case_id, rule, authority, target, audience, effective, case_event_id, kind, participants, ended_event_id)
			SELECT gen_random_uuid(), s.c, 'r', 'Fictional Rule 1', CASE s.kept WHEN 'document' THEN 'care_plan' ELSE 'case' END,
				CASE s.kept WHEN 'seal nobody' THEN '{}'::text[] ELSE '{clerk}' END, tstzrange(now(), NULL), e.case_event_id,
				CASE WHEN s.kept LIKE 'seal%' THEN 'seal' WHEN s.kept LIKE 'expunge%' THEN 'expunge' ELSE 'confidential' END,
				s.kept = 'seal participants', CASE WHEN s.kept LIKE '%ended' THEN e.case_event_id END
			FROM shape s, (SELECT min(case_event_id) AS case_event_id FROM case_event) e WHERE s.kept <> 'none'`,
		`INSERT INTO access_grant SELECT (jsonb_populate_record(NULL::access_grant, jsonb_build_object('grant_id', gen_random_uuid(), 'access_grant_id', gen_random_uuid(),
				'case_id', s.c, 'user_id', '` + danielU + `', 'reason', 'Fictional emergency', 'effective', tstzrange(now() - interval '1 hour', now() + interval '1 day'),
				'command_id', s.c, 'granted_at', now(), 'case_event_id', (SELECT min(case_event_id) FROM case_event)))).* FROM shape s WHERE s.granted`,
	} {
		if _, err := wp.primary.Pool.Exec(wp.ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
}

// Lists decide an ordinary case inside the query. That shortcut must give
// case_disclosure's answer for every kind of case and viewer.
func TestOrdinaryCasesFollowTheRule(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager))
	manyCases(t, wp, caseID)
	const rule = `case_disclosure(c.case_id, $1, $2, $3)`
	levels := map[string]int{}
	for _, viewer := range []string{rosaU, celia, danielU, strings.ToUpper(rosaU), "", "nobody", "00000000-0000-0000-0000-000000000000"} {
		for _, restricted := range []bool{true, false} {
			for _, staff := range []bool{true, false} {
				rows, err := wp.primary.Pool.Query(wp.ctx, `SELECT `+rule+`, `+api.CaseRules.Level+`, `+rule+` <> 'hidden', `+api.CaseRules.Visible+`,
					`+rule+` <> 'sealed', `+api.CaseRules.NotSealed+`, COALESCE(s.filed || ', ' || s.kept, 'the first case') FROM court_case c LEFT JOIN shape s ON s.c = c.case_id`, viewer, restricted, staff)
				if err != nil {
					t.Fatal(err)
				}
				var want, got, shape string
				var seen, sees, clear, clears bool
				if _, err := pgx.ForEachRow(rows, []any{&want, &got, &seen, &sees, &clear, &clears, &shape}, func() error {
					levels[want]++
					if want != got || seen != sees || clear != clears {
						t.Errorf("%q restricted=%t staff=%t, a case with %s: the rule says %s, the query %s (visible %t, not sealed %t)", viewer, restricted, staff, shape, want, got, sees, clears)
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, l := range []string{"open", "confidential", "sealed", "hidden"} {
		if levels[l] == 0 {
			t.Errorf("no case was %s, so that answer was not checked", l)
		}
	}
}

// An address that holds something other than an ID finds nothing, and is
// neither an error nor another spelling's record.
func TestIDsAreReadSafely(t *testing.T) {
	wp := newWritePath(t)
	for in, valid := range map[string]bool{rosaU: true, strings.ToUpper(rosaU): true, "": false, "nobody": false, rosaU + " x": false, "7b0c2a8e": false,
		"' OR true --": false, "７b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11": false, "{" + rosaU: false} {
		var got *string
		if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT as_id($1)::text`, in).Scan(&got); err != nil {
			t.Errorf("%q: %v", in, err)
		} else if (got != nil) != valid || valid && *got != rosaU {
			t.Errorf("%q was read as %v", in, got)
		}
	}
	rosa := wp.client(t, startAPI(t, wp), rosaU)
	for _, path := range []string{"/cases/nobody", "/hearings/nobody", "/parties/nobody", "/public/cases/nobody", "/public/parties/nobody", "/public/hearings/nobody"} {
		if code, _ := body(rosa, path); code != 404 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

// Every report gives the same answer whether the database narrows and counts
// its cases or Go is given all of them.
func TestReportsCountTheSameInTheDatabase(t *testing.T) {
	wp := newWritePath(t)
	now := pacific("2027-03-10 10:30")
	wp.proc.Now = func() time.Time { return now }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	manyCases(t, wp, caseID)
	// Cases on the edges of every window, some disposed, with hearings of
	// every outcome around now.
	for _, q := range []string{
		`UPDATE court_case c SET opened_at = timestamptz '2027-03-10 18:30Z' - (ARRAY['0', '1 microsecond', '29 days', '30 days', '31 days', '9 days 10 hours 30 minutes', '364 days', '1 year', '1 year 1 microsecond', '2 years', '2 years 1 hour', '40 months', '-1 microsecond', '-3 days'])[1 + x.n % 14]::interval
			FROM (SELECT case_id, row_number() OVER (ORDER BY case_id) AS n FROM court_case) x WHERE x.case_id = c.case_id`,
		`INSERT INTO case_event (case_id, revision, event_code, from_state, to_state, case_type_version_id, actor, occurred_at, outcome, command_id)
			SELECT c.case_id, 900, 'closed', 'before', (SELECT s->>'code' FROM jsonb_array_elements(t.definition->'states') s WHERE (s->>'terminal')::boolean LIMIT 1),
				c.case_type_version_id, 'test', timestamptz '2027-03-10 18:30Z' - ((ascii(left(c.case_id::text, 1)) % 7) * interval '61 days'), '{}', gen_random_uuid()
			FROM court_case c JOIN case_type_version t USING (case_type_version_id) WHERE right(c.case_id::text, 1) < '8'`,
		`UPDATE court_case c SET state = e.to_state FROM case_event e WHERE e.case_id = c.case_id AND e.revision = 900`,
		`CREATE TABLE sitting AS SELECT gen_random_uuid() AS h, gen_random_uuid() AS s, c.case_id, row_number() OVER (ORDER BY c.case_id, k) AS n
			FROM court_case c, generate_series(1, 3) k`,
		`INSERT INTO calendar_session (session_id, court_id, starts_at, location, command_id) SELECT s, (SELECT court_id FROM court LIMIT 1),
			timestamptz '2027-03-10 18:30Z' + ((n * 37) % 260 - 130) * interval '1 day', 'Courtroom ' || n % 4, gen_random_uuid() FROM sitting`,
		`INSERT INTO hearing (hearing_id, session_id, case_id, purpose, command_id) SELECT h, s, case_id, 'Status ' || n % 3, gen_random_uuid() FROM sitting`,
		`INSERT INTO hearing_outcome SELECT (jsonb_populate_record(NULL::hearing_outcome, jsonb_build_object('hearing_id', h, 'outcome', (ARRAY['held', 'decided', 'continued', 'vacated'])[1 + n % 4],
			'recorded_at', now(), 'command_id', h, 'case_event_id', (SELECT min(case_event_id) FROM case_event)))).* FROM sitting WHERE n % 5 <> 0`,
	} {
		if _, err := wp.primary.Pool.Exec(wp.ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	wp.waitReplica(t, wp.lastLSN(t))
	for _, id := range []string{"caseload", "filings", "pendingAge", "timeToDisposition", "hearingCertainty", "upcomingHearings", "judgeWorkload", "guardianship",
		"clearance", "caseFlow", "filingCohorts", "hearingOutcomes", "hearingDemand", "protectiveOrders"} {
		var got map[string]any
		if code := clerk.do("GET", "/reports/"+id+"?rows=all", "", nil, &got); code != 200 {
			t.Errorf("%s: %d", id, code)
			continue
		}
		want := wp.plainReport(t, rosaU, id, now)
		for _, part := range []string{"stats", "series", "rows", "total"} {
			if !reflect.DeepEqual(got[part], want[part]) {
				a, b := fmt.Sprint(got[part]), fmt.Sprint(want[part])
				at := 0
				for at < min(len(a), len(b)) && a[at] == b[at] {
					at++
				}
				at = max(0, at-120)
				t.Errorf("%s: %s differ\ndatabase %.300s\nplain    %.300s", id, part, a[at:], b[at:])
			}
		}
		if id != "protectiveOrders" && fmt.Sprint(want["stats"]) == "map[]" {
			t.Errorf("%s compared nothing", id)
		}
	}
}

// Search finds the start of any word, in any order, in names, captions, and
// numbers, whatever its length or alphabet.
func TestSearchByWordsUsesTheSameWords(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE case_caption SET recorded_during = tstzrange(lower(recorded_during), now()) WHERE case_id = as_id($1) AND upper_inf(recorded_during)`, caseID); err != nil {
		t.Fatal(err)
	}
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO case_caption (case_caption_id, case_id, caption, valid_during, recorded_during, source_kind, command_id)
		VALUES (gen_random_uuid(), as_id($1), 'In re Zoë O''Brien-Łukasz (50% "Trust")', daterange('2020-01-01', NULL), tstzrange(now(), NULL), 'conversion', gen_random_uuid())`, caseID); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, wp.lastLSN(t))
	var number string
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT number FROM case_number WHERE case_id = as_id($1)`, caseID).Scan(&number); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]bool{"zoë": true, "ZOË": true, "z": true, "zo łuk": true, "łuk zo": true, "brien": true, "o'b": true, "50%": true, "trust": true, `("t`: false, `"tru`: true,
		"rien": false, "ukasz": false, "zoe": false, "zoë smith": false, number: true, number[:6]: true, number + " zoë": true, strings.ToLower(number): true, "%": false, "in re zoë o'brien-łukasz": true} {
		code, b := body(clerk, "/search?q="+url.QueryEscape(q))
		if code != 200 || strings.Contains(b, caseID) != want {
			t.Errorf("search %q: %d, found %t, want %t", q, code, !want, want)
		}
	}
}

// A processor takes partitions on pooled connections. A released one must
// keep no lock, and a broken one must not go back to the pool.
func TestLeasesReturnTheirConnections(t *testing.T) {
	wp := newWritePath(t)
	locks := func() int {
		return wp.count(t, wp.queue.Pool, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND classid = `+strconv.Itoa(os.Getpid())+` AND objid IN (61, 62) AND objsubid = 2`)
	}
	for range 20 {
		l, err := queue.TryLease(wp.ctx, wp.queue, 61)
		if err != nil || l == nil {
			t.Fatal(l, err)
		}
		if again, err := queue.TryLease(wp.ctx, wp.queue, 61); err != nil || again != nil {
			t.Fatalf("one partition was leased twice: %v %v", again, err)
		}
		l.Release(wp.ctx)
	}
	if n := locks(); n != 0 {
		t.Errorf("%d locks are still held", n)
	}
	if n := wp.queue.Pool.Stat().TotalConns(); n > 3 {
		t.Errorf("%d connections for one lease at a time", n)
	}
	// The session dies while the lease is held.
	l, err := queue.TryLease(wp.ctx, wp.queue, 62)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	if _, err := wp.queue.Pool.Exec(wp.ctx, `SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory' AND classid = `+strconv.Itoa(os.Getpid())+` AND objid = 62 AND objsubid = 2`); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !l.Held(wp.ctx) })
	l.Release(wp.ctx)
	l.Release(wp.ctx) // harmless
	var next *queue.Lease
	waitFor(t, func() bool { // once the server has ended the session
		if next, err = queue.TryLease(wp.ctx, wp.queue, 62); err != nil {
			t.Fatal(err)
		}
		return next != nil
	})
	next.Release(wp.ctx)
	if n := locks(); n != 0 || wp.queue.Pool.Stat().AcquiredConns() != 0 {
		t.Errorf("%d locks, %d connections still in use", n, wp.queue.Pool.Stat().AcquiredConns())
	}
}

// plainReport computes a report the plain way: every case the rule lets the
// user (who reads confidential filings) see, with every hearing, given to Go.
func (wp *writePath) plainReport(t *testing.T, user, id string, now time.Time) map[string]any {
	t.Helper()
	f := reports.Facts{Cases: []reports.Case{}, Hearings: []reports.Hearing{}, Orders: []reports.Order{}}
	rows, err := wp.primary.Pool.Query(wp.ctx, `SELECT c.case_id::text, COALESCE(n.number, ''),
			CASE case_disclosure(c.case_id, $1, true, true) WHEN 'sealed' THEN 'Sealed case' ELSE COALESCE(cap.caption, '') END,
			t.practice_area, t.definition->'caseType'->>'title',
			COALESCE((SELECT s->>'name' FROM jsonb_array_elements(t.definition->'states') s WHERE s->>'code' = c.state), c.state),
			COALESCE((SELECT u.display_name FROM judicial_assignment a JOIN app_user u ON u.user_id = a.judge_id WHERE a.case_id = c.case_id AND a.until_at IS NULL), ''),
			COALESCE(f.received_at, c.opened_at), `+olap.DisposedSQL+`, COALESCE(f.confidential, false) OR case_disclosure(c.case_id, $1, true, true) <> 'open'
		FROM court_case c JOIN case_type_version t USING (case_type_version_id) LEFT JOIN filing f ON f.filing_id = c.filing_id
			LEFT JOIN case_number n ON n.case_id = c.case_id LEFT JOIN case_caption_current cap ON cap.case_id = c.case_id AND upper_inf(cap.valid_during)
		WHERE case_disclosure(c.case_id, $1, true, true) <> 'hidden'`, user)
	if err != nil {
		t.Fatal(err)
	}
	var c reports.Case
	if _, err := pgx.ForEachRow(rows, []any{&c.ID, &c.Number, &c.Caption, &c.Practice, &c.Type, &c.Status, &c.Judge, &c.Filed, &c.Disposed, &c.Confidential}, func() error {
		f.Cases = append(f.Cases, c)
		c = reports.Case{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rows, err = wp.primary.Pool.Query(wp.ctx, `SELECT h.hearing_id::text, h.case_id::text, cs.starts_at, h.purpose, cs.location, COALESCE(u.display_name, ''), COALESCE(o.outcome, 'scheduled')
		FROM hearing h JOIN calendar_session cs USING (session_id) LEFT JOIN app_user u ON u.user_id = cs.judicial_officer LEFT JOIN hearing_outcome o USING (hearing_id)
		ORDER BY cs.starts_at, h.hearing_id`); err != nil {
		t.Fatal(err)
	}
	var h reports.Hearing
	if _, err := pgx.ForEachRow(rows, []any{&h.ID, &h.CaseID, &h.Start, &h.Type, &h.Courtroom, &h.Judge, &h.Status}, func() error {
		f.Hearings = append(f.Hearings, h)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) < 20 || len(f.Hearings) < 100 {
		t.Fatalf("only %d cases and %d hearings to compare", len(f.Cases), len(f.Hearings))
	}
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	res, _ := reports.Run(id, f, reports.Options{Now: now, Zone: zone, Limit: reports.MaxLimit})
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
