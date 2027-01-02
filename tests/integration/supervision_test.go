package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"openxcms/internal/objstore"
	"openxcms/internal/office"
)

// The sample agency's people, and the person it supervises
// (internal/office/dev.go).
var odette, ruben, mina, theo, casey = office.DevPeople[7].ID, office.DevPeople[8].ID, office.DevPeople[9].ID, office.DevPeople[10].ID, office.DevPeople[11].ID

type vals = map[string]any

// agency is a supervision office with one of each role; officeEnv's
// clock says 2027-02-01.
func (e *officeEnv) agency() func(string) *officeUser {
	e.t.Helper()
	waitFor(e.t, func() bool {
		return e.wp.count(e.t, e.wp.replica.Pool, `SELECT count(*) FROM app_user WHERE user_id = $1`, casey) == 1
	})
	_, as := e.officeOf(office.Supervision, "Agency", odette, "supervisor", ruben, "officer", mina, "caseManager", theo, "staff", elena)
	return as
}

func (u *officeUser) supervise(name, practice string, more ...vals) (matter, client map[string]any) {
	u.e.t.Helper()
	client = u.add("contact", "", vals{"name": name})
	v := vals{"title": name, "client": id(client), "practice": practice, "openedOn": "2027-01-01"}
	for _, m := range more {
		for k, x := range m {
			v[k] = x
		}
	}
	return u.add("matter", "", v), client
}

func (u *officeUser) reread(kind string, rec map[string]any) map[string]any {
	u.e.t.Helper()
	m := rec["matterId"].(string)
	for _, r := range u.records(m, kind) {
		if id(r) == id(rec) {
			return r
		}
	}
	u.e.t.Fatalf("%s %s is gone", kind, id(rec))
	return nil
}

func num(v any) string { return fmt.Sprint(v) }

// Law and supervision offices share the tables and see only their own kinds.
func TestSupervisionIsItsOwnKindOfOffice(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	_, firm := e.office("Firm", marcusO)
	o := as(odette).get("")
	names := []string{}
	for _, k := range o["kinds"].([]any) {
		names = append(names, k.(vals)["name"].(string))
	}
	if !slices.Contains(names, "term") || slices.Contains(names, "charge") || slices.Contains(names, "evidence") {
		t.Errorf("an agency's kinds: %v", names)
	}
	law := firm(marcusO)
	lm := law.matter("Theirs")
	code, out := law.create("term", id(lm), vals{"program": "probation", "startsOn": "2027-01-01"})
	e.refused("a firm's term", code, out, 404, "notFound", "")
	code, out = as(odette).call("POST", "/conflicts", vals{"requestId": "x", "names": []string{"A B"}})
	e.refused("an agency's conflict search", code, out, 404, "notFound", "")
	if code, _ := law.call("GET", "/reports/supervised", nil); code != 404 {
		t.Errorf("a firm's supervision report: %d", code)
	}
	if code, _ := as(odette).call("GET", "/reports/charging", nil); code != 404 {
		t.Errorf("an agency's charging report: %d", code)
	}
	if code, _ := law.call("POST", "/draws", vals{"requestId": "x", "group": "Blue", "count": 1}); code != 404 {
		t.Errorf("a firm's draw: %d", code)
	}
	code, out = as(odette).create("member", "", vals{"userId": priya, "displayName": "P", "role": "attorney"})
	e.refused("an attorney in an agency", code, out, 422, "invalid", "role")
	m, _ := as(mina).supervise("Casey Example", "probation")
	if code, _ := law.call("GET", "/matters/"+id(m), nil); code != 404 {
		t.Errorf("a firm reads the agency's case: %d", code)
	}
	// Support staff do not see what caseworkers record.
	v := as(elena).get("/matters/" + id(m))
	if _, ok := v["records"].(vals)["assessment"]; ok || v["standing"] != nil {
		t.Error("staff see assessments or standing")
	}
	code, out = as(elena).create("violation", id(m), vals{"kind": "technical", "occurredOn": "2027-01-10", "description": "x"})
	e.refused("staff's violation", code, out, 403, "notYourRole", "")
	if p := v["records"].(vals)["participant"].([]any); len(p) != 1 || p[0].(vals)["role"] != "client" {
		t.Errorf("the case's people: %v", p)
	}
}

