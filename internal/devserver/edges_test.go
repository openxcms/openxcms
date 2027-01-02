package devserver

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"openxcms/internal/devdata"
	"openxcms/internal/domain"
	"openxcms/internal/forms"
	"openxcms/internal/reports"
	"openxcms/internal/uigen"
)

func (h *harness) user(id string) user {
	h.t.Helper()
	u, ok := h.s.userByID(id)
	if !ok {
		h.t.Fatal(id)
	}
	return u
}

func (h *harness) judge() user {
	h.t.Helper()
	for _, u := range h.s.users {
		for _, r := range h.s.roleNames(u) {
			if r == "judge" {
				return u
			}
		}
	}
	h.t.Fatal("no judge")
	return user{}
}

// addCase opens a case for this session, as accepting a filing does.
func (h *harness) addCase(id string, confidential bool) *sessionCase {
	c := &sessionCase{ID: id, Number: "GC-Ñ-" + id, Caption: "Conservatorship of " + id, TypeLabel: "Conservatorship", Practice: "guardianship_conservatorship", Judge: "Hon. A",
		Opened: devdata.FixtureNow, Filed: devdata.FixtureNow, Parties: []caseParty{{"Zoë Fictional", "Petitioner"}}, access: filingAccess{confidential: confidential, filer: celiaID}}
	h.s.cases.byID[id] = c
	h.s.cases.order = append(h.s.cases.order, c)
	return c
}

func (h *harness) addFiling(task string, p *forms.Packet, a filingAccess) *filing {
	fl := &filing{ID: "f-" + task, TaskID: task, Receipt: "R-" + task, By: celiaID, Packet: p, Received: devdata.FixtureNow, access: a}
	h.s.filings = append(h.s.filings, fl)
	h.s.filingByTask[task] = fl
	return fl
}

func opening(t *testing.T, s *Server) *forms.Packet {
	for _, p := range s.cfg.Forms.Packets {
		if p.Opens != nil {
			return p
		}
	}
	t.Fatal("no opening packet")
	return nil
}

