package devserver

import (
	"fmt"
	"hash/fnv"
	"net/http"
	"slices"
	"strings"
	"time"

	"openxcms/internal/devdata"
)

// The stand-in's version of what the API shows of a case at a glance
// (docs/requirements/ui.md): fictional charges, judgments, and appointments
// that fit each generated case's practice and state, its parties' other
// cases, and cases by next deadline. They are the same on every run.

func caseHash(c devdata.Case) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("overview/" + c.ID))
	return h.Sum64()
}

func dollars(cents int64) map[string]any { return map[string]any{"amount": cents, "currency": "USD"} }

var exampleCharges = []struct{ statute, level string }{
	{"RSC 459 Burglary", "Felony"}, {"RSC 487 Grand theft", "Felony"}, {"RSC 245 Assault", "Felony"},
	{"RSC 484 Petty theft", "Misdemeanor"}, {"RSC 594 Vandalism", "Misdemeanor"}, {"RSC 148 Obstructing an officer", "Misdemeanor"},
}

// practiceRecord is the practice's own facts about a generated case.
func practiceRecord(rs *records, c devdata.Case) map[string]any {
	h := caseHash(c)
	day := func(n int) string { return c.Opened.AddDate(0, 0, n).Format(time.DateOnly) }
	party := func(role string) string {
		for _, p := range c.Parties {
			if p.Role == role {
				return rs.parties[p.PartyID].Name()
			}
		}
		return ""
	}
	out := map[string]any{}
	switch c.Practice {
	case "criminal":
		charges, sentences := []map[string]any{}, []map[string]any{}
		for i := range int(h%3) + 1 {
			x := exampleCharges[(int(h>>8%3)+i*2)%len(exampleCharges)] // the first is a felony
			row := map[string]any{"count": i + 1, "defendant": party("Defendant"), "statute": x.statute, "level": x.level, "offenseDate": day(-9 - int(h>>16%20)),
				"plea": "", "result": "Open", "amendedFrom": "", "open": true}
			switch c.State {
			case "Pending trial":
				row["plea"] = "Not guilty"
			case "Dismissed":
				row["plea"], row["result"], row["resultOn"], row["open"] = "Not guilty", "Dismissed", day(60), false
			case "Sentenced":
				row["open"], row["resultOn"] = false, day(90)
				if i == 0 {
					row["plea"], row["result"] = "Guilty", "Convicted by plea"
					sentences = append(sentences, map[string]any{"count": 1, "defendant": party("Defendant"), "imposed": day(104),
						"terms": fmt.Sprintf("%d days in jail, 60 suspended; %d months of probation; fine $%d.00", 90+30*(h>>4%4), 12*(h>>6%3+1), 250*(h>>10%4+1))})
				} else {
					row["plea"], row["result"] = "Not guilty", "Dismissed"
				}
			}
			charges = append(charges, row)
		}
		out["standingOrders"] = exampleOrders(c, party("Defendant"))
		out["charges"], out["sentences"], out["excludedTime"] = charges, sentences, []map[string]any{}
	case "family":
		out["standingOrders"] = exampleOrders(c, party("Respondent"))
	case "probate":
		out["standingOrders"] = exampleOrders(c, party("Personal representative"))
	case "civil":
		served := map[string]any{"defendant": party("Defendant"), "method": "", "served": "", "answered": "", "standing": "Not served"}
		judgments := []map[string]any{}
		if c.State != "Pending service" {
			served["method"], served["served"], served["answered"], served["standing"] = "personal delivery", day(18), day(41), "Answered"
		}
		if c.State == "Judgment entered" {
			total := int64(h>>12%40+5) * 100_000
			balance, standing := total, "Unsatisfied"
			if h>>20%3 == 0 {
				balance, standing = 0, "Satisfied"
			}
			judgments = append(judgments, map[string]any{"kind": "After trial", "creditor": party("Plaintiff"), "debtors": party("Defendant"), "entered": day(210),
				"standing": standing, "open": balance > 0, "total": dollars(total), "balance": dollars(balance)})
		}
		out["service"], out["judgments"], out["writs"] = []map[string]any{served}, judgments, []map[string]any{}
	case "guardianship_conservatorship":
		rows := []map[string]any{}
		if c.State != "Pending" {
			until, standing := "", "In effect"
			if c.State == "Closed" {
				until, standing = day(700), "Ended"
			}
			rows = append(rows, map[string]any{"fiduciaries": party("Conservator"), "person": party("Protected person"), "powers": "collect income, pay expenses, manage property",
				"from": day(45), "until": until, "standing": standing})
		}
		out["appointments"] = rows
	}
	return out
}

