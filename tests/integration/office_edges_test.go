package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func (u *officeUser) remove(kind string, rec map[string]any) (int, map[string]any) {
	u.e.t.Helper()
	return u.call("DELETE", "/records/"+kind+"/"+id(rec), nil)
}

// What a request to an office cannot be: too large, about nothing, by the
// wrong road, or twice under one name.
func TestOfficeRequests(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Bordes ñ", marcusO, "attorney", priya, "investigator", dana, "staff", tomas)
	boss, sleuth, staff := as(marcusO), as(dana), as(tomas)
	m := boss.matter("El pueblo v. 王小明")
	person := boss.add("contact", "", vals{"name": "Zoë Ficticia"})
	b := func(more vals) vals {
		v := vals{"requestId": uuid.NewString(), "values": vals{"name": "ñ"}}
		for k, x := range more {
			v[k] = x
		}
		return v
	}
	for name, c := range map[string]struct {
		method, path string
		body         any
		want         int
		problem      string
		field        string
	}{
		"an office that is a word":        {"GET", "~/offices/ñ/matters", nil, 404, "notFound", ""},
		"matters as a plain list":         {"GET", "/records/matter", nil, 404, "notFound", ""},
		"contacts as a plain list":        {"GET", "/records/contact", nil, 404, "notFound", ""},
		"tasks as a plain list":           {"GET", "/records/task", nil, 404, "notFound", ""},
		"a kind nobody has":               {"GET", "/records/%C3%B1", nil, 404, "notFound", ""},
		"a conflict made by hand":         {"POST", "/records/conflict", b(nil), 404, "notFound", ""},
		"a contact in a matter":           {"POST", "/records/contact", b(vals{"matterId": id(m)}), 400, "badRequest", "matterId"},
		"no values":                       {"POST", "/records/contact", vals{"requestId": "x"}, 422, "required", "name"},
		"no request":                      {"POST", "/records/contact", b(vals{"requestId": ""}), 400, "badRequest", "requestId"},
		"a request of 101":                {"POST", "/records/contact", b(vals{"requestId": strings.Repeat("x", 101)}), 400, "badRequest", "requestId"},
		"a field nobody knows":            {"POST", "/records/contact", b(vals{"ñ": 1}), 400, "badRequest", ""},
		"a megabyte and more":             {"POST", "/records/contact", b(vals{"values": vals{"name": strings.Repeat("ñ", 1<<19)}}), 413, "tooLarge", ""},
		"nothing about it":                {"POST", "/notes", vals{"requestId": "x", "about": "ñ", "rowId": id(m), "kind": "note", "body": "x"}, 422, "invalid", "about"},
		"about a word":                    {"POST", "/notes", vals{"requestId": "x", "about": "matter", "rowId": "ñ", "kind": "note", "body": "x"}, 422, "invalid", "rowId"},
		"another's note":                  {"DELETE", "/notes/" + uuid.NewString(), nil, 404, "notFound", ""},
		"a report of an agency":           {"GET", "/reports/phases", nil, 404, "notFound", ""},
		"a draw in a law office":          {"POST", "/draws", vals{"requestId": "x", "group": "a", "count": 1}, 404, "notFound", ""},
		"an assignment by weight, in law": {"POST", "/matters/" + id(m) + "/assign", vals{"requestId": "x", "role": "officer"}, 404, "notFound", ""},
		"a template that is a word":       {"POST", "/generate", vals{"requestId": "x", "templateId": "ñ", "matterIds": []string{id(m)}}, 422, "invalid", "templateId"},
	} {
		code, out := boss.call(c.method, c.path, c.body)
		e.refused(name, code, out, c.want, c.problem, c.field)
	}

	// Notes: one's own can be taken back, one about a person too.
	for i, n := range []vals{
		{"about": "matter", "rowId": id(m), "kind": "note", "body": "¿Quién llamó?"},
		{"about": "matter", "rowId": id(m), "kind": "private", "body": "只有我"},
		{"about": "matter", "rowId": id(m), "kind": "bookmark", "body": "never kept"},
		{"about": "contact", "rowId": id(person), "kind": "call", "body": "x"},
	} {
		n["requestId"] = fmt.Sprint("note-", i)
		code, out := boss.call("POST", "/notes", n)
		if code != 200 {
			t.Fatalf("a note: %d %v", code, out)
		}
		note := out["noteId"].(string)
		if code, _ := staff.call("DELETE", "/notes/"+note, nil); code != 404 {
			t.Errorf("another person removed %v: %d", n, code)
		}
		if code, out := boss.call("DELETE", "/notes/"+note, nil); code != 200 || out["removed"] != note {
			t.Errorf("removing %v: %d %v", n, code, out)
		}
	}
	activity, _ := json.Marshal(boss.get("/matters/" + id(m) + "/activity"))
	if s := string(activity); strings.Contains(s, "private") || strings.Contains(s, "bookmark") {
		t.Errorf("the matter's activity tells of private notes: %s", s)
	}

	// Files.
	doc := boss.add("document", id(m), vals{"title": "Foto ñ", "kind": "photo"})
	put := func(u *officeUser, media string, body string) (int, map[string]any) {
		code, raw, _ := u.send("PUT", "/documents/"+id(doc)+"/file?name=ñ.txt&requestId="+uuid.NewString(), media, strings.NewReader(body))
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return code, out
	}
	if code, out := put(boss, ";;ñ", "uno"); code != 200 {
		t.Fatalf("a file of no known type: %d %v", code, out)
	}
	if _, _, h := boss.send("GET", "/documents/"+id(doc)+"/file", "", nil); !strings.HasPrefix(h.Get("Content-Type"), "application/octet-stream") {
		t.Errorf("it is sent as %q", h.Get("Content-Type"))
	}
	put(boss, "text/plain", "dos")
	for v, want := range map[string]string{"": "dos", "1": "uno", "2": "dos", "+1": "uno"} {
		if code, raw, _ := boss.send("GET", "/documents/"+id(doc)+"/file?version="+strings.ReplaceAll(v, "+", "%2B"), "", nil); code != 200 || string(raw) != want {
			t.Errorf("version %q: %d %q", v, code, raw)
		}
	}
	for _, v := range []string{"3", "0", "-1", "ñ", "1.0", "99999999999", "0x1", "%EF%BC%91"} { // the last is a full-width 1
		if code, raw, _ := boss.send("GET", "/documents/"+id(doc)+"/file?version="+v, "", nil); code != 404 {
			t.Errorf("version %q: %d %q", v, code, raw)
		}
	}
	if code, out := put(boss, "text/plain", ""); code != 422 || out["error"] != "emptyFile" {
		t.Errorf("an empty file: %d %v", code, out)
	}

	// A protected person's papers are for those who work with them, and a
	// draft calls the person by a pseudonym.
	hidden := boss.add("contact", "", vals{"name": "Nombre Verdadero", "protected": true})
	boss.add("participant", id(m), vals{"contact": id(hidden), "role": "victim"})
	doc = boss.add("document", id(m), vals{"title": "Declaración", "kind": "statement", "protected": true})
	put(boss, "text/plain", "x")
	code, out := sleuth.call("GET", "/documents/"+id(doc)+"/file", nil)
	e.refused("a protected paper", code, out, 403, "notYourRole", "")
	code, out = sleuth.call("POST", "/notes", vals{"requestId": "x", "about": "contact", "rowId": id(hidden), "kind": "note", "body": "x"})
	e.refused("a note on a masked person", code, out, 403, "notYourRole", "")
	letter := boss.add("template", "", vals{"name": "Aviso", "kind": "correspondence", "body": "Víctima: {{people.victim}}."})
	make := func(u *officeUser, more vals) (int, map[string]any) {
		v := vals{"requestId": uuid.NewString(), "templateId": id(letter), "matterIds": []string{id(m)}}
		for k, x := range more {
			v[k] = x
		}
		return u.call("POST", "/generate", v)
	}
	if code, out := make(boss, nil); code != 200 {
		t.Fatalf("a draft: %d %v", code, out)
	}
	found := false
	for _, d := range boss.records(id(m), "document") {
		if strings.HasPrefix(d["title"].(string), "Aviso") {
			_, raw, _ := boss.send("GET", "/documents/"+id(d)+"/file", "", nil)
			found = true
			if s := unzipped(t, raw); strings.Contains(s, "Verdadero") || !strings.Contains(s, "Víctima: Protected person.") {
				t.Errorf("the draft says %q", s)
			}
		}
	}
	if !found {
		t.Error("no draft was filed")
	}
	code, out = make(sleuth, vals{"role": "victim"})
	e.refused("a letter to someone masked", code, out, 403, "notYourRole", "")
	code, out = make(boss, vals{"contactIds": []string{id(person)}})
	e.refused("a letter to someone not in the matter", code, out, 422, "invalid", "contactIds")
	code, out = make(boss, vals{"role": "judge"})
	e.refused("a letter to nobody", code, out, 422, "nobody", "role")
}

