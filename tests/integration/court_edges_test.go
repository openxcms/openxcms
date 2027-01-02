package integration

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// At the end of the court's published calendar nothing is guessed: whatever
// falls past it is refused, and the reason says what to ask for.
func TestCalendarRunsOut(t *testing.T) {
	wp := newWritePath(t)
	var clock atomic.Value
	at := func(s string) { clock.Store(pacific(s)) }
	at("2027-03-01 09:00")
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	base := startAPI(t, wp)
	filer, clerk := wp.client(t, base, celia), wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, filer, clerk, wp.client(t, base, configManager))
	second := mustCommit(t, wp, filer, map[string]any{"type": "filing.submit", "requestId": "again", "input": wp.packet(t, "GC-PETITION-PACKET")})
	waiting := "filing-" + second["filingId"].(string)
	wp.waitReplica(t, "")
	filing := func(typ, want string) {
		t.Helper()
		code, id := clerk.command(map[string]any{"type": typ, "requestId": uuid.NewString(), "target": map[string]string{"list": waiting}})
		if code != 202 {
			t.Fatalf("%s: %d", typ, code)
		}
		if ev := clerk.outcome(id); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), want) {
			t.Errorf("%s: %v", typ, ev)
		}
	}
	court := func(typ string, input any, want string) {
		t.Helper()
		st := wp.settle(t, rosaU, typ, caseID, m{"caseId": caseID}, input)
		if want == "" && st.State != "committed" || want != "" && (st.State != "rejected" || !strings.Contains(st.Reason, want)) {
			t.Errorf("%s %v: %s %q %q, want %q", typ, input, st.State, st.Reason, st.LastError, want)
		}
	}
	events := func() int { return wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_event`) }

	const past = "calendar"
	before := events()
	for _, day := range []string{"2028-12-29 09:00", "2199-03-01 09:00"} { // the last weeks, and long after
		at(day)
		filing("filing.issue", past)
		filing("filing.accept", past)
		court("hearing.set", m{}, past)
	}
	if n := events(); n != before {
		t.Errorf("%d events were written past the calendar", n-before)
	}

	at("2027-03-01 09:00")
	court("hearing.set", m{}, "")
	court("hearing.continue", m{"reason": "ñ", "date": "2199-03-01"}, past)
	deadline, due := uuid.NewString(), "2027-04-15"
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO deadline (deadline_id, case_id, rule, authority, responsible_role, due, trace, created_event_id)
		SELECT $1, case_id, 'inventory_due', 'Fictional Rule 7', 'nadie', $3::date, '{}', max(case_event_id) FROM case_event WHERE case_id::text = $2 GROUP BY case_id`, deadline, caseID, due); err != nil {
		t.Fatal(err)
	}
	for to, want := range map[string]string{"mañana": "as a date", "2028-02-30": "as a date", "": "as a date", due: "must be after", "2028-07-02": "not a court day", "2028-07-04": "not a court day", "2199-03-01": past} {
		court("deadline.extend", m{"deadline": deadline, "due": to, "reason": "Fictional: enfermedad"}, want)
	}
	court("deadline.extend", m{"deadline": deadline, "due": "2028-07-05", "reason": "Fictional: 病気"}, "")
	court("deadline.remind", m{}, "Nothing in this case is overdue.")
	at("2028-12-29 09:00")
	court("hearing.continue", m{"reason": "ñ"}, past)

	// Overdue with nobody left to remind.
	court("deadline.remind", m{}, "no one responsible")
}

// A case opened directly is checked as closely as one opened by a filing.
func TestOpeningDirectly(t *testing.T) {
	wp := newWritePath(t)
	criminal := publishWithoutFilingGuards(t, wp, "criminal-felony-counts.v1")
	const at = "2027-07-06 09:00"
	type people = []any
	state := map[string]any{"id": "state", "role": "prosecution", "name": "State of Riverbend"}
	one := func(over m) m {
		p := m{"id": "morrow", "role": "defendant", "name": "Ñandú 王"}
		for k, v := range over {
			p[k] = v
		}
		return p
	}
	open := func(id uuid.UUID, court, caption string, who people) (state, reason string) {
		t.Helper()
		st := wp.run(t, rosaU, "case.open", id.String(), m{"caseId": id, "court": court, "caseType": criminal.CaseType.Code}, m{"event": "file_charges", "caption": caption, "input": m{
			"participants": who, "counts": []any{m{"defendant": "morrow", "number": 1, "statute": "§ 12.04(ñ)", "level": "felony", "offenseDate": "2027-06-30"}}}}, pacific(at))
		if st.State != "committed" && st.State != "rejected" {
			t.Errorf("%q: %s %q", caption, st.State, st.LastError)
		}
		return st.State, st.Reason
	}
	const court = "EXAMPLE-PROBATE"
	for name, c := range map[string]struct {
		court, caption string
		who            people
		want           string
	}{
		"no caption":                {court, "", people{state, one(nil)}, "at most 500 characters"},
		"a caption of 501":          {court, strings.Repeat("王", 501), people{state, one(nil)}, "at most 500 characters"},
		"a court nobody knows":      {"TRIBUNAL-Ñ", "x", people{state, one(nil)}, "no court TRIBUNAL-Ñ"},
		"a person who is a word":    {court, "x", people{state, one(m{"partyId": "ñ"})}, "partyId is not valid"},
		"a person who is not there": {court, "x", people{state, one(m{"partyId": uuid.NewString()})}, "partyId"},
	} {
		if s, why := open(uuid.New(), c.court, c.caption, c.who); s != "rejected" || !strings.Contains(why, c.want) {
			t.Errorf("%s: %s %q, want %q", name, s, why, c.want)
		}
	}
	id := uuid.New()
	if s, why := open(id, court, strings.Repeat("王", 500), people{state, one(m{"address": "  Calle Ñ 7  "})}); s != "committed" {
		t.Fatalf("a good case: %s %q", s, why)
	}
	if _, why := open(id, court, "x", people{state, one(nil)}); why != "The case already exists." {
		t.Errorf("opened twice: %q", why)
	}
	var party, address string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT p.party_id::text, a.address FROM case_participation p JOIN party_address_current a USING (party_id) WHERE p.case_id = $1`, id).Scan(&party, &address); err != nil || address != "Calle Ñ 7" {
		t.Fatalf("the address %q, %v", address, err)
	}
	// The same person in another case is one party, whatever name is typed.
	other := uuid.New()
	if s, why := open(other, court, "x", people{state, one(m{"partyId": party, "name": "Otro Nombre"})}); s != "committed" {
		t.Fatalf("a known person: %s %q", s, why)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(DISTINCT case_id) FROM case_participation WHERE party_id::text = $1`, party); n != 2 {
		t.Errorf("the person is in %d cases", n)
	}
	st := wp.run(t, rosaU, "case.event", party, m{"caseId": party}, m{"event": "file_charges", "input": m{}}, pacific(at))
	if st.State != "rejected" || st.Reason != "There is no such case." {
		t.Errorf("an event in no case: %+v", st)
	}
}