// exampleOrders are a generated case's warrant, bond, or protection order.
func exampleOrders(c devdata.Case, who string) []map[string]any {
	row := func(kind, detail string, cents int64) []map[string]any {
		o := map[string]any{"id": "example", "kind": kind, "who": who, "detail": detail, "from": c.Opened.AddDate(0, 0, 3).Format(time.DateOnly), "until": "", "status": "In effect", "open": true}
		if cents > 0 {
			o["amount"] = dollars(cents)
		}
		return []map[string]any{o}
	}
	h := caseHash(c) >> 48
	switch {
	case who == "" || c.State == "Dismissed" || c.State == "Sentenced" || c.State == "Closed":
	case c.Practice == "criminal" && h%4 == 0:
		return row("Warrant", "Failure to appear", 0)
	case c.Practice == "criminal" && h%4 < 3:
		return row("Bond", "Surety", int64(h>>4%10+1)*250_000)
	case c.Practice == "probate" && c.State == "Letters issued":
		return row("Letters", "Full authority to settle the estate", 0)
	case c.Practice == "family" && h%4 == 0:
		o := row("Protection order", "Stay away and no contact", 0)
		o[0]["status"] = "Not served"
		if h>>4%2 == 0 {
			o[0]["served"] = c.Opened.AddDate(0, 0, 5).Format(time.DateOnly)
			o[0]["status"] = "Served"
		}
		return o
	}
	return []map[string]any{}
}

// markStanding marks a listed case that has an order in effect.
func markStanding(c devdata.Case, row map[string]any) {
	for _, o := range exampleOrders(c, "-") {
		if flag := map[string]string{"Warrant": "hasWarrant", "Bond": "hasBond", "Protection order": "hasProtectionOrder"}[o["kind"].(string)]; flag != "" {
			row[flag] = true
		}
	}
}

// exampleDeadline is a generated case's next deadline, for supervised and
// pending cases of some practices, set around the server's day.
func exampleDeadline(c devdata.Case, now time.Time) (map[string]any, bool) {
	rule, who := "", ""
	switch {
	case c.Practice == "guardianship_conservatorship" && c.State == "Under supervision":
		rule, who = "Annual accounting due", "Conservator"
	case c.Practice == "probate" && c.State == "Letters issued":
		rule, who = "Inventory and appraisal due", "Personal representative"
	case c.Practice == "civil" && c.State == "Pending service":
		rule, who = "Proof of service due", "Plaintiff"
	default:
		return nil, false
	}
	h := caseHash(c)
	if h>>32%4 != 0 {
		return nil, false
	}
	due := now.In(weekZone).AddDate(0, 0, int(h>>40%130)-40)
	if !due.After(c.Opened) {
		return nil, false
	}
	return map[string]any{"id": "example-" + c.ID, "rule": strings.ToLower(strings.ReplaceAll(rule, " ", "_")), "ruleLabel": rule, "due": due.Format(time.DateOnly),
		"responsible": who, "status": "open", "statusLabel": "Open"}, true
}