func TestSupervisionTerms(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	u := as(mina)
	m, _ := u.supervise("Casey Example", "probation")
	code, out := u.create("term", id(m), vals{"program": "probation", "startsOn": "2027-01-15", "period": 12})
	e.refused("a period with no unit", code, out, 422, "required", "periodUnit")
	term := u.add("term", id(m), vals{"program": "probation", "startsOn": "2027-01-15", "period": 12, "periodUnit": "months", "governing": true})
	ends := func(want any, status string) {
		t.Helper()
		if r := u.reread("term", term); r["endsOn"] != want || r["status"] != status {
			t.Errorf("ends %v %v, want %v %v", r["endsOn"], r["status"], want, status)
		}
	}
	ends("2028-01-15", "active")
	u.add("adjustment", id(m), vals{"term": id(term), "kind": "credit", "fromOn": "2027-01-15", "days": 10, "basis": "Jail"})
	ends("2028-01-05", "active")
	toll := u.add("adjustment", id(m), vals{"term": id(term), "kind": "tolled", "fromOn": "2027-01-20", "basis": "Absconded"})
	ends(nil, "tolled")
	toll = u.set("adjustment", toll, vals{"toOn": "2027-01-30"})
	if num(toll["days"]) != "10" {
		t.Errorf("tolled %v days", toll["days"])
	}
	ends("2028-01-15", "active")
	u.add("adjustment", id(m), vals{"term": id(term), "kind": "extended", "fromOn": "2027-01-20", "days": 5, "basis": "Order"})
	ends("2028-01-20", "active")
	if code, _ := u.call("DELETE", "/records/adjustment/"+id(toll), nil); code != 200 {
		t.Errorf("remove the tolling: %d", code)
	}
	ends("2028-01-10", "active")
	code, out = u.create("adjustment", id(m), vals{"term": id(term), "kind": "credit", "fromOn": "2027-01-15", "basis": "x"})
	e.refused("a credit of no days", code, out, 422, "required", "days")
	code, out = u.call("DELETE", "/records/term/"+id(term), nil)
	e.refused("a term with adjustments", code, out, 422, "inUse", "")
	// Parole and probation run side by side, each its own term; one governs.
	parole := u.add("term", id(m), vals{"program": "parole", "authority": "board", "startsOn": "2027-02-01", "governing": true})
	if u.reread("term", term)["governing"] != false || u.reread("term", parole)["governing"] != true {
		t.Error("two terms govern")
	}
	if u.reread("term", parole)["endsOn"] != nil {
		t.Error("a term with no period ends")
	}
	if s := u.get("/matters/" + id(m))["standing"].(vals); s["endsOn"] != nil {
		t.Errorf("the governing term ends %v", s["endsOn"])
	}
}

const (
	screen = "Prior trouble [attitudes]: none=0, some=2\nWork: yes=0, no=1\nDrugs [substanceUse]: never=0, often=3"
	scores = "minimum: 0-1\nmedium: 2-3\nmaximum: 4-6"
)

