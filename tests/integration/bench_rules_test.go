package integration

import (
	"strings"
	"testing"
	"time"
)

// The bench says what is wrong with a paper, and which part of it.
func TestBenchRules(t *testing.T) {
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	wp.apiNow = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.proc.Now = wp.apiNow
	addOutsider(t, wp)
	base := startAPI(t, wp)
	caseID, _ := accessCase(t, wp, wp.client(t, base, samuel), wp.client(t, base, rosaU), wp.client(t, base, configManager))
	wp.waitReplica(t, "")
	as := func(user string) *benchUser { return &benchUser{apiClient: wp.client(t, base, user), judge: celia} }
	judge, reader := as(celia), as(danielU)
	block := func(over vals) vals {
		v := vals{"title": "Cámara ñ", "startsOn": "2027-02-01", "startTime": "09:00", "endTime": "10:00"}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	draft := func(over vals) vals {
		p, _ := wp.lib.Packet(signing)
		f := wp.lib.Forms[p.Forms[0].Form]
		v := vals{"caseId": caseID, "packet": signing, "title": "Orden ñ", "lang": "en", "forms": []any{vals{"code": f.Code, "edition": f.Edition, "values": vals{}}}}
		for k, x := range over {
			v[k] = x
		}
		return v
	}
	long := strings.Repeat("ñ", 301)
	for _, c := range []struct {
		name, kind     string
		values         vals
		problem, field string
	}{
		{"decided before it was taken", "advisement", vals{"caseId": caseID, "matter": "Moción", "takenOn": "2027-01-10", "decidedOn": "2027-01-09"}, "beforeStart", "decidedOn"},
		{"taken tomorrow", "advisement", vals{"caseId": caseID, "matter": "Moción", "takenOn": "2027-02-02"}, "notYet", "takenOn"},
		{"taken and decided today", "advisement", vals{"caseId": caseID, "matter": "Moción", "takenOn": "2027-02-01", "decidedOn": "2027-02-01"}, "", ""},
		{"ends when it starts", "block", block(vals{"endTime": "09:00"}), "beforeStart", "endTime"},
		{"until the day before", "block", block(vals{"repeats": "weekly", "untilOn": "2027-01-31"}), "beforeStart", "untilOn"},
		{"at 24:00", "block", block(vals{"endTime": "24:00"}), "invalid", "endTime"},
		{"until midnight, almost", "block", block(vals{"endTime": "23:59"}), "", ""},
		{"to the judge themselves", "grant", vals{"userId": celia}, "invalid", "userId"},
		{"to someone the court does not know", "grant", vals{"userId": "00000000-0000-4000-8000-000000000000"}, "invalid", "userId"},
		{"to a reader", "grant", vals{"userId": danielU}, "", ""},
		{"work for someone not let in", "work", vals{"title": "x", "assignedTo": rosaU}, "notShared", "assignedTo"},
		{"a name of 301 characters", "folder", vals{"name": long}, "invalid", "name"},
		{"a name of 300", "folder", vals{"name": long[2:]}, "", ""},
		{"a stamp that is not the packet's", "draft", draft(vals{"stamp": "quizás"}), "invalid", "stamp"},
		{"sent back, unexplained", "draft", draft(vals{"status": "returned"}), "required", "reason"},
		{"signed with no command", "draft", draft(vals{"status": "signed"}), "required", "commandId"},
		{"ready with no stamp", "draft", draft(vals{"status": "ready"}), "incomplete", "stamp"},
	} {
		code, out := judge.add(c.kind, nil, c.values)
		f, _ := out["field"].(string)
		if c.problem == "" && code == 200 {
			continue
		}
		if code != 422 || out["error"] != c.problem || f != c.field {
			t.Errorf("%s %s: %d %v, want %s %s", c.kind, c.name, code, out, c.problem, c.field)
		}
	}
	// Work given to someone let in is work they can see.
	if code, out := judge.add("work", true, vals{"title": "Buscar jurisprudencia", "assignedTo": danielU}); code != 200 || out["private"] != false {
		t.Errorf("shared work: %d %v", code, out)
	}
	// Someone who may only read changes nothing.
	folder := judge.must("folder", false, vals{"name": "Compartida"})
	if code, _ := reader.add("folder", nil, vals{"name": "x"}); code != 403 {
		t.Errorf("a reader added a folder: %d", code)
	}
	if code, _ := reader.change("folder", folder, vals{"name": "x"}); code != 403 {
		t.Errorf("a reader changed a folder: %d", code)
	}
	for _, c := range []struct {
		who          *benchUser
		method, path string
		in           any
		want         int
	}{
		{reader, "DELETE", "/records/folder/" + folder["recordId"].(string), nil, 403},
		{reader, "PUT", "/marks/" + caseID, vals{"caseId": caseID}, 403},
		{judge, "PUT", "/marks/no%20es", vals{"caseId": caseID}, 404},
		{judge, "PUT", "/marks/" + caseID, vals{"caseId": caseID, "shortNote": strings.Repeat("ñ", 201)}, 422},
		{judge, "PUT", "/marks/" + caseID, vals{"caseId": "00000000-0000-4000-8000-000000000000"}, 404},
		{judge, "PUT", "/marks/" + caseID, vals{"caseId": caseID, "nota": "x"}, 400},
		{judge, "PUT", "/marks/" + caseID, vals{"caseId": caseID, "shortNote": strings.Repeat("ñ", 300<<10)}, 413},
		{judge, "PUT", "/preferences", vals{"density": "Compact"}, 422},
		{judge, "PUT", "/preferences", vals{"color": "ñ"}, 422},
		{judge, "PUT", "/preferences", vals{"density": "compact", "count": "all"}, 200},
		{judge, "GET", "/day?date=2027-02-29", nil, 422},
		{judge, "GET", "/advisement?month=2027-13", nil, 422},
		{judge, "GET", "/search?q=%20", nil, 422},
		{judge, "GET", "/search?q=" + strings.Repeat("%C3%B1", 201), nil, 422},
		{judge, "GET", "/search?q=" + strings.Repeat("%C3%B1", 200), nil, 200},
		{judge, "GET", "/records/toga", nil, 404},
		{judge, "PATCH", "/records/folder/no-es", vals{"revision": 1, "values": vals{}}, 404},
		{judge, "POST", "/records/folder", vals{"requestId": "", "values": vals{"name": "x"}}, 400},
		{judge, "POST", "/records/folder", vals{"requestId": strings.Repeat("x", 101), "values": vals{"name": "x"}}, 400},
	} {
		if code := c.who.send(c.method, c.path, c.in, nil); code != c.want {
			t.Errorf("%s %.60s: %d, want %d", c.method, c.path, code, c.want)
		}
	}
	// The same request twice is one paper, and the settings are kept.
	for range 2 {
		var out vals
		if code := judge.send("POST", "/records/folder", vals{"requestId": "una-vez", "values": vals{"name": "Única ñ"}}, &out); code != 200 {
			t.Fatal(code, out)
		}
	}
	rows, _, _ := judge.list("folder")
	n := 0
	for _, r := range rows {
		if r["name"] == "Única ñ" {
			n++
		}
	}
	var bench struct{ Preferences map[string]string }
	if code := judge.send("GET", "", nil, &bench); n != 1 || code != 200 || bench.Preferences["density"] != "compact" {
		t.Errorf("%d folders, %d %v", n, code, bench.Preferences)
	}
}