// overview adds to a generated case's detail what the API adds to a case.
func (s *Server) overview(rs *records, c devdata.Case, out map[string]any) {
	for k, v := range practiceRecord(rs, c) {
		out[k] = v
	}
	related := []map[string]any{}
	seen := map[string]int{}
	for _, p := range c.Parties {
		for _, i := range rs.CasesOf(p.PartyID) {
			o := rs.Cases[i]
			if o.ID == c.ID {
				continue
			}
			who := rs.parties[p.PartyID].Name()
			for _, q := range o.Parties {
				if q.PartyID == p.PartyID {
					who += " (" + strings.ToLower(q.Role) + ")"
				}
			}
			if at, ok := seen[o.ID]; ok {
				related[at]["parties"] = related[at]["parties"].(string) + ", " + who
				continue
			}
			seen[o.ID] = len(related)
			related = append(related, map[string]any{"caseId": o.ID, "caseNumber": o.Number, "caption": o.Caption, "caseType": o.TypeLabel, "stateLabel": o.State, "parties": who})
		}
	}
	out["relatedCases"] = related
	// Other party records with the same name may be the same person.
	same := []map[string]any{}
	for _, p := range c.Parties {
		name := rs.parties[p.PartyID].Name()
		for _, o := range rs.Parties {
			if o.ID == p.PartyID || o.Name() != name {
				continue
			}
			for _, i := range rs.CasesOf(o.ID) {
				if q := rs.Cases[i]; q.ID != c.ID && len(same) < 50 {
					same = append(same, map[string]any{"partyId": o.ID, "name": name, "caseId": q.ID, "caseNumber": q.Number, "caption": q.Caption, "stateLabel": q.State})
				}
			}
		}
	}
	out["sameName"] = same
	deadlines, overdue := []map[string]any{}, []map[string]any{}
	now := s.cfg.Now()
	if d, ok := exampleDeadline(c, now); ok {
		deadlines = append(deadlines, d)
		if d["due"].(string) < now.In(weekZone).Format(time.DateOnly) {
			overdue = append(overdue, d)
		}
	}
	// openDeadlines stays empty: the example cases' deadlines cannot be met
	// or extended, so no command offers them.
	out["deadlines"], out["openDeadlines"], out["overdueDeadlines"] = deadlines, []map[string]any{}, overdue
	flags := []threadNote{}
	if notes, ok := out["notes"].([]threadNote); ok {
		for _, n := range slices.Backward(notes) {
			if n.Tag != "" && len(flags) < 3 {
				flags = append(flags, n)
			}
		}
	}
	out["flags"], out["hearingsWithoutOutcome"], out["nextHearing"] = flags, []map[string]any{}, []map[string]any{}
	if list, ok := out["hearings"].([]map[string]any); ok {
		for _, h := range list {
			if at, err := time.Parse(time.RFC3339, fmt.Sprint(h["start"])); err == nil && at.After(now) {
				out["nextHearing"] = []map[string]any{h}
				break
			}
		}
	}
	warrants, unserved := []map[string]any{}, []map[string]any{}
	if list, ok := out["standingOrders"].([]map[string]any); ok {
		for _, o := range list {
			if o["kind"] == "Warrant" {
				warrants = append(warrants, o)
			}
			if o["kind"] == "Protection order" && o["served"] == nil {
				unserved = append(unserved, o)
			}
		}
	}
	out["warrants"], out["unservedOrders"] = warrants, unserved
	out["beforeClosing"] = beforeClosing(out)
}

// beforeClosing lists what is still open in a case, as the API does.
func beforeClosing(out map[string]any) []map[string]any {
	list := []map[string]any{}
	rows := func(key string) []map[string]any { r, _ := out[key].([]map[string]any); return r }
	for _, d := range rows("deadlines") {
		list = append(list, map[string]any{"kind": "Deadline", "what": d["ruleLabel"], "date": d["due"]})
	}
	for _, h := range rows("hearings") {
		if h["status"] == "scheduled" {
			list = append(list, map[string]any{"kind": "Hearing", "what": h["hearingType"], "date": strings.SplitN(fmt.Sprint(h["start"]), "T", 2)[0]})
		}
	}
	for _, o := range rows("standingOrders") {
		if o["kind"] != "Protection order" {
			list = append(list, map[string]any{"kind": o["kind"], "what": o["detail"], "date": o["from"]})
		}
	}
	return list
}

// remindExample plays the court's reminder of an overdue deadline
// (deadline.remind) on a generated case: a docket entry, and nothing sent.
func (s *Server) remindExample(actor user, cmd command) string {
	id, now := cmd.Target["list"], s.cfg.Now()
	if !s.caseVisible(actor.UserID, id) {
		return "Choose a case to send a reminder in."
	}
	for c := range s.listCases(actor.UserID) {
		d, ok := map[string]any(nil), false
		if c.ID == id {
			d, ok = exampleDeadline(c, now)
		}
		if !ok || d["due"].(string) >= now.In(weekZone).Format(time.DateOnly) {
			continue
		}
		if last, ok := s.reminded[id]; ok && now.Sub(last) < 7*24*time.Hour {
			return "A reminder was already sent on " + last.In(weekZone).Format("January 2, 2006") + ". Wait 7 days before another."
		}
		s.reminded[id] = now
		due, _ := time.Parse(time.DateOnly, d["due"].(string))
		s.cases.addDocket(id, docketEntry{Text: fmt.Sprintf("Reminder issued: deadline (%s) passed on %s.", strings.ToLower(d["ruleLabel"].(string)), due.Format("January 2, 2006")), Entered: now})
		return ""
	}
	return "Nothing in this case is overdue."
}