func TestSupervisionAssessment(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss, u := as(ruben), as(mina)
	for name, v := range map[string]vals{
		"badQuestion questions": {"name": "A", "questions": "No answers", "levels": scores},
		"badLevels levels":      {"name": "A", "questions": screen, "levels": "minimum: 0-1\nmaximum: 3-6"}, // 2 has no level
	} {
		code, out := boss.create("instrument", "", v)
		p, f, _ := strings.Cut(name, " ")
		e.refused(name, code, out, 422, p, f)
	}
	code, out := u.create("instrument", "", vals{"name": "A", "questions": screen, "levels": scores})
	e.refused("an officer's instrument", code, out, 403, "notYourRole", "")
	tool := boss.add("instrument", "", vals{"name": "Screen", "questions": screen, "levels": scores, "reassessAfter": 180})
	m, _ := u.supervise("Casey Example", "probation")
	code, out = u.create("assessment", id(m), vals{"instrument": id(tool), "purpose": "initial", "assessedOn": "2027-01-20", "answers": []int{0, 1}})
	e.refused("one answer short", code, out, 422, "answerAll", "answers")
	code, out = u.create("assessment", id(m), vals{"instrument": id(tool), "purpose": "initial", "assessedOn": "2027-01-20", "answers": []int{0, 1, 2}})
	e.refused("an answer not offered", code, out, 422, "answerAll", "answers")
	a := u.add("assessment", id(m), vals{"instrument": id(tool), "purpose": "initial", "assessedOn": "2027-01-20", "answers": []int{0, 0, 1}})
	if num(a["score"]) != "3" || a["level"] != "medium" || a["needs"] != "substanceUse" || a["nextOn"] != "2027-07-19" {
		t.Errorf("assessment %v", a)
	}
	level := func(want string) map[string]any {
		t.Helper()
		m := u.get("/matters/" + id(m))["matter"].(vals)
		if m["level"] != want {
			t.Errorf("level %v, want %s", m["level"], want)
		}
		return m
	}
	code, out = u.change("matter", level("medium"), vals{"level": "minimum"})
	e.refused("a level by hand", code, out, 422, "levelByAssessment", "level")
	// An override needs a reason and a second person.
	code, out = u.change("assessment", a, vals{"overrideLevel": "maximum"})
	e.refused("an override with no reason", code, out, 422, "required", "overrideReason")
	a = u.set("assessment", a, vals{"overrideLevel": "maximum", "overrideReason": "New threat"})
	if a["approval"] != "requested" {
		t.Errorf("approval %v", a["approval"])
	}
	level("medium")
	code, out = u.change("assessment", a, vals{"approval": "approved"})
	e.refused("an officer approves", code, out, 403, "notYourRole", "")
	if l := boss.get("/day")["approvals"].([]any); len(l) != 1 {
		t.Errorf("waiting for approval: %v", l)
	}
	boss.set("assessment", a, vals{"approval": "approved"})
	level("maximum")
	// The instrument changes later; what was asked does not.
	boss.set("instrument", tool, vals{"questions": strings.Replace(screen, "Work", "Job", 1)})
	if q := u.reread("assessment", a)["answers"].([]any)[1].(vals)["question"]; q != "Work" {
		t.Errorf("the question asked: %v", q)
	}
}