// What a record rests on cannot be taken away, and what was decided stays
// decided.
func TestOfficeRemovals(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Archivo", marcusO, "attorney", priya, "paralegal", tomas)
	boss, clerk := as(marcusO), as(tomas)
	m := boss.matter("El pueblo v. Ñandú")
	mid := id(m)

	person := boss.add("contact", "", vals{"name": "Zoë Ficticia"})
	boss.add("participant", mid, vals{"contact": id(person), "role": "witness"})
	field := boss.add("statisticField", "", vals{"name": "Idioma", "answers": "Español, Náhuatl"})
	boss.add("statistic", mid, vals{"field": id(field), "value": "Náhuatl"})
	final := boss.add("document", mid, vals{"title": "Orden ñ", "kind": "order"})
	final = boss.set("document", final, vals{"status": "final"})
	paid := boss.add("expense", mid, vals{"category": "travel", "payee": "Compañía", "amount": 100, "incurredOn": "2027-01-10"})
	paid = as(priya).set("expense", paid, vals{"approval": "approved"})
	hours := boss.add("time", mid, vals{"member": marcusO, "workedOn": "2027-01-10", "minutes": 6, "category": "court"})
	for _, c := range []struct {
		name, kind string
		u          *officeUser
		rec        map[string]any
		problem    string
	}{
		{"a person in a matter", "contact", boss, person, "inUse"},
		{"a question that was answered", "statisticField", boss, field, "inUse"},
		{"a final paper", "document", boss, final, "finalLocked"},
		{"an approved expense", "expense", boss, paid, "alreadyApproved"},
		{"another person's hours", "time", clerk, hours, "notYourTime"},
	} {
		code, out := c.u.remove(c.kind, c.rec)
		e.refused(c.name, code, out, 422, c.problem, "")
	}
	if code, out := boss.remove("time", hours); code != 200 {
		t.Errorf("one's own hours: %d %v", code, out)
	}
	code, out := boss.change("document", final, vals{"title": "Otra"})
	e.refused("a final paper's title", code, out, 422, "finalLocked", "")
	code, out = clerk.change("document", final, vals{"status": "draft"})
	e.refused("reopening it, by a paralegal", code, out, 403, "notYourRole", "")
	boss.set("document", final, vals{"status": "draft"})

	task := boss.add("task", mid, vals{"title": "Llamar"})
	if task = boss.set("task", task, vals{"status": "done"}); task["doneAt"] == nil {
		t.Errorf("a done task: %v", task)
	}
	if task = boss.set("task", task, vals{"status": "open"}); task["doneAt"] != nil {
		t.Errorf("an open task was done: %v", task)
	}
	if p := boss.add("production", mid, vals{"title": "Recibido", "direction": "received"}); p["status"] != "received" {
		t.Errorf("what was received is %v", p["status"])
	}

	// A person the office must not represent.
	barred := boss.add("contact", "", vals{"name": "Åse Ficticia", "doNotRepresent": true})
	code, out = clerk.create("participant", mid, vals{"contact": id(barred), "role": "client"})
	e.refused("a barred client, by a paralegal", code, out, 422, "doNotRepresent", "contact")
	if p := boss.add("participant", mid, vals{"contact": id(barred), "role": "client"}); !strings.Contains(fmt.Sprint(p["notices"]), "doNotRepresent") {
		t.Errorf("a barred client, by a lawyer: %v", p)
	}

	// A step too far ahead for the court's calendar is a task to do by hand.
	boss.add("step", "", vals{"stage": "trial", "makes": "deadline", "title": "Algún día ñ", "kind": "response", "period": 9000, "periodUnit": "courtDays"})
	m = boss.get("/matters/" + mid)["matter"].(map[string]any)
	code, out = boss.change("matter", m, vals{"stage": "trial"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["notices"]), "dateNotComputed") {
		t.Errorf("a stage with a distant step: %d %v", code, out)
	}
	if l := boss.records(mid, "deadline"); len(l) != 0 {
		t.Errorf("a deadline nobody computed: %v", l)
	}
	found := false
	for _, k := range boss.records(mid, "task") {
		found = found || k["title"] == "Algún día ñ" && k["priority"] == "high" && k["dueOn"] == nil
	}
	if !found {
		t.Error("no task to set the date by hand")
	}
}

