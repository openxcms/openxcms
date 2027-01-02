package integration

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openxcms/internal/engine"
)

// Hearings and deadlines on the write path (roadmap step 4, ADR 0027): the
// clerk continues a hearing from the Hearings view, vacates the next one,
// sets another, and records it decided once it has begun; after the
// appointment, the annual accounting deadline is extended, then met. The
// API serves the calendars, history, filters, search, and party detail
// for the case.
func TestHearingsAndDeadlines(t *testing.T) {
	wp := newWritePath(t)
	addOutsider(t, wp)
	var clock atomic.Value
	setClock := func(s string) { clock.Store(pacific(s)) }
	setClock("2027-02-01 09:00")
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	manager := wp.client(t, base, configManager)
	run := func(c *apiClient, typ, req string, target map[string]string, input map[string]any) map[string]any {
		t.Helper()
		cmd := map[string]any{"type": typ, "requestId": req, "target": target}
		if input != nil {
			cmd["input"] = input
		}
		code, id := c.command(cmd)
		if code != 202 {
			t.Fatalf("%s: %d", typ, code)
		}
		return c.outcome(id)
	}
	want := func(ev map[string]any, outcome, reason string) {
		t.Helper()
		if ev["outcome"] != outcome || reason != "" && !strings.Contains(ev["reason"].(string), reason) {
			t.Errorf("want %s %q, got %v", outcome, reason, ev)
		}
	}
	d, _ := engine.Load("../../definitions/examples/conservatorship-estate.v3.yaml")
	def, _ := json.Marshal(d)
	want(run(manager, "caseType.publish", "pub", map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}, map[string]any{"definition": json.RawMessage(def)}), "committed", "")
	code, id := filer.command(map[string]any{"type": "filing.submit", "requestId": "pet", "input": wp.packet(t, "GC-PETITION-PACKET")})
	if code != 202 {
		t.Fatal(code)
	}
	ev := filer.outcome(id)
	want(run(clerk, "filing.assignJudge", "choose-judge", map[string]string{"list": "filing-" + ev["filingId"].(string)}, map[string]any{"judgeId": celia}), "committed", "")
	ev = run(clerk, "filing.accept", "acc", map[string]string{"list": "filing-" + ev["filingId"].(string)}, nil)
	if ev["outcome"] != "committed" {
		t.Fatalf("accept %v", ev)
	}
	caseID := ev["caseId"].(string)
	onCase := map[string]string{"list": caseID}
	// scheduledHearing reads the case's hearing without an outcome after ev.
	scheduledHearing := func(ev map[string]any) map[string]any {
		t.Helper()
		var cs map[string]any
		clerk.do("GET", "/cases/"+caseID+"?lsn="+ev["lsn"].(string), "", nil, &cs)
		for _, h := range cs["hearings"].([]any) {
			if h.(map[string]any)["status"] == "scheduled" {
				return h.(map[string]any)
			}
		}
		t.Fatalf("no scheduled hearing: %v", cs["hearings"])
		return nil
	}

	// The first hearing, at the citation's setting.
	ev = run(clerk, "hearing.set", "hs1", onCase, nil)
	want(ev, "committed", "")
	first := scheduledHearing(ev)["id"].(string)
	// The Hearing week grid shows it in its week, and not the week before.
	firstHearing := scheduledHearing(ev)
	at, _ := time.Parse(time.RFC3339, firstHearing["start"].(string))
	local := at.In(pacific("2027-01-01 00:00").Location())
	monday := local.AddDate(0, 0, -((int(local.Weekday()) + 6) % 7)).Format(time.DateOnly)
	var week struct {
		Week  string           `json:"week"`
		Items []map[string]any `json:"items"`
	}
	clerk.do("GET", "/hearing-week?week="+monday+"&lsn="+ev["lsn"].(string), "", nil, &week)
	inWeek := false
	for _, it := range week.Items {
		inWeek = inWeek || it["id"] == first
	}
	if week.Week != monday || !inWeek {
		t.Errorf("hearing week %s lacks hearing %s: %v", monday, first, week.Items)
	}
	// So does its month, whichever day of it is asked for.
	var month struct {
		Week, Month string
		Items       []map[string]any
	}
	if code := clerk.do("GET", "/hearing-week?month="+monday, "", nil, &month); code != 200 || month.Month != monday[:7] || month.Week != monday[:7]+"-01" || len(month.Items) != 1 {
		t.Errorf("hearing month %d %+v", code, month)
	}
	if code := clerk.do("GET", "/hearing-week?month=June", "", nil, nil); code != 400 {
		t.Errorf("a month that is no date: %d", code)
	}
	prev, _ := time.Parse(time.DateOnly, monday)
	clerk.do("GET", "/hearing-week?week="+prev.AddDate(0, 0, -7).Format(time.DateOnly), "", nil, &week)
	for _, it := range week.Items {
		if it["id"] == first {
			t.Errorf("the week before shows hearing %s", first)
		}
	}
	var outsiderWeek struct {
		Items []map[string]any `json:"items"`
	}
	wp.client(t, base, outsider).do("GET", "/hearing-week?week="+monday, "", nil, &outsiderWeek)
	for _, it := range outsiderWeek.Items {
		if it["id"] == first {
			t.Errorf("a user with no part in the case sees its hearing in the week")
		}
	}
	inHearings := map[string]string{"view": "hearings", "list": first}
	want(run(clerk, "hearing.outcome", "early", inHearings, map[string]any{"outcome": "held"}), "rejected", "has not begun")
	want(run(clerk, "hearing.continue", "c0", inHearings, nil), "rejected", "reason")
	want(run(clerk, "hearing.continue", "c1", inHearings, map[string]any{"date": "2027-02-27", "reason": "Fictional."}), "rejected", "not a court day")
	want(run(clerk, "hearing.continue", "c2", inHearings, map[string]any{"date": "2027-02-10", "reason": "Fictional."}), "rejected", "must be after February 22, 2027")
	want(run(filer, "hearing.continue", "c-filer", inHearings, map[string]any{"reason": "Fictional."}), "rejected", "Only court staff")
	ev = run(clerk, "hearing.continue", "c3", inHearings, map[string]any{"date": "2027-03-01", "reason": "Fictional: the investigator's report is not in."})
	want(ev, "committed", "")
	second := scheduledHearing(ev)["id"].(string)
	want(run(clerk, "hearing.vacate", "v0", inHearings, nil), "rejected", "already has an outcome")

	var h map[string]any
	clerk.do("GET", "/hearings/"+first+"?lsn="+ev["lsn"].(string), "", nil, &h)
	if h["status"] != "continued" || h["statusLabel"] != "Continued" {
		t.Errorf("continued hearing %v", h)
	}
	var cals []map[string]any
	clerk.do("GET", "/calendars", "", nil, &cals)
	var session string
	for _, c := range cals {
		if c["label"] == "Department 12 · Mon 1 Mar" && c["count"] == float64(1) {
			session = c["id"].(string)
		}
	}
	if session == "" {
		t.Fatalf("calendars %v", cals)
	}
	// The calendars, by courtroom, judge, and day.
	var calOpts map[string][]string
	clerk.do("GET", "/calendar-filter-options", "", nil, &calOpts)
	if !strings.Contains(strings.Join(calOpts["courtroom"], ","), "Department 12") {
		t.Errorf("calendar filter options %v", calOpts)
	}
	for q, n := range map[string]int{"courtroom=Department+12&from=2027-03-01&to=2027-03-01": 1, "courtroom=Department+99": 0, "to=2027-01-01": 0, "judge=Nobody": 0} {
		var some []map[string]any
		if code := clerk.do("GET", "/calendars?"+q, "", nil, &some); code != 200 || len(some) != n {
			t.Errorf("calendars %s: %d %v, want %d", q, code, some, n)
		}
	}
	if code := clerk.do("GET", "/calendars?from=soon", "", nil, nil); code != 400 {
		t.Errorf("a bad day: %d", code)
	}
	// The hearing brings its case along: who is in it, its other hearings,
	// and the newest docket entries first.
	clerk.do("GET", "/hearings/"+second, "", nil, &h)
	bench, _ := h["case"].(map[string]any)
	if bench == nil || len(bench["parties"].([]any)) == 0 || len(bench["hearings"].([]any)) != 1 || bench["hearings"].([]any)[0].(map[string]any)["id"] != first {
		t.Errorf("the case at the bench %v", bench)
	} else if entries := bench["docket"].([]any); !strings.Contains(entries[0].(map[string]any)["text"].(string), "continued to March 1, 2027") {
		t.Errorf("newest docket entry %v", entries[0])
	}
	var settings []map[string]any
	clerk.do("GET", "/calendars/"+session+"/settings", "", nil, &settings)
	if len(settings) != 1 || settings[0]["id"] != second || settings[0]["status"] != "scheduled" || settings[0]["day"] != "Morning" {
		t.Errorf("settings %v", settings)
	}
	var hist []map[string]any
	clerk.do("GET", "/hearings/"+second+"/history", "", nil, &hist)
	if len(hist) != 1 || hist[0]["what"] != "Continued a hearing to this one" || hist[0]["user"] != "Rosa Okafor" {
		t.Errorf("hearing history %v", hist)
	}

	// Vacated, set again three weeks out, then decided once it has begun.
	want(run(clerk, "hearing.vacate", "v1", map[string]string{"view": "hearings", "list": second}, nil), "committed", "")
	ev = run(clerk, "hearing.set", "hs2", onCase, nil)
	want(ev, "committed", "")
	if third := scheduledHearing(ev); !strings.HasPrefix(third["start"].(string), "2027-02-22") {
		t.Errorf("third hearing %v", third["start"])
	}
	setClock("2027-02-22 10:00")
	var begun map[string]any
	clerk.do("GET", "/cases/"+caseID+"?lsn="+ev["lsn"].(string), "", nil, &begun)
	if len(begun["hearingsWithoutOutcome"].([]any)) != 1 || len(begun["nextHearing"].([]any)) != 0 {
		t.Errorf("a hearing that began has no outcome: %v, next %v", begun["hearingsWithoutOutcome"], begun["nextHearing"])
	}
	want(run(clerk, "hearing.vacate", "v2", onCase, nil), "rejected", "has begun")
	ev = run(clerk, "hearing.outcome", "o1", onCase, map[string]any{"outcome": "decided", "note": "Fictional note.", "docket": "Fictional: the petitioner did not appear."})
	want(ev, "committed", "")
	var cs map[string]any
	clerk.do("GET", "/cases/"+caseID+"?lsn="+ev["lsn"].(string), "", nil, &cs)
	var texts []string
	for _, e := range cs["docket"].([]any) {
		texts = append(texts, e.(map[string]any)["text"].(string))
	}
	joined := strings.Join(texts, "\n")
	for _, w := range []string{"Hearing of February 22, 2027 continued to March 1, 2027. Reason: Fictional: the investigator's report is not in.",
		"Hearing of March 1, 2027 vacated.", "Hearing of February 22, 2027 held; matter decided. Fictional: the petitioner did not appear."} {
		if !strings.Contains(joined, w) {
			t.Errorf("docket lacks %q:\n%s", w, joined)
		}
	}

	// The appointment sets the annual accounting deadline; it is extended, then met.
	setClock("2027-03-15 14:30")
	ev = run(clerk, "case.event", "appoint", map[string]string{"caseId": caseID}, map[string]any{"event": "enter_appointment_order", "expectedRevision": cs["revision"],
		"input": map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-03-15"}, "appointees": []any{"appointee"}, "powers": []any{"manage_bank_accounts"}}})
	want(ev, "committed", "")
	clerk.do("GET", "/cases/"+caseID+"?lsn="+ev["lsn"].(string), "", nil, &cs)
	open := cs["openDeadlines"].([]any)
	if len(open) != 1 || open[0].(map[string]any)["due"] != "2028-03-15" || open[0].(map[string]any)["ruleLabel"] != "Annual accounting due" {
		t.Fatalf("deadlines %v", cs["deadlines"])
	}
	deadline := open[0].(map[string]any)["id"].(string)
	nods := readReport(t, clerk, "nodsCases")
	if nods.Total != 1 || nods.Stats["review"] != float64(1) || nods.Rows[0]["caseType"] != "Conservatorship-Adult" || nods.Rows[0]["decisionDate"] != "2027-03-15" || nods.Rows[0]["closedDate"] != "" {
		t.Fatalf("under supervision %+v", nods)
	}
	nodsSettings, _ := nods.Rows[0]["hearings"].([]any)
	wantDates := map[string]string{"Held": "2027-02-22", "Cancelled": "2027-03-01", "Continued": "2027-02-22"}
	for _, raw := range nodsSettings {
		item := raw.(map[string]any)
		outcome, _ := item["7.5"].(string)
		if len(item) != 2 || item["7.1"] != wantDates[outcome] {
			t.Fatalf("unexpected hearing items %v", item)
		}
		delete(wantDates, outcome)
	}
	if len(wantDates) != 0 {
		t.Fatalf("missing scheduled dates %v", wantDates)
	}
	if r := readReport(t, clerk, "cspCaseload"); r.Total != 1 || r.Rows[0]["caseType"] != "Conservatorship/Trusteeship" {
		t.Fatalf("CSP %+v", r)
	}
	setClock("2028-03-16 09:00")
	if r := readReport(t, clerk, "oversight"); r.Total != 1 || r.Stats["overdue"] != float64(1) || r.Rows[0]["daysLate"] != float64(1) {
		t.Fatalf("overdue %+v", r)
	}
	// The overdue deadline leads the case and the Deadlines view, for those
	// who may see the case.
	clerk.do("GET", "/cases/"+caseID, "", nil, &cs)
	if late := cs["overdueDeadlines"].([]any); len(late) != 1 || late[0].(map[string]any)["id"] != deadline {
		t.Errorf("overdue on the case %v", late)
	}
	if held := cs["appointments"].([]any); len(held) != 1 || held[0].(map[string]any)["standing"] != "In effect" || held[0].(map[string]any)["from"] != "2027-03-15" {
		t.Errorf("appointments %v", held)
	}
	count := func(c *apiClient, list string) (n int) {
		t.Helper()
		var lists, rows []map[string]any
		c.do("GET", "/deadline-lists", "", nil, &lists)
		c.do("GET", "/deadline-lists/"+list+"/cases", "", nil, &rows)
		for _, l := range lists {
			if l["id"] == list && l["count"] != float64(len(rows)) {
				t.Errorf("%s counts %v, lists %d", list, l["count"], len(rows))
			}
		}
		return len(rows)
	}
	if count(clerk, "overdue") != 1 || count(clerk, "gc") != 1 || count(clerk, "week") != 0 || count(clerk, "cr") != 0 {
		t.Error("the overdue case is not in its deadline lists")
	}
	if n := count(wp.client(t, base, outsider), "overdue"); n != 0 {
		t.Errorf("a user with no part in the case sees its deadline: %d", n)
	}
	// A reminder goes to the conservator, once, with a docket entry.
	want(run(clerk, "deadline.remind", "r1", onCase, map[string]any{"note": "Fictional: call the clerk for more time."}), "committed", "")
	want(run(clerk, "deadline.remind", "r2", onCase, map[string]any{}), "rejected", "already sent on March 16, 2028")
	want(run(wp.client(t, base, outsider), "deadline.remind", "r3", onCase, map[string]any{}), "rejected", "cannot do this")
	var sent, entries int
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT (SELECT count(*) FROM party_notice WHERE case_id = $1 AND purpose = 'overdue_reminder'),
		(SELECT count(*) FROM docket_entry WHERE case_id = $1 AND text LIKE 'Reminder issued: deadline (%) passed on March 15, 2028.')`, caseID).Scan(&sent, &entries); err != nil || sent != 1 || entries != 1 {
		t.Errorf("reminders sent %d, docketed %d, %v", sent, entries, err)
	}
	want(run(clerk, "deadline.extend", "x0", onCase, map[string]any{"deadline": deadline, "due": "2028-04-14"}), "rejected", "reason")
	want(run(clerk, "deadline.extend", "x1", onCase, map[string]any{"deadline": deadline, "due": "2028-03-01", "reason": "Fictional."}), "rejected", "after March 15, 2028")
	ev = run(clerk, "deadline.extend", "x2", onCase, map[string]any{"deadline": deadline, "due": "2028-04-14", "reason": "Fictional order granting 30 days."})
	want(ev, "committed", "")
	clerk.do("GET", "/cases/"+caseID+"?lsn="+ev["lsn"].(string), "", nil, &cs)
	next := cs["openDeadlines"].([]any)[0].(map[string]any)["id"].(string)
	if r := readReport(t, clerk, "oversight"); r.Total != 1 || r.Stats["overdue"] != float64(0) || r.Rows[0]["due"] != "2028-04-14" {
		t.Fatalf("extended %+v", r)
	}
	want(run(clerk, "deadline.remind", "r4", onCase, map[string]any{}), "rejected", "Nothing in this case is overdue")
	want(run(clerk, "deadline.satisfy", "s0", onCase, map[string]any{"deadline": deadline}), "rejected", "open deadline")
	ev = run(clerk, "deadline.satisfy", "s1", onCase, map[string]any{"deadline": next, "note": "Fictional: the accounting was filed."})
	want(ev, "committed", "")
	clerk.do("GET", "/cases/"+caseID+"?lsn="+ev["lsn"].(string), "", nil, &cs)
	ds := cs["deadlines"].([]any)
	if r := readReport(t, clerk, "oversight"); r.Total != 0 {
		t.Fatalf("met %+v", r)
	}
	if len(ds) != 1 || ds[0].(map[string]any)["due"] != "2028-04-14" || ds[0].(map[string]any)["statusLabel"] != "Met" || len(cs["openDeadlines"].([]any)) != 0 {
		t.Errorf("after extension and satisfaction %v", ds)
	}

	// History, filters, search, and the party.
	clerk.do("GET", "/cases/"+caseID+"/history", "", nil, &hist)
	if len(hist) < 8 || hist[0]["what"] != "Marked a deadline met" || hist[len(hist)-1]["what"] == "" {
		t.Errorf("case history %v", hist)
	}
	var list []map[string]any
	clerk.do("GET", "/case-lists/recent/cases?status=Under+supervision", "", nil, &list)
	if len(list) != 1 || list[0]["id"] != caseID {
		t.Errorf("filtered by state %v", list)
	}
	clerk.do("GET", "/case-lists/recent/cases?status=Closed", "", nil, &list)
	clerk.do("GET", "/case-lists/recent/cases?filedTo=2027-01-31", "", nil, &list)
	if len(list) != 0 {
		t.Errorf("filtered by date %v", list)
	}
	var lists []map[string]any
	clerk.do("GET", "/case-lists?judge=Celia+Moreno", "", nil, &lists)
	for _, l := range lists {
		if l["id"] == "recent" && l["count"] != float64(1) {
			t.Errorf("counted %v", l)
		}
	}
	var opts map[string][]string
	clerk.do("GET", "/case-filter-options", "", nil, &opts)
	if !strings.Contains(strings.Join(opts["stateLabel"], ","), "Under supervision") || !strings.Contains(strings.Join(opts["judge"], ","), "Celia Moreno") {
		t.Errorf("filter options %v", opts)
	}
	var found []map[string]any
	clerk.do("GET", "/search?q="+cs["caseNumber"].(string)[:14], "", nil, &found)
	if len(found) == 0 || found[0]["id"] != caseID || found[0]["kind"] != "case" {
		t.Errorf("search by number %v", found)
	}
	parties := cs["parties"].([]any)
	name := parties[0].(map[string]any)["name"].(string)
	clerk.do("GET", "/search?kind=party&q="+strings.Fields(name)[0][:3], "", nil, &found)
	if len(found) == 0 || found[0]["kind"] != "party" {
		t.Fatalf("party search %q: %v", name, found)
	}
	var party map[string]any
	if code := clerk.do("GET", "/parties/"+found[0]["id"].(string), "", nil, &party); code != 200 || party["caseCount"] != float64(1) {
		t.Errorf("party %d %v", code, party)
	}
}