func TestSupervisionContactsAndTests(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss, u := as(ruben), as(mina)
	boss.add("standard", "", vals{"level": "medium", "kind": "office", "count": 2, "period": 30})
	boss.add("standard", "", vals{"level": "medium", "kind": "home", "count": 1, "period": 90, "practice": "parole"})
	m, _ := u.supervise("Casey Example", "probation", vals{"level": "medium", "testGroup": "Blue"})
	due := func() []any { return u.get("/matters/" + id(m))["standing"].(vals)["due"].([]any) }
	if d := due(); len(d) != 1 || d[0].(vals)["dueOn"] != "2027-01-31" {
		t.Errorf("due with no contacts: %v", d)
	}
	visit := func(at, result string) {
		u.add("visit", id(m), vals{"kind": "office", "happenedAt": at, "result": result})
	}
	visit("2027-01-10T10:00:00-08:00", "completed")
	visit("2027-01-28T10:00:00-08:00", "missed")
	if d := due(); d[0].(vals)["dueOn"] != "2027-01-31" { // one of the two
		t.Errorf("due after one: %v", d)
	}
	visit("2027-01-30T22:00:00-08:00", "completed") // the 31st in UTC
	if d := due(); d[0].(vals)["dueOn"] != "2027-02-09" || d[0].(vals)["lastOn"] != "2027-01-30" {
		t.Errorf("due after two: %v", d)
	}
	code, out := u.create("visit", id(m), vals{"kind": "office", "happenedAt": "2027-02-02T10:00:00-08:00"})
	e.refused("a contact tomorrow", code, out, 422, "future", "happenedAt")
	var what []string
	for _, a := range u.get("/day")["attention"].([]any) {
		what = append(what, a.(vals)["what"].(string))
	}
	if !slices.Contains(what, "missedContact") || slices.Contains(what, "contactDue") {
		t.Errorf("needs attention: %v", what)
	}
	rows := boss.get("/reports/contactStandards")["rows"].([]any)
	if len(rows) != 1 || fmt.Sprint(rows[0]) != "[Member officer 1 1 1 0 100]" {
		t.Errorf("contact standards: %v", rows)
	}

	// A draw takes only people of the group who can come, once a day.
	for i := range 4 {
		boss.supervise(fmt.Sprintf("Person %d", i), "probation", vals{"testGroup": "blue"})
	}
	boss.supervise("Jailed", "probation", vals{"testGroup": "Blue", "inCustody": true})
	draw := vals{"requestId": "d1", "group": "Blue", "count": 3}
	code, out = u.call("POST", "/draws", draw)
	if code != 200 || len(out["drawn"].([]any)) != 3 || num(out["inGroup"]) != "5" {
		t.Fatalf("draw: %d %v", code, out)
	}
	if _, again := u.call("POST", "/draws", draw); len(again["drawn"].([]any)) != 0 {
		t.Errorf("the same draw drew again: %v", again)
	}
	_, out = u.call("POST", "/draws", vals{"requestId": "d2", "group": "Blue", "count": 50})
	if len(out["drawn"].([]any)) != 2 {
		t.Errorf("the rest: %v", out)
	}
	code, out = u.call("POST", "/draws", vals{"requestId": "d3", "group": "Blue", "count": 1})
	e.refused("an empty group", code, out, 422, "nobody", "group")
	test := u.records(id(m), "drugTest")[0]
	code, out = u.change("drugTest", test, vals{"result": "positive"})
	e.refused("positive for nothing", code, out, 422, "required", "substances")
	sober := func() string { return num(u.get("/matters/" + id(m))["standing"].(vals)["phase"].(vals)["soberDays"]) }
	if s := sober(); s != "31" {
		t.Errorf("sober %s days", s)
	}
	test = u.set("drugTest", test, vals{"result": "positive", "substances": "THC", "confirmation": "pending"})
	if s := sober(); s != "0" {
		t.Errorf("sober %s days after a positive", s)
	}
	u.set("drugTest", test, vals{"confirmation": "notConfirmed"})
	if s := sober(); s != "31" {
		t.Errorf("sober %s days after the lab", s)
	}
}

// What a treatment program says needs the person's consent, 42 CFR 2.35.
func TestSupervisionTreatmentNeedsConsent(t *testing.T) {
	e := newOfficeEnv(t)
	u := e.agency()(theo)
	m, _ := u.supervise("Casey Example", "treatmentCourt")
	clinic := u.add("contact", "", vals{"name": "Clinic", "kind": "organization"})
	code, out := u.create("referral", id(m), vals{"service": "substanceUse", "provider": id(clinic), "referredOn": "2027-01-05", "status": "enrolled"})
	e.refused("enrolled with no consent", code, out, 422, "noConsent", "status")
	ref := u.add("referral", id(m), vals{"service": "substanceUse", "provider": id(clinic), "referredOn": "2027-01-05"})
	code, out = u.change("referral", ref, vals{"attended": 3})
	e.refused("attendance with no consent", code, out, 422, "noConsent", "attended")
	u.add("referral", id(m), vals{"service": "employment", "provider": id(clinic), "referredOn": "2027-01-05", "status": "enrolled", "attended": 2})
	c := u.add("consent", id(m), vals{"provider": id(clinic), "recipient": "agency", "purpose": "Progress", "information": "Attendance", "signedOn": "2027-01-05", "expiresOn": "2027-06-01"})
	ref = u.set("referral", ref, vals{"status": "enrolled", "attended": 3})
	u.add("template", "", vals{"name": "Report", "kind": "courtReport", "body": "{{people.client}}\n{{programs}}\n{{violations}}\n{{owed}}"})
	tpl := u.get("")["templates"].([]any)[0].(vals)["recordId"]
	report := func(n string) string {
		t.Helper()
		if code, out := u.call("POST", "/generate", vals{"requestId": n, "templateId": tpl, "matterIds": []string{id(m)}}); code != 200 {
			t.Fatalf("draft: %d %v", code, out)
		}
		d := u.records(id(m), "document")[0]
		_, raw, _ := u.send("GET", "/documents/"+id(d)+"/file", "", nil)
		u.call("DELETE", "/records/document/"+id(d), nil)
		return unzipped(t, raw)
	}
	if r := report("r1"); strings.Contains(r, "substanceUse") || !strings.Contains(r, "employment, Clinic: enrolled, attended 2") || !strings.Contains(r, "Casey Example") {
		t.Errorf("a report with no consent for the court: %s", r)
	}
	u.add("consent", id(m), vals{"provider": id(clinic), "recipient": "court", "purpose": "Progress", "information": "Attendance", "signedOn": "2027-01-05", "expiresOn": "2027-06-01"})
	if r := report("r2"); !strings.Contains(r, "substanceUse, Clinic: enrolled, attended 3") {
		t.Errorf("a report the person consented to: %s", r)
	}
	u.set("consent", c, vals{"revokedOn": "2027-02-01"})
	code, out = u.change("referral", ref, vals{"attended": 4})
	e.refused("attendance after revoking", code, out, 422, "noConsent", "attended")
}