func TestAssigningThePresidingJudge(t *testing.T) {
	h := newHarness(t)
	s, rosa, daniel, judge := h.s, h.user(rosaID), h.user(danielID), h.judge()
	pick := map[string]any{"judgeId": judge.UserID}
	h.addCase("c-open", false)
	h.addCase("c-other", false)
	fl := h.addFiling("t-open", opening(t, s), filingAccess{})
	h.addFiling("t-done", opening(t, s), filingAccess{}).Issued = true
	h.addFiling("t-returned", opening(t, s), filingAccess{}).State = "returned"
	for _, tc := range []struct {
		name, typ, on string
		who           user
		input         map[string]any
		want          string
	}{
		{"nobody", "case.assignJudge", "c-open", rosa, nil, "Choose an active judicial officer."},
		{"a number for a person", "case.assignJudge", "c-open", rosa, map[string]any{"judgeId": 7.0}, "Choose an active judicial officer."},
		{"someone who is no judge", "case.assignJudge", "c-open", rosa, map[string]any{"judgeId": danielID}, "Choose an active judicial officer."},
		{"by an examiner", "case.assignJudge", "c-open", daniel, pick, "Only a clerk may assign the presiding judge."},
		{"to no case", "case.assignJudge", "c-ghost", rosa, pick, "Choose a case opened from a filing."},
		{"to a case", "case.assignJudge", "c-open", rosa, pick, ""},
		{"to a filing", "filing.assignJudge", "t-open", rosa, pick, ""},
		{"to a filing whose documents are out", "filing.assignJudge", "t-done", rosa, pick, "Choose an opening filing before issuing its documents."},
		{"to a returned filing", "filing.assignJudge", "t-returned", rosa, pick, "This filing was already returned."},
		{"to no filing", "filing.assignJudge", "t-ghost", rosa, pick, "Choose a filing in a work queue to assign a judge to."},
	} {
		if got := s.assignJudge(tc.who, command{Type: tc.typ, Target: map[string]string{"list": tc.on}, Input: tc.input}); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if fl.PresidingJudge != judge.DisplayName || len(fl.History) != 1 || fl.History[0].Text != "Presiding judge: "+judge.DisplayName {
		t.Errorf("%+v", fl.History)
	}
	if c, _ := s.cases.get("c-open", rosaID); c.Judge != judge.DisplayName {
		t.Error(c.Judge)
	}
	for _, c := range s.cases.order {
		if want := map[string]string{"c-open": judge.DisplayName, "c-other": "Hon. A"}[c.ID]; want != "" && c.Judge != want {
			t.Errorf("the case list shows %s for %s", c.Judge, c.ID)
		}
	}
}

func TestConfidentialFilingsAreOutOfReach(t *testing.T) {
	h := newHarness(t)
	s, daniel, rosa := h.s, h.user(danielID), h.user(rosaID)
	h.addFiling("t-secret", opening(t, s), filingAccess{confidential: true, filer: celiaID})
	at := command{Target: map[string]string{"list": "t-secret"}, Input: map[string]any{"text": "ñ"}}
	if fl, why := s.filingFor(daniel, at, "accept"); fl != nil || why != "Choose a filing in a work queue to accept." {
		t.Errorf("%v %q", fl, why)
	}
	if id, why := s.setHearing(daniel, at); id != "" || why != "Choose a case to set a hearing in." {
		t.Errorf("%q %q", id, why)
	}
	if why := s.assignFiling(rosa, at); why != "" {
		t.Error(why)
	}
	if why := s.assignFiling(rosa, at); why != "" || len(s.filingByTask["t-secret"].History) != 1 {
		t.Errorf("assigning twice: %q, %d entries", why, len(s.filingByTask["t-secret"].History))
	}
	// A filing whose own documents are partly closed to the examiner.
	fl := h.addFiling("t-part", opening(t, s), filingAccess{})
	fl.restrictedWork = true
	if got, why := s.filingFor(daniel, command{Target: map[string]string{"list": "t-part"}}, "accept"); fl.canIssue(danielID) == (why != "") || (why == "") != (got != nil) {
		t.Errorf("%v %q", got, why)
	}
}

func TestSecondHearingAfterOneWasHeld(t *testing.T) {
	h := newHarness(t)
	s, rosa := h.s, h.user(rosaID)
	h.addCase("c-1", false)
	later := time.Date(2099, 1, 1, 9, 0, 0, 0, time.UTC)
	s.cases.hearings["c-1"] = []sessionHearing{{ID: "held", Type: "Hearing", Status: "Held", Start: later}}
	fl := h.addFiling("t-1", opening(t, s), filingAccess{})
	fl.CaseID = "c-1"
	at := command{Target: map[string]string{"list": "t-1"}}
	if id, why := s.setHearing(rosa, at); id != "c-1" || why != "" {
		t.Fatalf("%q %q", id, why)
	}
	if hs := s.cases.hearings["c-1"]; len(hs) != 2 || hs[1].ID != "held" {
		t.Errorf("not in order: %+v", hs)
	}
	if _, why := s.setHearing(rosa, at); !strings.HasPrefix(why, "This case already has a hearing set for ") {
		t.Error(why)
	}
	// The report's figures hold the session's own case, hearing, and review.
	fl.Review, fl.Assignee = "pending", "Zoë"
	h.addFiling("t-nowhere", opening(t, s), filingAccess{}).Review = "pending" // no case yet
	h.addCase("c-secret", true)
	s.cases.hearings["c-secret"] = []sessionHearing{{ID: "hidden", Start: later}}
	f := s.reportFacts(danielID, s.cfg.Now())
	seen := map[string]bool{}
	for _, x := range f.Hearings {
		seen[x.ID] = true
	}
	if !seen["held"] || seen["hidden"] {
		t.Error("the wrong hearings")
	}
	for _, c := range f.Cases {
		if c.ID == "c-secret" {
			t.Error("a confidential case is counted")
		}
		if c.ID == "c-1" && (len(c.Reviews) != 1 || c.Reviews[0].Owner != "Zoë" || c.Reviews[0].Stage != "pending") {
			t.Errorf("%+v", c.Reviews)
		}
	}
	if d := s.sessionCaseDetail(h.addCase("c-new", false), danielID, current); d["docket"] == nil {
		t.Error("an empty docket must be a list")
	}
	n := 0
	for range s.listCases(rosaID) {
		if n++; n == 1 {
			break
		}
	}
	if n != 1 {
		t.Error(n)
	}
}

func TestReviewsOfPreviewTasks(t *testing.T) {
	h := newHarness(t)
	var preview string
	for id := range h.s.tasks.m {
		if _, ok := h.s.filingByTask[id]; !ok {
			preview = id
			break
		}
	}
	if why := h.s.reviewFiling(h.user(rosaID), command{Target: map[string]string{"list": preview}, Input: map[string]any{"text": "x"}}, true); why != "Only filings from the court forms page can be reviewed here." {
		t.Error(why)
	}
}

func TestMessagesAtTheirLimits(t *testing.T) {
	h := newHarness(t)
	s, rosa := h.s, h.user(rosaID)
	to := map[string]string{"conversations": "u-" + danielID}
	for _, tc := range []struct {
		name  string
		to    map[string]string
		input map[string]any
		want  string
	}{
		{"only spaces of other alphabets", to, map[string]any{"text": "\u2003\u00a0\n"}, "The message is empty."},
		{"not text", to, map[string]any{"text": 5.0}, "The message is empty."},
		{"one character too many", to, map[string]any{"text": strings.Repeat("ñ", MaxMessageRunes+1)}, fmt.Sprintf("Messages are limited to %d characters.", MaxMessageRunes)},
		{"as long as allowed", to, map[string]any{"text": strings.Repeat("字", MaxMessageRunes)}, ""},
		{"references that are no list", to, map[string]any{"text": "x", "references": "case/1"}, "References must be a list."},
		{"a reference to a hearing", to, map[string]any{"text": "x", "references": []any{map[string]any{"kind": "hearing", "id": "h"}}}, "A reference is not a known case or party."},
		{"to oneself", map[string]string{"conversations": "u-" + rosaID}, map[string]any{"text": "x"}, "You cannot send to that conversation."},
		{"to a group that is not there", map[string]string{"conversations": "g-ghost"}, map[string]any{"text": "x"}, "You cannot send to that conversation."},
		{"to nothing", nil, map[string]any{"text": "x"}, "You cannot send to that conversation."},
	} {
		if got := s.sendMessage(rosa, command{RequestID: tc.name, Target: tc.to, Input: tc.input}); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	s.messages = make([]message, MaxMessages)
	s.messages[0].Body = "oldest"
	if why := s.sendMessage(rosa, command{Target: to, Input: map[string]any{"text": "newest"}}); why != "" {
		t.Fatal(why)
	}
	if len(s.messages) != MaxMessages || s.messages[0].Body == "oldest" || s.messages[MaxMessages-1].Body != "newest" {
		t.Error("the oldest message was not the one dropped")
	}
	s.notes = append(make([]note, MaxMessages-len(s.notes)), s.notes...)
	in := command{RequestID: "n", Target: map[string]string{"list": testData.Cases[0].ID}, Input: map[string]any{"text": "ñ", "table": "court_case"}}
	if why := s.addNote(rosa, in, "n-1", false); why != "" || len(s.notes) != MaxMessages || s.notes[MaxMessages-1].ID != "n-1" {
		t.Errorf("%q, %d notes", why, len(s.notes))
	}
}

func TestRecordsByName(t *testing.T) {
	h := newHarness(t)
	s := h.s
	s.accounts["a-1"] = "Trust ñ"
	var hearing string
	for id := range s.hearings {
		hearing = id
		break
	}
	for _, tc := range []struct {
		table, row string
		has        bool
	}{{"hearing", hearing, true}, {"hearing", "ghost", false}, {"account", "a-1", true}, {"account", "A-1", false}, {"docket", "a-1", false}, {"", "", false}, {"party", "ghost", false}} {
		if s.hasRow(rosaID, tc.table, tc.row) != tc.has {
			t.Errorf("%s/%s: want %v", tc.table, tc.row, tc.has)
		}
		if it, ok := s.recordItem(rosaID, tc.table, tc.row); ok != tc.has || (ok && it.ID != tc.row) {
			t.Errorf("%s/%s: %+v %v", tc.table, tc.row, it, ok)
		}
	}
	if s.group("ghost") != nil || s.queueExists("ghost") {
		t.Error("found what is not there")
	}
	if got := s.recordedValues("docket", "x"); got != nil {
		t.Error(got)
	}
	for i := range searchLimit + 5 {
		s.accounts[fmt.Sprintf("ñandú-%02d", i)] = "Account"
	}
	if got := s.searchRecords(h.user(rosaID), "account", "ñandú"); len(got) != searchLimit {
		t.Errorf("%d results", len(got))
	}
	nobody := user{UserID: "none", fromAPI: true, RoleDefinitions: map[string]uigen.Role{"empty": {Label: "Empty"}}, Roles: []string{"empty"}}
	if got := s.searchRecords(nobody, "account", "ñandú"); len(got) != 0 {
		t.Errorf("a role with no views found %d accounts", len(got))
	}
}

func TestRolesTheCourtMade(t *testing.T) {
	h := newHarness(t)
	s := h.s
	u := user{UserID: "x", fromAPI: true, Roles: []string{"night_clerk"}, RoleDefinitions: map[string]uigen.Role{"night_clerk": {Label: "Turno de noche ñ", Views: []string{"messages"}}}}
	a := s.accessOf(u)
	if a.role.Label != "Turno de noche ñ" || !a.role.AllowsView("messages") || a.role.AllowsView("reports") {
		t.Errorf("%+v", a.role)
	}
	if _, leaked := s.cfg.Roles.Roles["night_clerk"]; leaked {
		t.Error("one user's role joined the shared configuration")
	}
	u.RoleDefinitions = map[string]uigen.Role{"night_clerk": {Label: "Changed", Views: []string{"reports"}}}
	if b := s.accessOf(u); b.role.Label != "Changed" {
		t.Error("an old definition was remembered")
	}

	config := s.cfg
	config.Spec = nil
	if _, err := New(config); err == nil {
		t.Error("roles without a spec were accepted")
	}
	config = s.cfg
	r := *config.Roles
	r.DefaultRole = "ghost"
	config.Roles = &r
	if _, err := New(config); err == nil {
		t.Error("a default role that does not exist was accepted")
	}
	for i := range s.users {
		if s.users[i].UserID == danielID {
			s.users[i].Role = "gone"
		}
	}
	if err := s.setupRoles(); err != nil {
		t.Fatal(err)
	}
	if got := h.user(danielID).Role; got == "gone" || got == "" {
		t.Errorf("an unknown role stayed: %q", got)
	}
}

func TestDaysAndUploads(t *testing.T) {
	friday := time.Date(2027, 3, 19, 0, 0, 0, 0, time.UTC)
	for n, want := range map[int]string{0: "2027-03-19", 1: "2027-03-22", 2: "2027-03-22", 3: "2027-03-22", 4: "2027-03-23"} {
		if got := courtDayAfter(friday, n).Format(time.DateOnly); got != want {
			t.Errorf("%d days after Friday: %s, want %s", n, got, want)
		}
	}
	if at := between(historyEnd, historyEnd.AddDate(0, 0, 40), 39, 40, "ñ"); at.After(historyEnd) {
		t.Errorf("history in the future: %v", at)
	}
	now := time.Now()
	u := newUploadSet()
	u.byID["old"], u.byID["new"] = &upload{at: now.Add(-uploadTTL - time.Second), Size: 7}, &upload{at: now, Size: 5}
	u.staged = 12
	if u.pruneLocked(now); u.staged != 5 || len(u.byID) != 1 || u.byID["new"] == nil {
		t.Errorf("%d bytes, %d uploads", u.staged, len(u.byID))
	}
}

// Preview data that is not a list is passed over; the rest still loads.
func TestDamagedPreviewData(t *testing.T) {
	raw, err := json.Marshal(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string]json.RawMessage{}
	for _, path := range []string{"/api/v1/calendars/x/settings", "/api/v1/queues/x/tasks", "/api/v1/ledgers/x/accounts"} {
		bad[path] = raw
	}
	if n := len(previewHearings(bad)) + len(previewAccounts(bad)) + len(previewTasks(bad).m); n != 0 {
		t.Errorf("%d records from damaged data", n)
	}
	noID := map[string]json.RawMessage{}
	for path := range bad {
		noID[path] = json.RawMessage(`[{"title":"ñ"},{"id":"","title":"y"}]`)
	}
	if n := len(previewHearings(noID)); n != 0 {
		t.Errorf("%d hearings without an ID", n)
	}
}

func TestWhatClosingLeavesOpen(t *testing.T) {
	rows := func(m ...map[string]any) []map[string]any { return m }
	got := beforeClosing(map[string]any{
		"deadlines":      rows(map[string]any{"ruleLabel": "Inventory due", "due": "2027-04-01"}),
		"hearings":       rows(map[string]any{"status": "scheduled", "hearingType": "Review ñ", "start": "2027-04-02T09:00:00Z"}, map[string]any{"status": "held"}),
		"standingOrders": rows(map[string]any{"kind": "Protection order"}, map[string]any{"kind": "Warrant", "detail": "d", "from": "2027-01-01"}),
	})
	b, _ := json.Marshal(got)
	if want := `[{"date":"2027-04-01","kind":"Deadline","what":"Inventory due"},{"date":"2027-04-02","kind":"Hearing","what":"Review ñ"},{"date":"2027-01-01","kind":"Warrant","what":"d"}]`; string(b) != want {
		t.Error(string(b))
	}
	if got := beforeClosing(map[string]any{"deadlines": "none"}); len(got) != 0 {
		t.Error(got)
	}
}

// Every generated case's page for the bench, and its overview, hold together
// whoever reads it and whatever its practice.
func TestOverviewOfEveryPractice(t *testing.T) {
	h := newHarness(t)
	rs := h.s.recordsFor(rosaID)
	deadlines := 0
	for _, c := range rs.Cases {
		b := benchCase(rs, c)
		if n := len(b["docket"].([]map[string]any)); n > 10 || n > len(c.Docket) || len(b["parties"].([]map[string]any)) != len(c.Parties) {
			t.Fatalf("%s: %d entries", c.Number, n)
		}
		out := map[string]any{"hearings": []map[string]any{{"start": "not a time"}, {"start": "2999-01-01T09:00:00Z", "status": "scheduled", "hearingType": "Far"}}}
		h.s.overview(rs, c, out)
		if next := out["nextHearing"].([]map[string]any); len(next) != 1 || next[0]["hearingType"] != "Far" {
			t.Fatal(next)
		}
		for _, r := range out["relatedCases"].([]map[string]any) {
			if r["caseId"] == c.ID {
				t.Errorf("%s is related to itself", c.Number)
			}
		}
		// Long before the case opened, no deadline of it can be due.
		if _, ok := exampleDeadline(c, c.Opened.AddDate(-1, 0, 0)); ok {
			t.Errorf("%s: a deadline before the case", c.Number)
		}
		if _, ok := exampleDeadline(c, c.Opened.AddDate(1, 0, 0)); ok {
			deadlines++
		}
	}
	// Two people of this case are both in another: it is listed once.
	for _, c := range rs.Cases {
		if len(c.Parties) < 2 || c.Parties[0].PartyID == c.Parties[1].PartyID {
			continue
		}
		twin, out := c, map[string]any{}
		twin.ID = "twin"
		h.s.overview(rs, twin, out)
		found := 0
		for _, r := range out["relatedCases"].([]map[string]any) {
			if r["caseId"] == c.ID {
				found++
				if n := strings.Count(r["parties"].(string), "("); n < 2 {
					t.Errorf("only %d of the people are named: %v", n, r["parties"])
				}
			}
		}
		if found != 1 {
			t.Errorf("listed %d times", found)
		}
		break
	}
	if deadlines == 0 {
		t.Error("no case has a deadline")
	}
	if got := practiceRecord(rs, devdata.Case{ID: "x", Practice: "criminal", Opened: devdata.FixtureNow}); got == nil {
		t.Error("a case with no parties has no record")
	}
}

func TestStandInTablesOfAnUnknownType(t *testing.T) {
	tables := standInTables(reports.Facts{Cases: []reports.Case{{ID: "1", Practice: "civil", Type: "Type nobody mapped ñ", Status: "Open", Filed: devdata.FixtureNow,
		Reviews: []reports.Review{{ID: "f1", Packet: "P", Stage: "pending", Received: "2027-03-01"}}}}})
	if v := tables["case_type_version"]; len(v) != 1 || v[0]["case_type_code"] != "Type nobody mapped ñ" || v[0]["version"] != 1 {
		t.Errorf("%v", v)
	}
	if f := tables["filing"]; len(f) != 1 || f[0]["review"] != "pending" || f[0]["assignee"] != nil {
		t.Errorf("%v", f)
	}
}

func TestPauseReasonLength(t *testing.T) {
	h := newHarness(t)
	var id string
	for id = range h.s.tasks.m {
		break
	}
	why := h.s.pauseTask(h.user(rosaID), command{Target: map[string]string{"list": id}, Input: map[string]any{"reason": strings.Repeat("ñ", 501), "until": "2027-04-01"}})
	if why != "The reason is limited to 500 characters." {
		t.Error(why)
	}
}

// A hearing set in this session on one of the example cases shows that case,
// less what the reader's role may not see.
func TestHearingOnAnExampleCase(t *testing.T) {
	h := newHarness(t)
	var c devdata.Case
	for _, c = range h.s.recordsFor(danielID).Cases {
		if !c.Confidential {
			break
		}
	}
	h.s.cases.hearings[c.ID] = []sessionHearing{{ID: "sh-9", Type: "Review ñ", Status: "Scheduled", Start: devdata.FixtureNow}}
	d, ok := h.s.sessionHearingDetail("sh-9", danielID)
	if !ok || d["caseCaption"] != c.Caption || d["caseNumber"] != c.Number || d["case"] == nil {
		t.Errorf("%v %v", ok, d)
	}
	if it, ok := h.s.rowRef(danielID, "hearing", "sh-9"); !ok || it.Title != "Review ñ · "+c.Caption {
		t.Errorf("%+v", it)
	}
	if _, ok := h.s.sessionHearingDetail("sh-10", danielID); ok {
		t.Error("found a hearing nobody set")
	}
}

func TestConcernsOfAFiling(t *testing.T) {
	h := newHarness(t)
	s := h.s
	fl := h.addFiling("t-acc", opening(t, s), filingAccess{})
	fl.By = rosaID
	s.tasks.m["t-acc"] = task{ID: "t-acc", Title: "Account"}
	fl.Sub.Forms = []forms.FormValues{{Code: "OTHER"}, {Code: domain.ConcernForms()[0], Values: map[string]forms.Value{
		"beginning_balance": {Text: "1000"}, "receipts": {Text: "0"}, "disbursements": {Text: "600"}, "ending_balance": {Text: "400"}, "assets": {Text: "Ahorros"}, "period_start": {Text: "2027-01-01"}, "period_end": {Text: "2027-12-31"}}}}
	d := map[string]any{}
	s.addConcernsLocked(fl, d)
	open := d["concerns"].([]map[string]any)
	if len(open) == 0 || d["hasConcerns"] != true {
		t.Fatalf("%v", d)
	}
	code := open[0]["code"].(string)
	in := command{Target: map[string]string{"list": "t-acc"}, Input: map[string]any{"concern": code, "reason": "Explained ñ"}}
	if why := s.clearConcern(h.user(rosaID), in); why != "Someone else reviews a filing you submitted." {
		t.Error(why)
	}
	if why := s.clearConcern(h.user(danielID), in); why != "" {
		t.Error(why)
	}
	s.addConcernsLocked(fl, d)
	if n := len(d["concerns"].([]map[string]any)); n != len(open)-1 {
		t.Errorf("%d concerns left of %d", n, len(open))
	}
}

func TestHistoryOfAPartyWithoutCases(t *testing.T) {
	d := devdata.Generate(5, 50)
	d.Parties = append(d.Parties, devdata.Party{ID: "loner", GivenName: "Quillon", Family: "Ñ"})
	h := buildHistory(d, nil)
	for _, c := range h.all {
		if c.Row == "loner" {
			t.Errorf("%+v", c)
		}
	}
}