// deadlineRows are the generated cases by next deadline, as the API lists
// them.
func (s *Server) deadlineRows(r *http.Request) []map[string]any {
	now := s.cfg.Now()
	today := now.In(weekZone).Format(time.DateOnly)
	in := func(days int) string { return now.In(weekZone).AddDate(0, 0, days).Format(time.DateOnly) }
	out := []map[string]any{}
	for c := range s.listCases(me(s, r)) {
		d, ok := exampleDeadline(c, now)
		if !ok {
			continue
		}
		due := d["due"].(string)
		group, list := "Later", "later"
		switch {
		case due < in(-30):
			group, list = "More than 30 days overdue", "overdue"
		case due < today:
			group, list = "Overdue", "overdue"
		case due <= in(7):
			group, list = "Due in 7 days", "week"
		case due <= in(30):
			group, list = "Due in 30 days", "month"
		}
		out = append(out, map[string]any{"id": c.ID, "caption": c.Caption, "caseNumber": c.Number, "practice": c.Practice, "ruleLabel": d["ruleLabel"], "due": due,
			"responsible": d["responsible"], "open": 1, "group": group, "list": list, "overdue": list == "overdue", "confidential": c.Confidential})
	}
	slices.SortStableFunc(out, func(a, b map[string]any) int { return strings.Compare(a["due"].(string), b["due"].(string)) })
	return out
}

var deadlinePractices = map[string]string{"gc": "guardianship_conservatorship", "pr": "probate", "fl": "family", "cv": "civil", "cr": "criminal"}

func inDeadlineList(id string, row map[string]any) bool {
	if p := deadlinePractices[id]; p != "" {
		return row["practice"] == p && row["list"] != "later"
	}
	return row["list"] == id
}

// handleDeadlineLists gives the counts the API adds its own to. The lists'
// labels are the API's.
func (s *Server) handleDeadlineLists(w http.ResponseWriter, r *http.Request) {
	rows := s.deadlineRows(r)
	out := []map[string]any{}
	for _, l := range [][4]string{{"overdue", "Overdue", "When due", "alert"}, {"week", "Due in 7 days", "When due", "clock"}, {"month", "Due in 30 days", "When due", "calendar"},
		{"later", "Later", "When due", "calendar"}, {"gc", "Guardianship & conservatorship", "Overdue or due in 30 days", "folder"}, {"pr", "Probate", "Overdue or due in 30 days", "folder"},
		{"fl", "Family", "Overdue or due in 30 days", "folder"}, {"cv", "Civil", "Overdue or due in 30 days", "folder"}, {"cr", "Criminal", "Overdue or due in 30 days", "folder"}} {
		n := 0
		for _, row := range rows {
			if inDeadlineList(l[0], row) {
				n++
			}
		}
		out = append(out, map[string]any{"id": l[0], "label": l[1], "group": l[2], "icon": l[3], "count": n})
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleDeadlineList(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, row := range s.deadlineRows(r) {
		if inDeadlineList(r.PathValue("id"), row) {
			out = append(out, row)
		}
	}
	writeJSON(w, 200, out[:min(len(out), 500)])
}

// benchCase is a generated case beside its hearing, as the API gives it.
func benchCase(rs *records, c devdata.Case) map[string]any {
	out := practiceRecord(rs, c)
	parties := []map[string]any{}
	for _, p := range c.Parties {
		parties = append(parties, map[string]any{"partyId": p.PartyID, "name": rs.parties[p.PartyID].Name(), "role": p.Role})
	}
	docket := []map[string]any{}
	for _, e := range slices.Backward(c.Docket) {
		docket = append(docket, map[string]any{"number": e.Number, "entered": e.Entered.Format(time.DateOnly), "text": e.Text})
	}
	out["parties"], out["docket"] = parties, docket[:min(len(docket), 10)]
	return out
}