func TestSupervisionResponsesAndPhases(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss, u := as(ruben), as(theo)
	one := boss.add("phaseRule", "", vals{"name": "One", "position": 1, "minimumDays": 20, "soberDays": 14})
	two := boss.add("phaseRule", "", vals{"name": "Two", "position": 2})
	boss.add("guide", "", vals{"kind": "sanction", "severity": "minor", "action": "Warning"})
	boss.add("guide", "", vals{"kind": "sanction", "severity": "serious", "action": "Report"})
	boss.add("guide", "", vals{"kind": "incentive", "action": "Praise"})
	m, _ := u.supervise("Casey Example", "treatmentCourt")
	code, out := u.create("phase", id(m), vals{"phase": id(two), "startedOn": "2027-01-10"})
	e.refused("skips a phase", code, out, 422, "phaseNotReady", "overrideReason")
	u.add("phase", id(m), vals{"phase": id(one), "startedOn": "2027-01-10"})
	test := u.add("drugTest", id(m), vals{"collectedOn": "2027-01-25", "result": "positive", "substances": "THC"})
	code, out = u.create("phase", id(m), vals{"phase": id(two), "startedOn": "2027-02-01"})
	e.refused("not sober long enough", code, out, 422, "phaseNotReady", "overrideReason")
	if p := u.get("/matters/" + id(m))["standing"].(vals)["phase"].(vals); num(p["needSoberDays"]) != "7" || num(p["needDays"]) != "0" || p["next"] != "Two" {
		t.Errorf("standing %v", p)
	}
	code, out = u.create("phase", id(m), vals{"phase": id(two), "startedOn": "2027-02-01", "overrideReason": "Team agreed"})
	e.refused("a case manager overrides", code, out, 403, "notYourRole", "")
	u.set("drugTest", test, vals{"confirmation": "notConfirmed"})
	u.add("phase", id(m), vals{"phase": id(two), "startedOn": "2027-02-01"})
	if l := u.records(id(m), "phase"); len(l) != 2 || l[1]["endedOn"] != "2027-02-01" {
		t.Errorf("phases %v", l)
	}

	v := u.add("violation", id(m), vals{"kind": "technical", "occurredOn": "2027-01-28", "description": "Late"})
	s := u.get("/matters/" + id(m))["standing"].(vals)["suggestions"].([]any)
	if len(s) != 1 || fmt.Sprint(s[0].(vals)["actions"]) != "[Warning]" {
		t.Errorf("suggestions %v", s)
	}
	code, out = u.create("response", id(m), vals{"kind": "sanction", "behavior": "Late", "action": "Jail", "givenOn": "2027-02-01", "jailDays": 2})
	e.refused("an officer jails", code, out, 422, "jailNeedsCourt", "jailDays")
	u.add("response", id(m), vals{"kind": "sanction", "behavior": "Late", "action": "Warning", "givenOn": "2027-02-01", "violation": id(v)})
	for range 4 {
		u.add("response", id(m), vals{"kind": "incentive", "behavior": "On time", "action": "Praise", "givenOn": "2027-02-01"})
	}
	if v = u.reread("violation", v); v["disposition"] != "handled" {
		t.Errorf("violation %v", v["disposition"])
	}
	code, out = u.change("violation", v, vals{"disposition": "revoked"})
	e.refused("revoked on a claim", code, out, 422, "notProven", "disposition")
	if r := boss.get("/reports/responses?from=2027-01-01&to=2027-02-01")["rows"].([]any); fmt.Sprint(r) != "[[treatmentCourt 4 1 0 4.0 0]]" {
		t.Errorf("responses %v", r)
	}
	// A cleared bracelet alert ends there; a real one is a violation.
	mon := u.add("monitor", id(m), vals{"kind": "gps", "status": "active"})
	al := u.add("alert", id(m), vals{"monitor": id(mon), "happenedAt": "2027-01-31T23:00:00-08:00", "kind": "curfew"})
	u.set("alert", al, vals{"resolution": "violation"})
	if l := u.records(id(m), "violation"); len(l) != 2 {
		t.Errorf("violations after the alert: %v", l)
	}
}

