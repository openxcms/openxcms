package integration

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/office"
	"openxcms/internal/processor"
	"openxcms/internal/queue"
	"openxcms/internal/store"
)

// A read that names a place in the log the replica never reaches, or no
// place at all, is refused on every page that reads one's own writes.
func TestEveryPageChecksWhatItWaitsFor(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	admin := wp.client(t, base, systemAdmin)
	manager := wp.client(t, base, configManager)
	for _, path := range []string{"/calendars/" + nowhere + "/settings", "/accounts/" + nowhere, "/cases/" + nowhere, "/cases/" + nowhere + "/documents/" + nowhere,
		"/reports/new-filings", "/admin/user-lists", "/admin/group-lists", "/admin/role-lists", "/cases/" + nowhere + "/order-draft"} {
		for _, lsn := range []string{"ñ", "0/", "/0", "0/123456789", "０/0", "0/0;--"} {
			for _, c := range []*apiClient{admin, manager} {
				if code := c.do("GET", path+"?lsn="+escaped(lsn), "", nil, nil); code < 400 || code >= 500 {
					t.Errorf("%s waiting for %q: %d", path, lsn, code)
				}
			}
		}
	}
	// A page that waits for what has been written already does not wait.
	if code := admin.do("GET", "/admin/user-lists?lsn="+escaped(wp.lastLSN(t)), "", nil, nil); code != 200 {
		t.Errorf("a write already there: %d", code)
	}
	if code := admin.do("GET", "/admin/user-lists?lsn=FFFFFFFF/FFFFFFFF", "", nil, nil); code < 500 {
		t.Errorf("a write that never comes: %d", code)
	}
	for _, q := range []string{"q=&kind=user", "q=%20%E2%80%83&kind=role", "q=a&kind=%C3%B1", "q=a"} {
		var found []any
		if code := admin.do("GET", "/admin/search?"+q, "", nil, &found); code != 200 || len(found) != 0 {
			t.Errorf("admin search %q: %d %v", q, code, found)
		}
	}
	// One answer gives 10,000 rows of a table and says there are more.
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO app_group (group_id, name) SELECT gen_random_uuid(), 'Grupo ñ ' || n FROM generate_series(1, 10001) n`); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	var long struct {
		Tables map[string]struct {
			Rows      []any
			Truncated bool
		}
	}
	if code := admin.do("GET", "/table-rows?table=app_group", "", nil, &long); code != 200 || len(long.Tables["app_group"].Rows) != 10000 || !long.Tables["app_group"].Truncated {
		t.Errorf("a long table: %d, %d rows, more: %v", code, len(long.Tables["app_group"].Rows), long.Tables["app_group"].Truncated)
	}
	// A table named twice is read once.
	var out struct{ Tables map[string]any }
	if code := admin.do("GET", "/table-rows?table=court_case&table=court_case", "", nil, &out); code != 200 {
		t.Errorf("a table named twice: %d", code)
	}
}

func escaped(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// Assigning oneself a filing twice changes nothing, and work that is not
// waiting is refused.
func TestWorkTakenTwice(t *testing.T) {
	wp := newWritePath(t)
	id := uuid.New()
	if _, err := wp.submit(t, rosaU, "twice", id, wp.packet(t, "GC-PETITION-PACKET")); err != nil {
		t.Fatal(err)
	}
	now := pacific("2027-02-01 09:00")
	wp.proc.Now = func() time.Time { return now }
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	target := m{"filingId": id.String()}
	wp.run(t, rosaU, "task.assign", id.String(), target, m{}, now)
	rev := func() int {
		return wp.count(t, wp.primary.Pool, `SELECT revision FROM filing WHERE filing_id = $1`, id)
	}
	was := rev()
	if st := wp.run(t, rosaU, "task.assign", id.String(), target, m{}, now); st.State != "committed" || rev() != was {
		t.Errorf("assigned again: %s %q, revision %d then %d", st.State, st.Reason, was, rev())
	}
	if st := wp.run(t, celia, "filing.issue", id.String(), target, m{}, now); st.State != "rejected" {
		t.Errorf("documents issued before the filing is accepted by a clerk: %s %q", st.State, st.Reason)
	}
}

// A wait for a replica ends with its caller, and a database that is not a
// replica has nothing to wait for.
func TestWaitingForAReplicaEnds(t *testing.T) {
	wp := newWritePath(t)
	ctx, cancel := context.WithTimeout(wp.ctx, 100*time.Millisecond)
	defer cancel()
	if err := wp.replica.WaitFor(ctx, "FFFFFFFF/FFFFFFFF", 5*time.Second); err == nil {
		t.Error("a wait outlived its caller")
	}
	gone, stop := context.WithCancel(wp.ctx)
	stop()
	if err := wp.replica.WaitFor(gone, "FFFFFFFF/FFFFFFFE", time.Second); err == nil {
		t.Error("a caller who had left was answered")
	}
	primary := &store.Replica{Pool: wp.primary.Pool}
	if err := primary.WaitFor(wp.ctx, "FFFFFFFF/FFFFFFFF", 200*time.Millisecond); err != nil {
		t.Errorf("a database that replays nothing: %v", err)
	}
}

// What a member's role does not let them write is refused at every door that
// writes it, and long lists and files stop at their limits.
func TestOfficeLimitsAndRoles(t *testing.T) {
	e := newOfficeEnv(t)
	officeID, as := e.office("Límites ñ", marcusO, "staff", priya, "advocate", elena)
	boss, staff, advocate := as(marcusO), as(priya), as(elena)
	matter := id(boss.matter("王 v. Ñ"))
	doc := boss.add("document", matter, vals{"title": "ñ.pdf", "kind": "correspondence"})
	for _, u := range []*officeUser{staff, advocate} {
		for _, r := range []struct {
			path string
			body m
		}{
			{"/batch", m{"requestId": uuid.NewString(), "matterIds": []string{matter}, "values": m{"title": "x"}}},
			{"/evidence/" + nowhere + "/custody", m{"requestId": uuid.NewString(), "values": m{}}},
			{"/productions/" + nowhere + "/send", m{"requestId": uuid.NewString()}},
		} {
			if code, out := u.call("POST", r.path, r.body); code < 400 || code >= 500 {
				t.Errorf("%s: %d %v", r.path, code, out)
			}
		}
	}
	// One byte more than a file may have.
	code, _, _ := boss.send("PUT", "/documents/"+id(doc)+"/file?name=x", "application/pdf", io.LimitReader(zeros{}, office.MaxFile+1))
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a file too large: %d", code)
	}
	for _, q := range []string{"", "ñ", "%20", "x"} {
		if code, _, _ := boss.send("GET", "/search?q="+q, "", nil); code != 200 {
			t.Errorf("search %q: %d", q, code)
		}
	}
	if code, _, _ := boss.send("GET", "/reports/%C3%B1", "", nil); code != 404 {
		t.Errorf("a report nobody made: %d", code)
	}
	// The list of matters shows 500 and says there are more.
	tx, err := e.db.Pool.Begin(e.wp.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(e.wp.ctx)
	for _, q := range []string{`SELECT set_config('office.id', $1, true), set_config('office.user', $2, true)`,
		`INSERT INTO office_matter SELECT (jsonb_populate_record(m, jsonb_build_object('record_id', gen_random_uuid(), 'number', 'Ñ-' || n))).*
			FROM office_matter m, generate_series(1, 500) n WHERE m.office_id::text = $1 AND m.created_by::text = $2`} {
		if _, err := tx.Exec(e.wp.ctx, q, officeID, marcusO); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(e.wp.ctx); err != nil {
		t.Fatal(err)
	}
	if out := boss.get("/matters"); len(out["matters"].([]any)) != 500 || out["more"] != true {
		t.Errorf("501 matters: %d shown, more: %v", len(out["matters"].([]any)), out["more"])
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// A period of supervision that ends has its day; one reopened loses it. A
// person who has died has no open duties to settle.
func TestSupervisionEnds(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.officeOf(office.Supervision, "Agencia Final", dana)
	boss := as(dana)
	mat, _ := boss.supervise("Ñusta Ficticia", "probation")
	mid := id(mat)
	term := boss.add("term", mid, vals{"program": "probation", "startsOn": "2027-01-01", "period": 12, "periodUnit": "months"})
	term = boss.set("term", term, vals{"status": "completed"})
	if term["endedOn"] == nil {
		t.Errorf("a completed term has no last day: %v", term)
	}
	if term = boss.set("term", term, vals{"status": "active"}); term["endedOn"] != nil {
		t.Errorf("a term taken up again has ended: %v", term)
	}
	if code, out := boss.change("matter", boss.get("/matters/" + mid)["matter"].(vals), vals{"status": "closed", "outcome": "deceased"}); code != 200 {
		t.Errorf("closed after a death: %d %v", code, out)
	}
}

// Roles that do not say anything new, or say something wrong, are refused.
func TestRolesSayingNothing(t *testing.T) {
	wp := newWritePath(t)
	admin := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, startAPI(t, wp), systemAdmin)}
	admin.refused("role.create", "", m{"from": "clerk", "label": "\u2003"}, "")
	admin.refused("role.create", "", m{"from": "ñ", "label": "Ñ"}, "Choose the role to copy.")
	made := admin.must("role.create", "", m{"from": "clerk", "label": "Oficial Ñ 王", "description": strings.Repeat("ñ", 100)})
	admin.refused("role.create", "", m{"from": "clerk", "label": "Oficial Ñ 王"}, "already a role")
	admin.refused("role.update", fmt.Sprint(made["role"]), m{"expectedRevision": 1}, "")
}

// A notice longer than the inbox keeps is cut between characters, never
// inside one, and says that it was.
func TestLongNoticesAreCut(t *testing.T) {
	wp := newWritePath(t)
	for _, c := range []struct{ text, want string }{
		{strings.Repeat("王", 1000), strings.Repeat("王", 1000)},
		{strings.Repeat("ñ", 1001), strings.Repeat("ñ", 999) + "…"},
		{strings.Repeat("👩🏽‍⚖️", 400), string([]rune(strings.Repeat("👩🏽‍⚖️", 400))[:999]) + "…"},
	} {
		tx, err := wp.primary.Pool.Begin(wp.ctx)
		if err != nil {
			t.Fatal(err)
		}
		env := &processor.Env{Tx: tx, Command: queue.Command{ID: uuid.New()}, Now: time.Now()}
		var got string
		if err := env.Notice(wp.ctx, rosaU, c.text); err != nil {
			t.Error(err)
		} else if err := tx.QueryRow(wp.ctx, `SELECT text FROM user_notice WHERE command_id = $1`, env.Command.ID).Scan(&got); err != nil || got != c.want {
			t.Errorf("%d characters kept as %d: %v", len([]rune(c.text)), len([]rune(got)), err)
		}
		if err := tx.Rollback(wp.ctx); err != nil {
			t.Error(err)
		}
	}
}
