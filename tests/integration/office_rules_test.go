package integration

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// try is a record an office refuses, or accepts when problem is "".
type try struct {
	name, kind     string
	values         vals
	problem, field string
}

func (e *officeEnv) try(u *officeUser, matter string, tries []try) {
	e.t.Helper()
	for _, c := range tries {
		code, out := u.create(c.kind, matter, c.values)
		if c.problem == "" {
			if code != 200 {
				e.t.Errorf("%s %s: %d %v", c.kind, c.name, code, out)
			}
			continue
		}
		e.refused(c.kind+" "+c.name, code, out, 422, c.problem, c.field)
	}
}

const enye = "ñ"

// Each field type refuses what it cannot be, at its exact limits, and a
// law office's rules each say what is wrong and with which field.
func TestOfficeRules(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Reglas", marcusO, "attorney", priya, "paralegal", tomas)
	boss, clerk := as(marcusO), as(tomas)
	m := boss.matter("El pueblo v. Ñandú")
	mid := id(m)
	other := boss.matter("Otro asunto")
	person := boss.add("contact", "", vals{"name": "Zoë Ficticia"})
	long := strings.Repeat(enye, 501)
	event := func(over vals) vals {
		v := vals{"title": "Audiencia", "kind": "hearing", "startsAt": "2027-03-01T09:00:00-08:00"}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	charge := func(over vals) vals {
		v := vals{"statute": "§ 484(a)", "description": "Hurto", "level": "misdemeanor"}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	e.try(boss, mid, []try{
		{"title of 500 characters", "event", event(vals{"title": long[2:]}), "", ""},
		{"title of 501", "event", event(vals{"title": long}), "tooLong", "title"},
		{"title on two lines", "event", event(vals{"title": "a\r\nb"}), "invalid", "title"},
		{"title that is a number", "event", event(vals{"title": 7}), "invalid", "title"},
		{"kind in capitals", "event", event(vals{"kind": "HEARING"}), "invalid", "kind"},
		{"start without a zone", "event", event(vals{"startsAt": "2027-03-01T09:00:00"}), "invalid", "startsAt"},
		{"attendee outside the office", "event", event(vals{"attendee": naomi}), "invalid", "attendee"},
		{"attendee who is a word", "event", event(vals{"attendee": "yo"}), "invalid", "attendee"},
		{"count of minus one", "charge", charge(vals{"countNumber": -1}), "invalid", "countNumber"},
		{"count over the database's", "charge", charge(vals{"countNumber": "2147483648"}), "invalid", "countNumber"},
		{"lead in words", "charge", charge(vals{"lead": "sí"}), "invalid", "lead"},
		{"on February 29", "charge", charge(vals{"incidentOn": "2027-02-29"}), "invalid", "incidentOn"},
		{"in 1849", "charge", charge(vals{"incidentOn": "1849-12-31"}), "invalid", "incidentOn"},
		{"declined, unexplained", "charge", charge(vals{"decision": "declined"}), "required", "decisionReason"},
		{"to itself", "related", vals{"otherMatter": mid, "relation": "other"}, "invalid", "otherMatter"},
		{"to another", "related", vals{"otherMatter": id(other), "relation": "other"}, "", ""},
		{"on the team", "assignment", vals{"member": priya, "role": "second", "fromOn": "2027-01-01"}, "", ""},
		{"on the team twice", "assignment", vals{"member": priya, "role": "lead", "fromOn": "2027-01-01"}, "alreadyOnTeam", "member"},
		{"with no date at all", "deadline", vals{"title": "x", "kind": "motion"}, "required", "dueOn"},
		{"past every calendar", "deadline", vals{"title": "x", "kind": "motion", "triggerOn": "2199-12-01", "period": 30, "periodUnit": "courtDays"}, "dateNotComputed", "dueOn"},
		{"approved at once", "expense", vals{"category": "expert", "payee": "x", "amount": 100, "incurredOn": "2027-01-01", "approval": "approved"}, "askFirst", "approval"},
		{"paid at once", "expense", vals{"category": "expert", "payee": "x", "amount": 100, "incurredOn": "2027-01-01", "paidOn": "2027-01-02"}, "notApproved", "paidOn"},
		{"destroyed at once", "evidence", vals{"tag": "ñ-1", "description": "x", "kind": "physical", "status": "destroyed"}, "notApproved", "status"},
		{"withheld, unexplained", "document", vals{"title": "x", "kind": "memo", "discoverable": "no"}, "required", "withheldReason"},
		{"served on no day", "paper", vals{"title": "x", "kind": "subpoena", "contact": id(person), "status": "served"}, "required", "servedOn"},
		{"tomorrow", "time", vals{"member": marcusO, "workedOn": "2027-02-02", "minutes": 5, "category": "court"}, "future", "workedOn"},
		{"of 1,441 minutes", "time", vals{"member": marcusO, "workedOn": "2027-02-01", "minutes": 1441, "category": "court"}, "invalid", "minutes"},
		{"of no minutes", "time", vals{"member": marcusO, "workedOn": "2027-02-01", "minutes": 0, "category": "court"}, "invalid", "minutes"},
	})
	code, out := clerk.create("time", mid, vals{"member": marcusO, "workedOn": "2027-02-01", "minutes": 5, "category": "court"})
	e.refused("someone else's time", code, out, 422, "notYourTime", "member")
	code, out = clerk.create("contact", "", vals{"name": "x", "doNotRepresent": true})
	e.refused("a paralegal's bar", code, out, 403, "notYourRole", "")
	e.try(boss, "", []try{
		{"kind of a deadline for a task", "step", vals{"stage": "intake", "makes": "task", "title": "x", "kind": "limitation", "period": 1, "periodUnit": "days"}, "invalid", "kind"},
		{"weight of a thousand", "matter", vals{"title": "x", "practice": "civil", "side": "plaintiff", "weight": 1000}, "invalid", "weight"},
		{"weight in words", "matter", vals{"title": "x", "practice": "civil", "side": "plaintiff", "weight": "uno"}, "invalid", "weight"},
		{"closed without an outcome", "matter", vals{"title": "x", "practice": "civil", "side": "plaintiff", "status": "closed"}, "required", "outcome"},
		{"declined says so itself", "matter", vals{"title": "x", "practice": "civil", "side": "plaintiff", "status": "declined"}, "", ""},
	})

	// Discovery: what was produced stays as it was.
	doc := boss.add("document", mid, vals{"title": "Informe ñ", "kind": "report"})
	ev := boss.add("evidence", mid, vals{"tag": "ñ-2", "description": "Una llave", "kind": "physical"})
	held := boss.add("evidence", mid, vals{"tag": "ñ-3", "description": "Una carta", "kind": "document", "discoverable": "no"})
	prod := boss.add("production", mid, vals{"title": "Primera", "direction": "sent"})
	send := func() (int, map[string]any) {
		return boss.call("POST", "/productions/"+id(prod)+"/send", vals{"requestId": uuid.NewString(), "revision": prod["revision"]})
	}
	code, out = send()
	e.refused("to nobody", code, out, 422, "required", "contact")
	prod = boss.set("production", prod, vals{"contact": id(person)})
	code, out = send()
	e.refused("nothing", code, out, 422, "nothingToSend", "")
	code, out = boss.change("production", prod, vals{"acknowledgedOn": "2027-02-01"})
	e.refused("acknowledged before it was sent", code, out, 422, "notSent", "acknowledgedOn")
	e.try(boss, mid, []try{
		{"of nothing", "productionItem", vals{"production": id(prod)}, "oneItem", "document"},
		{"of two things", "productionItem", vals{"production": id(prod), "document": id(doc), "evidence": id(ev)}, "oneItem", "document"},
		{"withheld", "productionItem", vals{"production": id(prod), "evidence": id(held)}, "withheld", "evidence"},
		{"evidence", "productionItem", vals{"production": id(prod), "evidence": id(ev)}, "", ""},
		{"a document", "productionItem", vals{"production": id(prod), "document": id(doc)}, "", ""},
	})
	code, out = send()
	e.refused("a document with no file", code, out, 422, "noFile", "")
	code, out = boss.change("document", doc, vals{"discoverable": "no", "withheldReason": "x"})
	e.refused("withheld after it was put in", code, out, 422, "inProduction", "discoverable")
	code, out = boss.change("evidence", ev, vals{"discoverable": "no"})
	e.refused("evidence withheld after it was put in", code, out, 422, "inProduction", "discoverable")
	if code, out = boss.upload(id(doc), "informe%20%C3%B1.txt", "contenido ñ"); code != 200 {
		t.Fatal(code, out)
	}
	code, out = boss.call("POST", "/productions/"+id(prod)+"/send", vals{"requestId": uuid.NewString(), "revision": 99})
	e.refused("a stale send", code, out, 409, "changedMeanwhile", "")
	again := uuid.NewString()
	for range 2 { // the same request twice sends once
		if code, out = boss.call("POST", "/productions/"+id(prod)+"/send", vals{"requestId": again, "revision": prod["revision"]}); code != 200 {
			t.Fatal(code, out)
		}
	}
	prod = out["record"].(map[string]any)
	code, out = send()
	e.refused("again", code, out, 422, "alreadySent", "")
	code, out = boss.change("production", prod, vals{"title": "Otra"})
	e.refused("renamed after it was sent", code, out, 422, "alreadySent", "title")
	e.try(boss, mid, []try{{"late", "productionItem", vals{"production": id(prod), "evidence": id(ev)}, "alreadySent", "production"}})
	remove := func(kind string, rec map[string]any) (int, map[string]any) {
		return boss.call("DELETE", "/records/"+kind+"/"+id(rec), vals{"requestId": uuid.NewString(), "revision": rec["revision"]})
	}
	code, out = remove("production", prod)
	e.refused("a sent production removed", code, out, 422, "alreadySent", "")

	// Names searched for a conflict are searched, every one, or refused.
	search := func(names ...string) (int, map[string]any) {
		return boss.call("POST", "/conflicts", vals{"requestId": uuid.NewString(), "names": names})
	}
	code, out = search("Zoë Ficticia", long)
	e.refused("a name of 501 characters", code, out, 422, "tooLong", "names")
	code, out = search(" ", "\u00a0")
	e.refused("no names", code, out, 422, "required", "names")
	code, out = search(strings.Split(strings.Repeat("ñ,", 50)+"ñ", ",")...)
	e.refused("51 names", code, out, 422, "required", "names")
	if code, out = search("Zoë Ficticia", long[2:]); code != 200 || len(out["record"].(map[string]any)["names"].([]any)) != 2 {
		t.Errorf("a name of 500 characters: %d %v", code, out)
	}

	// Many matters at once, notes, drafts, and the calendar's span.
	for _, c := range []struct {
		name, path     string
		body           vals
		status         int
		problem, field string
	}{
		{"no matters", "/batch", vals{"values": vals{"unit": "ñ"}}, 422, "required", "matterIds"},
		{"from someone to nobody", "/batch", vals{"matterIds": []string{mid}, "from": priya}, 422, "required", "to"},
		{"from someone to themselves", "/batch", vals{"matterIds": []string{mid}, "from": priya, "to": priya}, 422, "required", "to"},
		{"nothing to do", "/batch", vals{"matterIds": []string{mid}}, 422, "nothingToChange", ""},
		{"a note on a word", "/notes", vals{"about": "matter", "rowId": "ñ", "kind": "note", "body": "x"}, 422, "invalid", "rowId"},
		{"a note on nothing known", "/notes", vals{"about": "juez", "rowId": mid, "kind": "note", "body": "x"}, 422, "invalid", "about"},
		{"an empty note", "/notes", vals{"about": "matter", "rowId": mid, "kind": "note", "body": ""}, 422, "required", "body"},
		{"a kind of note that is not one", "/notes", vals{"about": "matter", "rowId": mid, "kind": "Note", "body": "x"}, 422, "invalid", "kind"},
		{"drafts for no matter", "/generate", vals{"matterIds": []string{}}, 422, "required", "matterIds"},
		{"drafts for a role that is not one", "/generate", vals{"matterIds": []string{mid}, "role": "bufón"}, 422, "invalid", "role"},
		{"drafts of no template", "/generate", vals{"matterIds": []string{mid}, "templateId": uuid.NewString()}, 422, "invalid", "templateId"},
	} {
		c.body["requestId"] = uuid.NewString()
		code, out := boss.call("POST", c.path, c.body)
		e.refused(c.name, code, out, c.status, c.problem, c.field)
	}
	for path, field := range map[string]string{"/calendar?from=2027-02-30": "from", "/calendar?from=2027-02-02&to=2027-02-01": "to", "/calendar?to=2099-01-01": "to",
		"/reports/time?from=ayer": "from", "/reports/time?from=2027-02-02&to=2027-02-01": "to"} {
		code, out := boss.call("GET", path, nil)
		e.refused(path, code, out, 422, "invalid", field)
	}
	for path, kind := range map[string]string{"/styles.css": "text/css", "/session.js": "text/javascript", "/session.css": "text/css"} {
		res, err := http.Get(e.hs.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), kind) {
			t.Errorf("%s: %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
}

// A supervision agency's rules, each with the field it is about.
func TestSupervisionRules(t *testing.T) {
	e := newOfficeEnv(t)
	as := e.agency()
	boss, officer := as(odette), as(mina)
	m, client := boss.supervise("Ñusta Ficticia", "probation")
	mid := id(m)
	term := boss.add("term", mid, vals{"program": "probation", "startsOn": "2027-01-01", "period": 12, "periodUnit": "months"})
	service := boss.add("requirement", mid, vals{"requirement": "Servicio", "kind": "communityService", "hours": "10"})
	fee := boss.add("obligation", mid, vals{"kind": "fee", "description": "Cuota ñ", "amount": 1000})
	bad := boss.add("violation", mid, vals{"kind": "technical", "occurredOn": "2027-01-15", "description": "Faltó"})
	adjust := func(over vals) vals {
		v := vals{"term": id(term), "kind": "credit", "fromOn": "2027-01-10", "basis": "x"}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	hours := func(n any, on string) vals {
		return vals{"requirement": id(service), "workedOn": on, "site": "Biblioteca", "hours": n}
	}
	pay := func(over vals) vals {
		v := vals{"obligation": id(fee), "paidOn": "2027-02-01", "amount": 100, "method": "cash"}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	e.try(boss, mid, []try{
		{"a period of no unit", "term", vals{"program": "probation", "startsOn": "2027-01-01", "period": 12}, "required", "periodUnit"},
		{"a unit of no period", "term", vals{"program": "probation", "startsOn": "2027-01-01", "periodUnit": "days"}, "required", "period"},
		{"over before it starts", "adjustment", adjust(vals{"toOn": "2027-01-09"}), "invalid", "toOn"},
		{"of no days", "adjustment", adjust(vals{"toOn": "2027-01-10"}), "invalid", "toOn"},
		{"credit of nothing", "adjustment", adjust(nil), "required", "days"},
		{"of nine days", "adjustment", adjust(vals{"toOn": "2027-01-19"}), "", ""},
		{"reduced by five", "adjustment", adjust(vals{"kind": "reduced", "days": 5}), "", ""},
		{"tomorrow", "visit", vals{"kind": "office", "happenedAt": "2027-02-02T09:00:00-08:00"}, "future", "happenedAt"},
		{"collected tomorrow", "drugTest", vals{"collectedOn": "2027-02-02", "result": "negative"}, "future", "collectedOn"},
		{"positive for nothing", "drugTest", vals{"collectedOn": "2027-02-01", "result": "positive"}, "required", "substances"},
		{"revoked before it was signed", "consent", vals{"provider": id(client), "recipient": "court", "purpose": "x", "information": "x", "signedOn": "2027-01-10", "expiresOn": "2027-06-01", "revokedOn": "2027-01-09"}, "invalid", "revokedOn"},
		{"community service of no hours", "requirement", vals{"requirement": "x", "kind": "communityService"}, "required", "hours"},
		{"a day of 25 hours", "serviceHours", hours("24.5", "2027-02-01"), "invalid", "hours"},
		{"hours of tomorrow", "serviceHours", hours("1", "2027-02-02"), "future", "workedOn"},
		{"a violation of tomorrow", "violation", vals{"kind": "technical", "occurredOn": "2027-02-02", "description": "x"}, "future", "occurredOn"},
		{"revoked on an allegation", "violation", vals{"kind": "technical", "occurredOn": "2027-02-01", "description": "x", "disposition": "revoked"}, "notProven", "disposition"},
		{"jail by an officer", "response", vals{"kind": "sanction", "behavior": "x", "action": "x", "givenOn": "2027-02-01", "jailDays": 1}, "jailNeedsCourt", "jailDays"},
		{"a reward for a violation", "response", vals{"kind": "incentive", "behavior": "x", "action": "x", "givenOn": "2027-02-01", "violation": id(bad)}, "invalid", "violation"},
		{"a reward of tomorrow", "response", vals{"kind": "incentive", "behavior": "x", "action": "x", "givenOn": "2027-02-02"}, "future", "givenOn"},
		{"paid tomorrow", "payment", pay(vals{"paidOn": "2027-02-02"}), "future", "paidOn"},
		{"paid too much", "payment", pay(vals{"amount": 1001}), "tooMuch", "amount"},
		{"paid nothing", "payment", pay(vals{"amount": 0}), "tooMuch", "amount"},
		{"void at once", "payment", pay(vals{"voidReason": "x"}), "invalid", "voidReason"},
		{"submitted without advice", "investigation", vals{"kind": "presentence", "requestedOn": "2027-01-01", "status": "submitted"}, "required", "recommendation"},
		{"rejected, unexplained", "transfer", vals{"direction": "out", "kind": "interstate", "jurisdiction": "Ñ", "requestedOn": "2027-01-01", "status": "rejected"}, "required", "reason"},
		{"accepted", "transfer", vals{"direction": "out", "kind": "interstate", "jurisdiction": "Ñ", "requestedOn": "2027-01-01", "status": "accepted"}, "", ""},
		{"nowhere", "place", vals{"kind": "home", "fromOn": "2027-01-01"}, "required", "address"},
		{"removed", "monitor", vals{"kind": "gps", "status": "removed"}, "", ""},
	})
	for _, r := range boss.records(mid, "monitor") {
		if r["removedOn"] != "2027-02-01" {
			t.Errorf("a monitor was removed on %v", r["removedOn"])
		}
	}
	for _, r := range boss.records(mid, "transfer") {
		if r["repliedOn"] != "2027-02-01" {
			t.Errorf("a transfer was answered on %v", r["repliedOn"])
		}
	}
	code, out := officer.change("obligation", fee, vals{"waived": 500, "waivedReason": "x"})
	e.refused("waived by an officer", code, out, 403, "notYourRole", "")
	code, out = boss.change("obligation", fee, vals{"waived": 500})
	e.refused("waived, unexplained", code, out, 422, "required", "waivedReason")
	code, out = boss.change("obligation", fee, vals{"waived": 1001, "waivedReason": "x"})
	e.refused("waived too much", code, out, 422, "tooMuch", "waived")
	paid := boss.add("payment", mid, pay(nil))
	code, out = boss.change("payment", paid, vals{})
	if code == 200 {
		t.Errorf("an empty change to a payment: %v", out)
	}
	paid = boss.set("payment", paid, vals{"voidReason": "Cheque ñ devuelto"})
	code, out = boss.change("payment", paid, vals{"voidReason": "Otra vez"})
	e.refused("void twice", code, out, 422, "alreadyVoid", "")
	code, out = boss.change("matter", boss.get("/matters/" + mid)["matter"].(map[string]any), vals{"status": "closed"})
	e.refused("closed without an outcome", code, out, 422, "required", "outcome")

	// Assessments.
	tool := vals{"name": "Fictional", "questions": "Edad ñ [attitudes]: joven=2, mayor=0\nTrabajo: sí=0, no=3", "levels": "minimum: 0-2\nmaximum: 3-5"}
	e.try(boss, "", []try{
		{"a gap between the levels", "instrument", vals{"name": "x", "questions": tool["questions"], "levels": "minimum: 0-1\nmaximum: 3-5"}, "badLevels", "levels"},
		{"a score with no level", "instrument", vals{"name": "x", "questions": tool["questions"], "levels": "minimum: 0-4"}, "badLevels", "levels"},
		{"one answer", "instrument", vals{"name": "x", "questions": "Edad: joven=1", "levels": "minimum: 0-1"}, "badQuestion", "questions"},
	})
	in := boss.add("instrument", "", tool)
	assess := func(over vals) vals {
		v := vals{"instrument": id(in), "purpose": "initial", "assessedOn": "2027-02-01", "answers": []int{0, 1}}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	e.try(boss, mid, []try{
		{"tomorrow", "assessment", assess(vals{"assessedOn": "2027-02-02"}), "future", "assessedOn"},
		{"one answer short", "assessment", assess(vals{"answers": []int{0}}), "answerAll", "answers"},
		{"an answer that is not there", "assessment", assess(vals{"answers": []int{0, 2}}), "answerAll", "answers"},
		{"answers in words", "assessment", assess(vals{"answers": "sí"}), "invalid", "answers"},
		{"another level, unexplained", "assessment", assess(vals{"overrideLevel": "minimum"}), "required", "overrideReason"},
		{"approval of no other level", "assessment", assess(vals{"approval": "requested"}), "required", "overrideLevel"},
	})
	boss.set("instrument", in, vals{"active": false})
	e.try(boss, mid, []try{{"with a retired tool", "assessment", assess(nil), "invalid", "instrument"}})

	// Drawing for tests, and giving out cases.
	for _, c := range []struct {
		name, path     string
		body           vals
		problem, field string
	}{
		{"no group", "/draws", vals{"group": " \u00a0", "count": 1}, "required", "group"},
		{"nobody drawn", "/draws", vals{"group": "ñ", "count": 0}, "invalid", "count"},
		{"501 drawn", "/draws", vals{"group": "ñ", "count": 501}, "invalid", "count"},
		{"a group of nobody", "/draws", vals{"group": "ñ", "count": 1}, "nobody", "group"},
		{"a case to a supervisor", "/matters/" + mid + "/assign", vals{"role": "supervisor"}, "invalid", "role"},
	} {
		c.body["requestId"] = uuid.NewString()
		code, out := boss.call("POST", c.path, c.body)
		e.refused(c.name, code, out, 422, c.problem, c.field)
	}
}