func TestSupervisionMoneyAndClosing(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss, u := as(ruben), as(mina)
	m, _ := u.supervise("Casey Example", "probation")
	victim := u.add("contact", "", vals{"name": "Vera Example", "protected": true, "pseudonym": "Victim A"})
	u.add("participant", id(m), vals{"contact": id(victim), "role": "victim", "notify": true})
	hours := u.add("requirement", id(m), vals{"requirement": "Service", "kind": "communityService", "hours": 10})
	u.add("serviceHours", id(m), vals{"requirement": id(hours), "workedOn": "2027-01-20", "site": "Food bank", "hours": 4.5})
	owed := u.add("obligation", id(m), vals{"kind": "fee", "description": "Fee", "amount": 5000})
	pay := func(n int) (int, map[string]any) {
		return u.create("payment", id(m), vals{"obligation": id(owed), "paidOn": "2027-02-01", "amount": n, "method": "cash"})
	}
	code, out := pay(5001)
	e.refused("too much", code, out, 422, "tooMuch", "amount")
	_, out = pay(3000)
	p := out["record"].(vals)
	if num(p["receipt"]) != "1" {
		t.Errorf("receipt %v", p)
	}
	code, out = u.call("DELETE", "/records/payment/"+id(p), nil)
	e.refused("a payment removed", code, out, 422, "cannotRemove", "")
	code, out = u.change("payment", p, vals{"voidReason": "Wrong person"})
	e.refused("an officer voids", code, out, 403, "notYourRole", "")
	boss.set("payment", p, vals{"voidReason": "Wrong person"})
	if o := u.reread("obligation", owed); num(o["paid"]) != "0" {
		t.Errorf("paid %v after voiding", o["paid"])
	}
	pay(4000)
	owed = u.reread("obligation", owed)
	code, out = u.change("obligation", owed, vals{"waived": 1000, "waivedReason": "No income"})
	e.refused("an officer waives", code, out, 403, "notYourRole", "")
	if s := u.get("/matters/" + id(m))["standing"].(vals); num(s["owed"]) != "1000" || num(s["hours"].([]any)[0].(vals)["done"]) != "4.5" {
		t.Errorf("standing %v", s)
	}

	warrant := u.add("warrant", id(m), vals{"kind": "bench", "requestedOn": "2027-01-30", "reason": "Absconded", "status": "active"})
	closing := func(outcome, problem string) {
		t.Helper()
		cur := u.get("/matters/" + id(m))["matter"].(vals)
		code, out := u.change("matter", cur, vals{"status": "closed", "outcome": outcome})
		if problem == "" {
			if code != 200 || out["record"].(vals)["closedOn"] != "2027-02-01" {
				t.Errorf("close: %d %v", code, out)
			}
			return
		}
		e.refused("close "+outcome, code, out, 422, problem, "outcome")
	}
	closing("unsuccessful", "activeWarrant")
	u.set("warrant", warrant, vals{"status": "recalled"})
	closing("successful", "openRequirement")
	u.set("requirement", hours, vals{"status": "met"})
	closing("successful", "stillOwed")
	boss.set("obligation", owed, vals{"waived": 1000, "waivedReason": "No income"})
	closing("successful", "")
	var told bool
	for _, k := range u.records(id(m), "task") {
		title := k["title"].(string)
		if strings.Contains(title, "Vera") {
			t.Errorf("a protected person's name in a task: %s", title)
		}
		told = told || strings.Contains(title, "Victim A")
	}
	if !told {
		t.Error("nobody was asked to tell the victim")
	}
	if r := boss.get("/reports/success?from=2027-01-01&to=2027-02-01")["rows"].([]any); fmt.Sprint(r) != "[[probation 1 1 100 0 31]]" {
		t.Errorf("success %v", r)
	}
	// A closed case opens again.
	cur := u.get("/matters/" + id(m))["matter"].(vals)
	if r := u.set("matter", cur, vals{"status": "open"}); r["closedOn"] != nil || r["outcome"] != nil {
		t.Errorf("reopened %v", r)
	}
}

