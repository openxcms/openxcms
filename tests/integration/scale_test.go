package integration

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The workspace's pages with a full court's cases. It runs with 2,000 cases
// and checks only that each page answers; OPENXCMS_TEST_SCALE=50000 also
// holds each page to the read budget and, with -v, prints the times
// (ADR 0066).
func TestPagesAtScale(t *testing.T) {
	n, strict := "2000", false
	if v := os.Getenv("OPENXCMS_TEST_SCALE"); v != "" {
		if _, err := strconv.Atoi(v); err != nil {
			t.Fatal("OPENXCMS_TEST_SCALE must be a number of cases")
		}
		n, strict = v, true
	}
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	id, _ := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	for _, q := range []string{
		`CREATE TABLE many AS SELECT g, gen_random_uuid() c, gen_random_uuid() p, gen_random_uuid() s FROM generate_series(1, ` + n + `) g`,
		`INSERT INTO court_case (case_id, court_id, case_type_version_id, state, revision, opened_at, command_id)
			SELECT m.c, x.court_id, x.case_type_version_id, x.state, 1, x.opened_at - m.g * interval '20 minutes', x.command_id FROM many m, court_case x WHERE x.case_id = '` + id + `'`,
		`INSERT INTO case_number SELECT m.c, x.court_id, 'SCALE', '26-SC-' || lpad(m.g::text, 6, '0'), now() FROM many m, (SELECT court_id FROM court LIMIT 1) x`,
		`INSERT INTO case_caption (case_caption_id, case_id, caption, valid_during, recorded_during, source_kind, command_id)
			SELECT gen_random_uuid(), m.c, 'In re Fictional ' || md5(m.g::text), daterange('2020-01-01', NULL), tstzrange(now(), NULL), 'conversion', gen_random_uuid() FROM many m`,
		`INSERT INTO party SELECT m.p, 'person', now(), gen_random_uuid() FROM many m`,
		`INSERT INTO party_name (party_name_id, party_id, name_type, full_name, valid_during, recorded_during, source_kind, command_id)
			SELECT gen_random_uuid(), m.p, 'legal', 'Fictional ' || md5(m.g::text), daterange('2020-01-01', NULL), tstzrange(now(), NULL), 'conversion', gen_random_uuid() FROM many m`,
		`INSERT INTO case_participation (case_id, participant_key, role, party_id, from_at, command_id) SELECT m.c, 'p1', 'respondent', m.p, now(), gen_random_uuid() FROM many m`,
		`INSERT INTO calendar_session (session_id, court_id, starts_at, location, command_id)
			SELECT m.s, x.court_id, timestamptz '2027-03-01 17:00Z' + (m.g % 250) * interval '1 day', 'Courtroom 1', gen_random_uuid() FROM many m, (SELECT court_id FROM court LIMIT 1) x WHERE m.g % 5 = 0`,
		`INSERT INTO hearing (hearing_id, session_id, case_id, purpose, command_id) SELECT gen_random_uuid(), m.s, m.c, 'Status', gen_random_uuid() FROM many m WHERE m.g % 5 = 0`,
		`ANALYZE`,
	} {
		if _, err := wp.primary.Pool.Exec(wp.ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	wp.waitReplica(t, wp.lastLSN(t))
	// Not yet within the budget at 50,000 cases, and how far they may be.
	slow := map[string]time.Duration{"/calendars": 400 * time.Millisecond, "/case-filter-options": time.Second, "/reports": 2 * time.Second, "/case-lists": 400 * time.Millisecond, "/party-lists": 400 * time.Millisecond, "/search": 400 * time.Millisecond}
	for _, p := range []string{"/cases/" + id, "/case-lists", "/case-lists/recent/cases", "/hearing-week?week=2027-03-01", "/calendars", "/party-lists", "/case-filter-options",
		"/search?q=fictional", "/search?q=26-SC-000777", "/search?q=zzzz", "/reports/timeToDisposition", "/reports/clearance", "/reports/hearingOutcomes", "/reports/upcomingHearings", "/reports/caseload", "/reports/pendingAge", "/reports/judgeWorkload"} {
		took := make([]time.Duration, 5)
		for i := range took {
			at := time.Now()
			if code, b := body(clerk, p); code != 200 {
				t.Fatalf("%s: %d %s", p, code, b)
			}
			took[i] = time.Since(at)
		}
		slices.Sort(took)
		budget := 200 * time.Millisecond
		for prefix, d := range slow {
			if strings.HasPrefix(p, prefix) && !strings.HasSuffix(p, "/cases") {
				budget = d
			}
		}
		t.Logf("%8.1f ms %s", float64(took[2].Microseconds())/1000, strings.Replace(p, id, "{id}", 1))
		if strict && took[2] > budget {
			t.Errorf("%s took %v; its budget is %v", p, took[2], budget)
		}
	}
}
