package integration

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"openxcms/internal/engine"
	"openxcms/internal/queue"
)

// reFiling is one clause that reads reviewed filing items. Filing
// acceptance supplies them (ADR 0038); this test drives the events that
// follow a filing directly, to test the records they write.
var reFiling = regexp.MustCompile(`input\.filing\.items\.exists\([^()]*\)(\s*&&\s*)?`)

func publishWithoutFilingGuards(t *testing.T, wp *writePath, file string) *engine.Definition {
	t.Helper()
	d, err := engine.Load("../../definitions/examples/" + file + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	for i := range d.Events {
		for j, ef := range d.Events[i].Effects {
			if ef.Type == "docketEntry" && (ef.Documents == "all" || ef.Documents == "lead") {
				d.Events[i].Effects[j].Documents = "none"
			}
		}
		d.Events[i].Guard = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(reFiling.ReplaceAllString(d.Events[i].Guard, "")), "&&"))
	}
	def, _ := json.Marshal(d)
	target := map[string]string{"court": "EXAMPLE-PROBATE", "caseType": d.CaseType.Code}
	if s := wp.run(t, configManager, "caseType.publish", "caseType:EXAMPLE-PROBATE:"+d.CaseType.Code, target, map[string]any{"definition": json.RawMessage(def)}, pacific("2026-12-01 09:00")); s.State != "committed" {
		t.Fatalf("publish %s: %+v", file, s)
	}
	return d
}