func TestSupervisionReportsAndAssignment(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss := as(odette)
	boss.add("member", "", vals{"userId": dana, "displayName": "Second officer", "role": "officer"})
	who := map[string]int{}
	for i := range 4 {
		m, _ := boss.supervise(fmt.Sprintf("Person %d", i), "pretrial")
		code, out := boss.call("POST", "/matters/"+id(m)+"/assign", vals{"requestId": uuid.NewString(), "role": "officer"})
		if code != 200 {
			t.Fatalf("assign: %d %v", code, out)
		}
		who[out["member"].(string)]++
		if out["role"] != "lead" {
			t.Errorf("assigned as %v", out["role"])
		}
		inv := boss.add("investigation", id(m), vals{"kind": "pretrialReport", "requestedOn": "2027-01-10", "dueOn": "2027-01-12"})
		code, out = boss.change("investigation", inv, vals{"status": "submitted"})
		e.refused("a report with no advice", code, out, 422, "required", "recommendation")
		boss.set("investigation", inv, vals{"status": "decided", "recommendation": "release", "decision": map[bool]string{true: "detain", false: "release"}[i == 0], "submittedOn": "2027-01-11"})
		if i == 1 {
			boss.add("violation", id(m), vals{"kind": "failureToAppear", "occurredOn": "2027-01-20", "description": "Missed court", "status": "substantiated", "disposition": "reported"})
		}
		boss.set("matter", boss.get("/matters/" + id(m))["matter"].(vals), vals{"status": "closed", "outcome": "successful"})
	}
	if who[mina] != 2 || who[dana] != 2 {
		t.Errorf("assigned %v", who)
	}
	rows := func(name string) string {
		t.Helper()
		return fmt.Sprint(boss.get("/reports/" + name + "?from=2027-01-01&to=2027-02-01")["rows"])
	}
	if r := rows("pretrial"); r != "[[4 3 75 4 100 3 75 31]]" {
		t.Errorf("pretrial %s", r)
	}
	if r := rows("investigations"); r != "[[pretrialReport 4 4 4 4 3 75]]" {
		t.Errorf("investigations %s", r)
	}
	// Every report runs, on screen and as a spreadsheet.
	for _, r := range boss.get("/reports")["reports"].([]any) {
		n := r.(vals)["name"].(string)
		rows(n)
		if code, raw, _ := boss.send("GET", "/reports/"+n+"?format=csv", "", nil); code != 200 || len(raw) == 0 {
			t.Errorf("%s as a spreadsheet: %d", n, code)
		}
	}
}