// The rest of an agency's rules: overrides, phases, chance, and the page of
// the person supervised.
func TestAgencyEdges(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss, officer, staff := as(odette), as(mina), as(elena)
	m, client := boss.supervise("Ñusta Ficticia", "probation")
	mid := id(m)

	if again := boss.add("matter", "", vals{"title": "Otra vez", "client": id(client), "practice": "probation", "openedOn": "2027-01-01"}); !strings.Contains(fmt.Sprint(again["notices"]), "alsoSupervised") {
		t.Errorf("a person supervised twice: %v", again["notices"])
	}
	code, out := boss.create("term", mid, vals{"program": "probation", "startsOn": "2027-01-01", "period": 9000, "periodUnit": "years"})
	e.refused("a term longer than time", code, out, 422, "dateNotComputed", "startsOn")

	term := boss.add("term", mid, vals{"program": "probation", "startsOn": "2027-01-01", "period": 7972, "periodUnit": "years"})
	code, out = boss.create("adjustment", mid, vals{"term": id(term), "kind": "extended", "fromOn": "2027-01-10", "days": 365, "basis": "ñ"})
	e.refused("extended past the year 9999", code, out, 422, "dateNotComputed", "startsOn")

	tool := boss.add("instrument", "", vals{"name": "Riesgo ñ", "questions": "¿Trabaja?: sí=0, no=2", "levels": "minimum: 0-1\nmaximum: 2-2"})
	a := boss.add("assessment", mid, vals{"instrument": id(tool), "purpose": "initial", "assessedOn": "2027-01-20", "answers": []int{0}})
	a = officer.set("assessment", a, vals{"overrideLevel": "maximum", "overrideReason": "Peligro 危険"})
	if a["approval"] != "requested" {
		t.Errorf("an override by an officer is %v", a["approval"])
	}
	if a = officer.set("assessment", a, vals{"overrideLevel": nil}); a["approval"] != "none" {
		t.Errorf("an override taken back is %v", a["approval"])
	}
	a = officer.set("assessment", a, vals{"overrideLevel": "maximum", "overrideReason": "x"})
	a = boss.set("assessment", a, vals{"approval": "approved"})
	code, out = boss.change("assessment", a, vals{"overrideLevel": "medium"})
	e.refused("another override after approval", code, out, 422, "alreadyApproved", "overrideLevel")
	code, out = officer.remove("assessment", a)
	e.refused("an assessment removed by an officer", code, out, 403, "notYourRole", "")

	one := boss.add("phaseRule", "", vals{"name": "Uno", "position": 1})
	two := boss.add("phaseRule", "", vals{"name": "Dos", "position": 2})
	first := boss.add("phase", mid, vals{"phase": id(one), "startedOn": "2027-01-05"})
	code, out = boss.create("phase", mid, vals{"phase": id(two), "startedOn": "2027-02-02"})
	e.refused("a phase of tomorrow", code, out, 422, "future", "startedOn")
	code, out = boss.create("phase", mid, vals{"phase": id(two), "startedOn": "2027-01-04"})
	e.refused("a phase before the last", code, out, 422, "invalid", "startedOn")
	second := boss.add("phase", mid, vals{"phase": id(two), "startedOn": "2027-01-20"})
	if p := boss.reread("phase", first); p["endedOn"] != "2027-01-20" {
		t.Errorf("the first phase ended on %v", p["endedOn"])
	}
	if code, out := boss.remove("phase", second); code != 200 {
		t.Fatalf("removing a phase: %d %v", code, out)
	}
	if p := boss.reread("phase", first); p["endedOn"] != nil {
		t.Errorf("the first phase did not go on: %v", p)
	}
	code, out = boss.remove("phaseRule", one)
	e.refused("a phase someone is in", code, out, 422, "inUse", "")

	draw := func(u *officeUser, group string, n any) (int, map[string]any) {
		return u.call("POST", "/draws", vals{"requestId": uuid.NewString(), "group": group, "count": n})
	}
	for _, c := range []struct {
		group string
		n     any
		want  string
		field string
	}{{"  \u00a0", 1, "required", "group"}, {"azúl", 0, "invalid", "count"}, {"azúl", 501, "invalid", "count"}, {"azúl", 1, "nobody", "group"}} {
		code, out := draw(boss, c.group, c.n)
		e.refused(fmt.Sprintf("a draw of %v from %q", c.n, c.group), code, out, 422, c.want, c.field)
	}
	code, out = draw(staff, "x", 1)
	e.refused("a draw by the office staff", code, out, 403, "notYourRole", "")

	assign := func(u *officeUser, matter, role string) (int, map[string]any) {
		return u.call("POST", "/matters/"+matter+"/assign", vals{"requestId": uuid.NewString(), "role": role})
	}
	code, out = assign(staff, mid, "officer")
	e.refused("assigning, by the office staff", code, out, 403, "notYourRole", "")
	code, out = assign(boss, "ñ", "officer")
	e.refused("assigning nothing", code, out, 404, "notFound", "")
	code, out = assign(boss, mid, "Officer")
	e.refused("a role in capitals", code, out, 422, "invalid", "role")
	fresh, _ := boss.supervise("王小明", "probation")
	var roles []string
	for _, want := range []string{"officer", "caseManager"} {
		code, out := assign(boss, id(fresh), want)
		if code != 200 {
			t.Fatalf("assigning: %d %v", code, out)
		}
		roles = append(roles, fmt.Sprint(out["role"]))
	}
	if roles[1] != "second" {
		t.Errorf("the second person on a case leads it: %v", roles)
	}
	code, out = assign(boss, id(fresh), "officer")
	e.refused("nobody is left", code, out, 422, "nobody", "role")

	// The person's own page.
	boss.add("clientAccess", mid, vals{"userId": casey})
	self := &officeUser{e, boss.office, casey}
	at := "~/supervision/" + boss.office + "/" + mid
	for _, path := range []string{"~/supervision/ñ/" + mid, "~/supervision/" + boss.office + "/ñ", "~/supervision/" + mid + "/" + boss.office} {
		if code, _ := self.call("GET", path, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	say := func(message string) (int, map[string]any) {
		return self.call("POST", at+"/check-in", vals{"requestId": uuid.NewString(), "needsHelp": true, "message": message})
	}
	if code, out := say(strings.Repeat("王", 2000)); code != 200 {
		t.Errorf("a message of 2,000 characters: %d %v", code, out)
	}
	code, out = say(strings.Repeat("ñ", 2001))
	e.refused("a message of 2,001", code, out, 422, "tooLong", "message")
	code, out = say(" \t\u00a0\n")
	e.refused("help with nothing", code, out, 422, "required", "message")
	m = boss.get("/matters/" + mid)["matter"].(map[string]any)
	boss.set("matter", m, vals{"status": "closed", "outcome": "successful", "closedOn": "2027-02-01"})
	code, out = say("ñ")
	e.refused("a check-in after the case", code, out, 422, "caseClosed", "")
}