// Civil and criminal records go through the real write path: each
// defendant's response clock is their own, a default judgment is held to
// the defendant defaulted, and counts keep the charge as filed.
func TestCivilAndCriminalRecordsOnThePrimary(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	civil := publishWithoutFilingGuards(t, wp, "civil-multi-defendant.v1")
	criminal := publishWithoutFilingGuards(t, wp, "criminal-felony-counts.v1")

	open := func(d *engine.Definition, caseID uuid.UUID, ev string, input map[string]any, at string) queue.Status {
		return wp.run(t, rosaU, "case.open", caseID.String(), map[string]any{"caseId": caseID, "court": "EXAMPLE-PROBATE", "caseType": d.CaseType.Code},
			map[string]any{"event": ev, "caption": "Fictional " + d.CaseType.Code, "input": input}, pacific(at))
	}
	event := func(caseID uuid.UUID, ev string, rev int, input map[string]any, at string) queue.Status {
		return wp.run(t, rosaU, "case.event", caseID.String(), map[string]any{"caseId": caseID},
			map[string]any{"event": ev, "expectedRevision": rev, "input": input}, pacific(at))
	}
	commit := func(s queue.Status) {
		t.Helper()
		if s.State != "committed" {
			t.Fatalf("%+v", s)
		}
	}
	reject := func(s queue.Status, why string) {
		t.Helper()
		if s.State != "rejected" || !strings.Contains(s.Reason, why) {
			t.Fatalf("want rejection containing %q, got %+v", why, s)
		}
	}
	one := func(query string, args ...any) int { return wp.count(t, wp.primary.Pool, query, args...) }

	// Civil: two defendants with their own clocks.
	cv := uuid.New()
	commit(open(civil, cv, "file_complaint", map[string]any{"participants": []any{
		map[string]any{"id": "plaintiff", "role": "plaintiff", "name": "Avery Lark"},
		map[string]any{"id": "acme", "role": "defendant", "name": "Acme Cartworks"},
		map[string]any{"id": "beta", "role": "defendant", "name": "Beta Wheelhouse"}}}, "2027-05-25 09:00"))
	serve := func(who, date string, rev int, at string) queue.Status {
		return event(cv, "file_service", rev, map[string]any{"defendant": who, "serviceDate": date, "method": "personal_service"}, at)
	}
	commit(serve("acme", "2027-06-04", 1, "2027-06-08 09:00"))
	commit(serve("beta", "2027-06-10", 2, "2027-06-11 09:00"))
	reject(serve("beta", "2027-06-10", 3, "2027-06-11 09:30"), "already been served")
	if n := one(`SELECT count(*) FROM deadline WHERE case_id = $1 AND status = 'open' AND rule = 'response_due'
		AND ((responsible_participant = 'acme' AND due = '2027-07-06') OR (responsible_participant = 'beta' AND due = '2027-07-12'))`, cv); n != 2 {
		t.Fatalf("each defendant has a deadline from their own service date, found %d", n)
	}
	// Beta's period has not run. Acme's has.
	dflt := func(who string, rev int, at string) queue.Status {
		return event(cv, "request_default", rev, map[string]any{"defendant": who, "militaryStatus": "not_in_service"}, at)
	}
	reject(dflt("beta", 3, "2027-07-07 09:00"), "conditions")
	commit(dflt("acme", 3, "2027-07-07 09:10"))
	// Beta answers: only beta's deadline closes.
	commit(event(cv, "file_answer", 4, map[string]any{"defendant": "beta"}, "2027-07-08 09:00"))
	if n := one(`SELECT count(*) FROM deadline WHERE case_id = $1 AND status = 'open' AND responsible_participant = 'acme'`, cv); n != 1 {
		t.Fatalf("acme's deadline stays open, found %d", n)
	}
	if n := one(`SELECT count(*) FROM deadline WHERE case_id = $1 AND status = 'satisfied' AND responsible_participant = 'beta' AND closed_event_id IS NOT NULL`, cv); n != 1 {
		t.Fatalf("beta's deadline is met, found %d", n)
	}
	commit(event(cv, "enter_default", 5, map[string]any{"defendant": "acme", "order": map[string]any{"signed": true, "document": wp.document(t, "default")}}, "2027-07-08 10:00"))
	judgment := func(debtor string, rev int, at string) queue.Status {
		return event(cv, "enter_judgment", rev, map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-07-09", "document": wp.document(t, "judgment")},
			"judgment": map[string]any{"kind": "default", "creditor": "plaintiff", "principal": "1200.25 USD", "costs": "85.00 USD",
				"debtors": []any{map[string]any{"participant": debtor, "liability": "joint_and_several"}}}}, at)
	}
	reject(judgment("beta", 6, "2027-07-09 09:00"), "default is not entered against beta")
	commit(judgment("acme", 6, "2027-07-09 09:10"))
	commit(event(cv, "record_payment", 7, map[string]any{"judgment": "judgment-1", "amount": "500.00 USD", "paidOn": "2027-08-02"}, "2027-08-02 09:00"))
	reject(event(cv, "record_payment", 8, map[string]any{"judgment": "judgment-1", "amount": "800.00 USD", "paidOn": "2027-08-03"}, "2027-08-03 09:00"), "exceeds the balance")
	reject(event(cv, "close_satisfied", 8, map[string]any{}, "2027-08-04 09:00"), "balance")
	commit(event(cv, "record_payment", 8, map[string]any{"judgment": "judgment-1", "amount": "785.25 USD", "paidOn": "2027-08-05"}, "2027-08-05 09:00"))
	commit(event(cv, "close_satisfied", 9, map[string]any{}, "2027-08-06 09:00"))
	for q, want := range map[string]int{
		`SELECT count(*) FROM civil_service WHERE case_id = $1`: 2,
		`SELECT count(*) FROM civil_service WHERE case_id = $1 AND defendant = 'acme' AND default_entered_on = '2027-07-08' AND NOT default_requested`: 1,
		`SELECT count(*) FROM civil_service WHERE case_id = $1 AND defendant = 'beta' AND answered_on = '2027-07-08'`:                                  1,
		`SELECT count(*) FROM civil_judgment WHERE case_id = $1 AND principal = 120025 AND costs = 8500 AND currency = 'USD'`:                          1,
		`SELECT count(*) FROM civil_judgment_payment WHERE case_id = $1 AND minor IN (50000, 78525)`:                                                   2,
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND state = 'closed'`:                                                                      1,
	} {
		if n := one(q, cv); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}

	// Civil: several shares, one debtor discharged, a writ against the
	// other and its return. The writ's return updates the writ's row, the
	// upsert no other test reaches.
	cw := uuid.New()
	commit(open(civil, cw, "file_complaint", map[string]any{"participants": []any{
		map[string]any{"id": "plaintiff", "role": "plaintiff", "name": "Avery Lark"},
		map[string]any{"id": "acme", "role": "defendant", "name": "Acme Cartworks"},
		map[string]any{"id": "beta", "role": "defendant", "name": "Beta Wheelhouse"}}}, "2027-05-25 09:00"))
	commit(event(cw, "file_answer", 1, map[string]any{"defendant": "acme"}, "2027-06-01 09:00"))
	commit(event(cw, "enter_judgment", 2, map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-06-10", "document": wp.document(t, "stipulated")},
		"judgment": map[string]any{"kind": "stipulated", "creditor": "plaintiff", "principal": "900.00 USD", "costs": "100.00 USD",
			"debtors": []any{map[string]any{"participant": "acme", "liability": "several", "share": "600.00 USD"},
				map[string]any{"participant": "beta", "liability": "several", "share": "400.00 USD"}}}}, "2027-06-10 09:00"))
	commit(event(cw, "record_payment", 3, map[string]any{"judgment": "judgment-1", "amount": "100.00 USD", "paidOn": "2027-06-20", "by": "acme"}, "2027-06-20 09:00"))
	commit(event(cw, "discharge_debtor", 4, map[string]any{"judgment": "judgment-1", "debtor": "acme", "basis": "bankruptcy",
		"order": map[string]any{"signed": true, "document": wp.document(t, "discharge")}}, "2027-07-01 09:00"))
	reject(event(cw, "issue_writ", 5, map[string]any{"judgment": "judgment-1", "writKind": "execution", "against": "acme"}, "2027-07-02 09:00"), "not a debtor still liable")
	commit(event(cw, "issue_writ", 5, map[string]any{"judgment": "judgment-1", "writKind": "execution", "against": "beta"}, "2027-07-02 09:10"))
	reject(event(cw, "close_satisfied", 6, map[string]any{}, "2027-07-03 09:00"), "still has a balance")
	commit(event(cw, "record_writ_return", 6, map[string]any{"writ": "writ-1", "collected": "400.00 USD"}, "2027-07-10 09:00"))
	commit(event(cw, "close_satisfied", 7, map[string]any{}, "2027-07-11 09:00"))
	for q, want := range map[string]int{
		`SELECT count(*) FROM civil_judgment_debtor WHERE case_id = $1 AND participant = 'acme' AND discharged_on = '2027-07-01'`: 1,
		`SELECT count(*) FROM civil_judgment_debtor WHERE case_id = $1 AND participant = 'beta' AND discharged_on IS NULL`:        1,
		`SELECT count(*) FROM civil_writ WHERE case_id = $1`:                                                                      1,
		`SELECT count(*) FROM civil_writ WHERE case_id = $1 AND writ_key = 'writ-1' AND against = 'beta' AND kind = 'execution'
			AND issued_on = '2027-07-02' AND returned_on = '2027-07-10' AND collected = 40000`: 1,
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND state = 'closed'`: 1,
	} {
		if n := one(q, cw); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}

	// Criminal: three counts, one amended, one dismissed, one sentenced.
	cr := uuid.New()
	commit(open(criminal, cr, "file_charges", map[string]any{
		"participants": []any{map[string]any{"id": "state", "role": "prosecution", "name": "State of Riverbend"}, map[string]any{"id": "morrow", "role": "defendant", "name": "Ellis Morrow"}},
		"counts": []any{
			map[string]any{"defendant": "morrow", "number": 1, "statute": "RC 12.04", "level": "felony", "offenseDate": "2027-03-30"},
			map[string]any{"defendant": "morrow", "number": 2, "statute": "RC 14.10", "level": "misdemeanor", "offenseDate": "2027-03-30"}}}, "2027-04-01 09:00"))
	commit(event(cr, "amend_charge", 1, map[string]any{"defendant": "morrow", "count": 1, "changeKind": "amendment", "statute": "RC 12.05", "level": "misdemeanor", "reason": "Reduced by the prosecutor"}, "2027-04-10 09:00"))
	commit(event(cr, "record_plea", 2, map[string]any{"defendant": "morrow", "count": 1, "plea": "not_guilty", "pleaDate": "2027-04-15"}, "2027-04-15 09:00"))
	commit(event(cr, "record_plea", 3, map[string]any{"defendant": "morrow", "count": 1, "plea": "no_contest", "pleaDate": "2027-04-22"}, "2027-04-22 09:00"))
	order := func() map[string]any {
		return map[string]any{"signed": true, "entryDate": "2027-04-22", "document": wp.document(t, "order")}
	}
	commit(event(cr, "enter_disposition", 4, map[string]any{"defendant": "morrow", "count": 1, "disposition": "convicted_plea", "order": order()}, "2027-04-22 10:00"))
	commit(event(cr, "enter_disposition", 5, map[string]any{"defendant": "morrow", "count": 2, "disposition": "dismissed", "reason": "Witness unavailable", "order": order()}, "2027-04-22 10:10"))
	reject(event(cr, "close_case", 6, map[string]any{}, "2027-04-23 09:00"), "no sentence")
	commit(event(cr, "enter_sentence", 6, map[string]any{"defendant": "morrow", "count": 1, "jailDays": 30, "creditDays": 2, "probationMonths": 12, "fine": "250.00 USD", "order": map[string]any{"signed": true, "document": wp.document(t, "sentence")}}, "2027-05-10 09:00"))
	commit(event(cr, "close_case", 7, map[string]any{}, "2027-05-11 09:00"))
	for q, want := range map[string]int{
		`SELECT count(*) FROM criminal_count WHERE case_id = $1`: 2,
		`SELECT count(*) FROM criminal_count WHERE case_id = $1 AND number = 1 AND original_statute = 'RC 12.04' AND original_level = 'felony' AND statute = 'RC 12.05' AND level = 'misdemeanor' AND disposition = 'convicted_plea'`: 1,
		`SELECT count(*) FROM criminal_count_change WHERE case_id = $1 AND from_statute = 'RC 12.04' AND to_statute = 'RC 12.05' AND kind = 'amendment'`:                                                                              1,
		`SELECT count(*) FROM criminal_plea WHERE case_id = $1`: 2,
		`SELECT count(*) FROM criminal_sentence WHERE case_id = $1 AND jail_days = 30 AND credit_days = 2 AND fine_minor = 25000 AND currency = 'USD'`:       1,
		`SELECT count(*) FROM criminal_count WHERE case_id = $1 AND number = 2 AND disposition = 'dismissed' AND disposition_reason = 'Witness unavailable'`: 1,
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND state = 'closed'`:                                                                            1,
	} {
		if n := one(q, cr); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}

	// The API shows each practice's own facts, and only those.
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	var civilCase, defaulted, criminalCase map[string]any
	clerk.do("GET", "/cases/"+cv.String(), "", nil, &civilCase)
	clerk.do("GET", "/cases/"+cw.String(), "", nil, &defaulted)
	clerk.do("GET", "/cases/"+cr.String(), "", nil, &criminalCase)
	if rows, _ := civilCase["service"].([]any); len(rows) == 0 || civilCase["charges"] != nil {
		t.Errorf("civil case: service %v, charges %v", rows, civilCase["charges"])
	}
	for _, c := range []map[string]any{civilCase, defaulted} {
		if rows, _ := c["judgments"].([]any); len(rows) != 1 || rows[0].(map[string]any)["standing"] != "Satisfied" || rows[0].(map[string]any)["creditor"] != "Avery Lark" {
			t.Errorf("judgments %v", c["judgments"])
		}
	}
	if rows, _ := criminalCase["charges"].([]any); len(rows) == 0 || rows[0].(map[string]any)["defendant"] == "" || criminalCase["service"] != nil {
		t.Errorf("criminal case: charges %v", criminalCase["charges"])
	}
}

// Version 2 of the counts case type keeps the arrest behind each count, with
// its corrections, and the parts of a jail term (CR-64, CR-68, CR-69).
func TestArrestsAndSentencePartsOnThePrimary(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	d := publishWithoutFilingGuards(t, wp, "criminal-felony-counts.v2")
	cr := uuid.New()
	run := func(typ, event string, revision int64, input map[string]any, at, want string) {
		t.Helper()
		target := map[string]any{"caseId": cr}
		body := map[string]any{"event": event, "input": input}
		if typ == "case.open" {
			target["court"], target["caseType"] = "EXAMPLE-PROBATE", d.CaseType.Code
			body["caption"] = "Fictional " + d.CaseType.Code
		} else {
			body["expectedRevision"] = revision
		}
		s := wp.run(t, rosaU, typ, cr.String(), target, body, pacific(at))
		if want == "" && s.State != "committed" || want != "" && (s.State != "rejected" || !strings.Contains(s.Reason, want)) {
			t.Fatalf("%s at %s: %+v, want %q", event, at, s, want)
		}
	}
	one := func(q string) int { return wp.count(t, wp.primary.Pool, q, cr) }
	order := func() map[string]any {
		return map[string]any{"signed": true, "entryDate": "2027-07-20", "document": wp.document(t, "order")}
	}
	run("case.open", "file_charges", 0, map[string]any{
		"participants": []any{map[string]any{"id": "state", "role": "prosecution", "name": "State of Riverbend"}, map[string]any{"id": "morrow", "role": "defendant", "name": "Ellis Morrow"}},
		"counts": []any{
			map[string]any{"defendant": "morrow", "number": 1, "statute": "RC 12.04", "level": "felony", "offenseDate": "2027-06-30", "arrestNumber": "A-100", "arrestingAgency": "Riverbend Police", "incidentNumber": "I-7"},
			map[string]any{"defendant": "morrow", "number": 2, "statute": "RC 14.10", "level": "misdemeanor", "offenseDate": "2027-06-30"}}}, "2027-07-06 09:00", "")
	if n := one(`SELECT count(*) FROM task WHERE case_id = $1 AND queue = 'arrest_numbers'`); n != 1 {
		t.Errorf("%d arrest number tasks, want 1", n)
	}
	exclude := func(first, last, by string) map[string]any {
		m := map[string]any{"defendant": "morrow", "firstDay": first, "reason": "continuance", "requestedBy": by,
			"order": map[string]any{"signed": true, "entryDate": "2027-07-07", "document": wp.document(t, "exclude")}}
		if last != "" {
			m["lastDay"] = last
		}
		return m
	}
	run("case.event", "exclude_time", 1, exclude("2027-07-07", "", "nobody"), "2027-07-07 09:00", "who asked")
	run("case.event", "exclude_time", 1, exclude("2027-07-07", "", "morrow"), "2027-07-07 09:10", "")
	run("case.event", "end_excluded_time", 2, map[string]any{"period": "excluded-1", "lastDay": "2027-07-12"}, "2027-07-13 09:00", "")
	run("case.event", "void_excluded_time", 3, map[string]any{"period": "excluded-1", "reason": "The prosecution asked for it"}, "2027-07-14 09:00", "")
	run("case.event", "exclude_time", 4, exclude("2027-07-07", "2027-07-12", "state"), "2027-07-14 09:10", "")
	convict := func(count int, revision int64) {
		run("case.event", "enter_disposition", revision, map[string]any{"defendant": "morrow", "count": count, "disposition": "convicted_trial", "order": order()}, "2027-07-20 09:00", "")
	}
	convict(1, 5)
	convict(2, 6)
	run("case.event", "close_case", 7, map[string]any{}, "2027-07-21 09:00", "count 2 against morrow has no arrest number")
	sentence := func(count, serve, suspended int, after string) map[string]any {
		m := map[string]any{"defendant": "morrow", "count": count, "jailDays": 90, "executedDays": serve, "suspendedDays": suspended, "creditDays": 5, "order": order()}
		if after != "" {
			m["consecutiveTo"] = after
		}
		return m
	}
	run("case.event", "enter_sentence", 7, sentence(1, 30, 30, ""), "2027-07-22 09:00", "do not add up")
	run("case.event", "enter_sentence", 7, sentence(1, 30, 60, ""), "2027-07-22 09:10", "")
	run("case.event", "enter_sentence", 8, sentence(2, 90, 0, "count-morrow-1"), "2027-07-22 09:20", "")
	run("case.event", "record_arrest", 9, map[string]any{"defendant": "morrow", "count": 2, "noArrestReason": "Added by summons"}, "2027-07-23 09:00", "")
	run("case.event", "close_case", 10, map[string]any{}, "2027-07-23 09:10", "")
	// The repository refuses the number after the case closed.
	run("case.event", "record_arrest", 11, map[string]any{"defendant": "morrow", "count": 1, "arrestNumber": "A-101", "arrestingAgency": "Riverbend Police"}, "2027-08-02 09:00", "needs a reason")
	run("case.event", "record_arrest", 11, map[string]any{"defendant": "morrow", "count": 1, "arrestNumber": "A-101", "arrestingAgency": "Riverbend Police", "incidentNumber": "I-7", "reason": "Digit misread"}, "2027-08-02 09:10", "")
	for q, want := range map[string]int{
		`SELECT count(*) FROM criminal_excluded_time WHERE case_id = $1`: 2,
		`SELECT count(*) FROM criminal_excluded_time WHERE case_id = $1 AND period_key = 'excluded-1' AND requested_by = 'morrow' AND last_day = '2027-07-12' AND voided_on = '2027-07-14' AND void_reason <> ''`: 1,
		`SELECT count(*) FROM criminal_excluded_time WHERE case_id = $1 AND period_key = 'excluded-2' AND requested_by = 'state' AND voided_on IS NULL`:                                                           1,
		`SELECT count(*) FROM criminal_arrest WHERE case_id = $1`: 3,
		`SELECT count(*) FROM criminal_arrest WHERE case_id = $1 AND count_key = 'count-morrow-1' AND seq = 1 AND kind = 'filed' AND arrest_number = 'A-100' AND incident_number = 'I-7'`:       1,
		`SELECT count(*) FROM criminal_arrest WHERE case_id = $1 AND count_key = 'count-morrow-1' AND seq = 2 AND kind = 'correction' AND arrest_number = 'A-101' AND reason = 'Digit misread'`: 1,
		`SELECT count(*) FROM criminal_sentence WHERE case_id = $1 AND jail_days = 90 AND suspended_days = 60 AND NOT jail_stayed`:                                                              1,
		`SELECT count(*) FROM criminal_sentence WHERE case_id = $1 AND consecutive_to = 'count-morrow-1' AND suspended_days = 0`:                                                                1,
		`SELECT count(*) FROM task WHERE case_id = $1 AND queue = 'arrest_numbers' AND status = 'open'`:                                                                                         0,
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND state = 'closed'`:                                                                                                               1,
	} {
		if n := one(q); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
}