// A supervised person sees their own case, and only what is meant for them.
func TestSupervisionOwnPage(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	u := as(mina)
	m, _ := u.supervise("Casey Example", "probation")
	other, _ := u.supervise("Someone Else", "probation")
	u.add("requirement", id(m), vals{"requirement": "Report monthly", "kind": "reporting"})
	u.add("event", id(m), vals{"title": "Office", "kind": "appointment", "startsAt": "2027-02-03T10:00:00-08:00", "shared": true})
	u.add("event", id(m), vals{"title": "Search planned", "kind": "visit", "startsAt": "2027-02-04T10:00:00-08:00"})
	u.add("violation", id(m), vals{"kind": "technical", "occurredOn": "2027-01-10", "description": "Private worry"})
	code, out := u.create("clientAccess", id(m), vals{"userId": uuid.NewString()})
	e.refused("no such account", code, out, 422, "noAccount", "userId")

	client := &officeUser{e, u.office, casey}
	own := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		return client.call(method, "~/supervision"+path, body)
	}
	if _, out := own("GET", "", nil); len(out["supervision"].([]any)) != 0 {
		t.Errorf("before access: %v", out)
	}
	access := u.add("clientAccess", id(m), vals{"userId": casey})
	_, out = own("GET", "", nil)
	if l := out["supervision"].([]any); len(l) != 1 || l[0].(vals)["caseId"] != id(m) || l[0].(vals)["agency"] != "Agency" {
		t.Fatalf("own cases: %v", out)
	}
	path := "/" + u.office + "/" + id(m)
	code, out = own("GET", path, nil)
	all := fmt.Sprint(out)
	if code != 200 || !strings.Contains(all, "Report monthly") || !strings.Contains(all, "Office") || strings.Contains(all, "Search planned") || strings.Contains(all, "Private worry") {
		t.Errorf("own page: %d %s", code, all)
	}
	if code, _ := own("GET", "/"+u.office+"/"+id(other), nil); code != 404 {
		t.Errorf("someone else's page: %d", code)
	}
	if code, _ := client.call("GET", "/matters", nil); code != 404 {
		t.Errorf("the agency's cases: %d", code)
	}
	code, out = own("POST", path+"/check-in", vals{"requestId": "c1", "moved": true})
	e.refused("moved, not where", code, out, 422, "required", "message")
	for range 2 {
		if code, out = own("POST", path+"/check-in", vals{"requestId": "c1", "moved": true, "message": "New address"}); code != 200 {
			t.Fatalf("check in: %d %v", code, out)
		}
	}
	v := u.records(id(m), "visit")
	if len(v) != 1 || v[0]["kind"] != "electronic" || v[0]["checkIn"].(vals)["moved"] != true {
		t.Errorf("the check-in: %v", v)
	}
	if k := u.records(id(m), "task"); len(k) != 1 || k[0]["assignee"] != mina {
		t.Errorf("the officer's task: %v", k)
	}
	u.set("clientAccess", access, vals{"active": false})
	if code, _ := own("GET", path, nil); code != 404 {
		t.Errorf("after access ended: %d", code)
	}
}

// Everything an agency keeps goes with it to a database of its own.
func TestSupervisionMoves(t *testing.T) {
	e := newOfficeEnv(t)
	srv := office.New(e.cfg)
	if err := srv.SeedDev(e.wp.ctx); err != nil {
		t.Fatal(err)
	}
	boss := &officeUser{e, "", odette}
	_, out := boss.call("GET", "~/offices", nil)
	boss.office = out["offices"].([]any)[0].(vals)["officeId"].(string)
	matters := boss.get("/matters")["matters"].([]any)
	if len(matters) != 3 {
		t.Fatalf("%d sample cases", len(matters))
	}
	before := map[string]string{}
	for _, m := range matters {
		before[id(m.(vals))] = fmt.Sprint(boss.get("/matters/" + id(m.(vals))))
	}
	to, files := officeDB(t, e.wp.ctx, "agency"), t.TempDir()
	own := func(id string) objstore.Store { return objstore.Dir{Root: files + "/" + id} }
	if _, err := office.Move(e.wp.ctx, e.db, to, e.kept(boss.office), own(boss.office), uuid.MustParse(boss.office)); err != nil {
		t.Fatal(err)
	}
	if err := office.Delete(e.wp.ctx, e.db, uuid.MustParse(boss.office)); err != nil {
		t.Error(err)
	}
	cfg := e.cfg
	cfg.Offices, cfg.Files = to, own
	e.hs.Config.Handler = sweepAll(t, office.New(cfg))
	for m, was := range before {
		// Opening a case outside one's team is logged, so only that may differ.
		if now := fmt.Sprint(boss.get("/matters/" + m)); now != was {
			t.Errorf("a case changed on the way:\n%s\n%s", was, now)
		}
	}
}
