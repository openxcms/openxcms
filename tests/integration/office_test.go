package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/migrate"
	"openxcms/internal/objstore"
	"openxcms/internal/office"
	"openxcms/internal/reader"
	"openxcms/internal/store"
)

// The sample offices' people (internal/office/dev.go).
var marcusO, priya, tomas, naomi, julian, dana, elena = office.DevPeople[0].ID, office.DevPeople[1].ID, office.DevPeople[2].ID,
	office.DevPeople[3].ID, office.DevPeople[4].ID, office.DevPeople[5].ID, office.DevPeople[6].ID

// officeEnv is the attorney office service (ADR 0059) over an annotation
// database of the test's own and the test's court.
type officeEnv struct {
	t     *testing.T
	wp    *writePath
	db    *store.Annotation
	files string
	hs    *httptest.Server
	now   time.Time
	cfg   office.Config
}

// officeDB is an annotation database in a schema of the test's own.
func officeDB(t *testing.T, ctx context.Context, name string) *store.Annotation {
	t.Helper()
	u := os.Getenv("OPENXCMS_TEST_ANNOTATION_URL")
	if u == "" {
		t.Skip("set OPENXCMS_TEST_ANNOTATION_URL to run the attorney office tests (scripts/dev-db.sh env)")
	}
	schema := fmt.Sprintf("natcms_%s_%d", name, time.Now().UnixNano())
	conn, err := pgx.Connect(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		conn.Close(context.Background())
	})
	if _, err := migrate.Apply(ctx, conn, migrate.Dir("../.."), "annotation"); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenAnnotation(ctx, "offices", u, store.Options{SearchPath: schema, Tracer: faults{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Pool.Close)
	return db
}

func newOfficeEnv(t *testing.T) *officeEnv {
	t.Helper()
	wp := newWritePath(t)
	e := &officeEnv{t: t, wp: wp, db: officeDB(t, wp.ctx, "office"), files: t.TempDir(), now: pacific("2027-02-01 09:00")}
	cal, err := calendar.Load("../../definitions/calendars/example.calendar.yaml")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM app_user WHERE user_id = $1`, elena) == 1
	})
	e.cfg = office.Config{Reader: reader.Config{Sessions: office.DevSessions{}, External: &store.External{Pool: wp.replica.Pool}, Queue: wp.queue, Objects: shaky{wp.objects}},
		Offices: e.db, Files: e.kept, Calendar: cal, Now: func() time.Time { return e.now }}
	e.hs = httptest.NewServer(sweepAll(t, office.New(e.cfg)))
	t.Cleanup(e.hs.Close)
	return e
}

func (e *officeEnv) kept(id string) objstore.Store {
	return shaky{objstore.Dir{Root: e.files + "/" + id}}
}

// office makes an office and signs its people in. The first is its
// administrator; the rest are given as role, person, role, person.
func (e *officeEnv) office(name, admin string, others ...string) (string, func(string) *officeUser) {
	e.t.Helper()
	return e.officeOf(office.Law, name, admin, others...)
}

func (e *officeEnv) officeOf(kind, name, admin string, others ...string) (string, func(string) *officeUser) {
	e.t.Helper()
	id, err := office.Create(e.wp.ctx, e.db, name, kind, uuid.MustParse(admin), "Administrator")
	if err != nil {
		e.t.Fatal(err)
	}
	as := func(user string) *officeUser { return &officeUser{e, id, user} }
	for i := 0; i < len(others); i += 2 {
		as(admin).add("member", "", map[string]any{"userId": others[i+1], "displayName": "Member " + others[i], "role": others[i]})
	}
	return id, as
}

type officeUser struct {
	e          *officeEnv
	office, id string
}

func (u *officeUser) send(method, path, contentType string, body io.Reader) (int, []byte, http.Header) {
	u.e.t.Helper()
	at := "/api/v1/offices/" + u.office + path
	if rest, ok := strings.CutPrefix(path, "~"); ok { // beside the offices
		at = "/api/v1" + rest
	}
	req, _ := http.NewRequest(method, u.e.hs.URL+at, body)
	req.AddCookie(&http.Cookie{Name: "office_dev_person", Value: u.id})
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		u.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw, res.Header
}

func (u *officeUser) call(method, path string, body any) (int, map[string]any) {
	u.e.t.Helper()
	var in io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		in = bytes.NewReader(raw)
	}
	code, raw, _ := u.send(method, path, "application/json", in)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return code, out
}

func (u *officeUser) get(path string) map[string]any {
	u.e.t.Helper()
	code, out := u.call("GET", path, nil)
	if code != 200 {
		u.e.t.Fatalf("GET %s: %d %v", path, code, out)
	}
	return out
}

func (u *officeUser) create(kind, matter string, values map[string]any) (int, map[string]any) {
	u.e.t.Helper()
	b := map[string]any{"requestId": uuid.NewString(), "values": values}
	if matter != "" {
		b["matterId"] = matter
	}
	return u.call("POST", "/records/"+kind, b)
}

// add creates a record that must be accepted, and returns it.
func (u *officeUser) add(kind, matter string, values map[string]any) map[string]any {
	u.e.t.Helper()
	code, out := u.create(kind, matter, values)
	if code != 200 {
		u.e.t.Fatalf("add %s %v: %d %v", kind, values, code, out)
	}
	rec := out["record"].(map[string]any)
	if out["notices"] != nil {
		rec["notices"] = out["notices"]
	}
	return rec
}

func (u *officeUser) change(kind string, rec map[string]any, values map[string]any) (int, map[string]any) {
	u.e.t.Helper()
	return u.call("PATCH", "/records/"+kind+"/"+rec["recordId"].(string), map[string]any{"requestId": uuid.NewString(), "revision": rec["revision"], "values": values})
}

func (u *officeUser) set(kind string, rec map[string]any, values map[string]any) map[string]any {
	u.e.t.Helper()
	code, out := u.change(kind, rec, values)
	if code != 200 {
		u.e.t.Fatalf("change %s %v: %d %v", kind, values, code, out)
	}
	return out["record"].(map[string]any)
}

// unzipped is the text of a word processor document.
func unzipped(t *testing.T, raw []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	return string(b)
}

// refused checks an answer's status, code, and field.
func (e *officeEnv) refused(what string, code int, out map[string]any, want int, problem, field string) {
	e.t.Helper()
	f, _ := out["field"].(string)
	if code != want || out["error"] != problem || f != field {
		e.t.Errorf("%s: %d %v, want %d %s %s", what, code, out, want, problem, field)
	}
}

func id(rec map[string]any) string { return rec["recordId"].(string) }

func (u *officeUser) matter(title string, more ...map[string]any) map[string]any {
	u.e.t.Helper()
	v := map[string]any{"title": title, "practice": "criminal", "side": "defense"}
	for _, m := range more {
		for k, x := range m {
			v[k] = x
		}
	}
	return u.add("matter", "", v)
}

func (u *officeUser) records(matter, kind string) []map[string]any {
	u.e.t.Helper()
	var out []map[string]any
	list, _ := u.get("/matters/" + matter)["records"].(map[string]any)[kind].([]any)
	for _, r := range list {
		out = append(out, r.(map[string]any))
	}
	return out
}

func (u *officeUser) upload(doc, name, content string) (int, map[string]any) {
	u.e.t.Helper()
	code, raw, _ := u.send("PUT", "/documents/"+doc+"/file?name="+name+"&requestId="+uuid.NewString(), "text/plain", strings.NewReader(content))
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return code, out
}

// The fields the service offers are the columns the database has.
func TestOfficeKindsMatchTheTables(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := officeDB(t, ctx, "kinds")
	known, columns := map[string][]string{}, map[string][]string{}
	for _, k := range slices.Concat(office.KindsOf[office.Law], office.KindsOf[office.Supervision]) {
		rows, err := db.Pool.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1`, k.Table)
		if err != nil {
			t.Fatal(err)
		}
		have, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		columns[k.Table] = have
		for _, f := range k.Fields {
			var col strings.Builder
			for _, r := range f.Name {
				if r >= 'A' && r <= 'Z' {
					col.WriteString("_" + strings.ToLower(string(r)))
				} else {
					col.WriteRune(r)
				}
			}
			if !slices.Contains(have, col.String()) {
				t.Errorf("%s has no column %s", k.Table, col.String())
			}
			known[k.Table] = append(known[k.Table], col.String())
		}
	}
	own := []string{"record_id", "office_id", "matter_id", "created_by", "created_at", "updated_by", "updated_at", "revision", "removed_at", "currency"}
	for table, have := range columns {
		for _, c := range have {
			if !slices.Contains(own, c) && !slices.Contains(known[table], c) {
				t.Errorf("%s.%s is offered to nobody", table, c)
			}
		}
	}
	// Every office table has row security, and applies it to its owner.
	var open []string
	rows, err := db.Pool.Query(ctx, `SELECT relname FROM pg_class WHERE relnamespace = current_schema()::regnamespace AND relkind = 'r' AND (relname = 'office' OR relname LIKE 'office\_%') AND NOT (relrowsecurity AND relforcerowsecurity)`)
	if err != nil {
		t.Fatal(err)
	}
	if open, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(open) > 0 {
		t.Errorf("tables without forced row security: %v %v", open, err)
	}
}

// Two offices share a service and a database, and neither can tell.
func TestOfficesShareADatabase(t *testing.T) {
	e := newOfficeEnv(t)
	firmID, firm := e.office("Firm", marcusO, "attorney", priya)
	countyID, county := e.office("County", naomi, "attorney", julian)
	m := firm(marcusO).matter("Secret of the firm")
	c := firm(marcusO).add("contact", "", map[string]any{"name": "Harriet Solano"})
	firm(marcusO).add("participant", id(m), map[string]any{"contact": id(c), "role": "client"})

	// The other office has nothing of it by any path.
	n := county(naomi)
	for _, path := range []string{"/matters", "/contacts", "/search?q=Secret", "/search?q=Solano", "/calendar", "/day", "/reports/matters", "/reports/timeByMatter"} {
		code, raw, _ := n.send("GET", path, "", nil)
		if code != 200 || strings.Contains(string(raw), "Secret") || strings.Contains(string(raw), "Solano") || strings.Contains(string(raw), id(m)) {
			t.Errorf("%s in the other office: %d %s", path, code, raw)
		}
	}
	for _, path := range []string{"/matters/" + id(m), "/contacts/" + id(c), "/matters/" + id(m) + "/activity", "/matters/" + id(m) + "/export"} {
		if code, _ := n.call("GET", path, nil); code != 404 {
			t.Errorf("%s in the other office: %d", path, code)
		}
	}
	code, out := n.create("task", id(m), map[string]any{"title": "Intrude"})
	e.refused("a record in another office's matter", code, out, 404, "notFound", "")
	own := n.matter("Own")
	code, out = n.create("participant", id(own), map[string]any{"contact": id(c), "role": "witness"})
	e.refused("another office's contact", code, out, 422, "invalid", "contact")
	_, out = n.call("POST", "/conflicts", map[string]any{"requestId": "c1", "names": []string{"Harriet Solano"}})
	if f := out["record"].(map[string]any)["found"].([]any); len(f) != 0 {
		t.Errorf("a conflict search sees another office: %v", f)
	}
	// Its numbers start at one, so nothing hints at other offices.
	if own["number"] != "2027-00001" || m["number"] != "2027-00001" {
		t.Errorf("numbers %v and %v", m["number"], own["number"])
	}

	// A person sees only the offices they belong to, and one they do not
	// belong to does not exist.
	offices := func(user string) []any {
		req, _ := http.NewRequest("GET", e.hs.URL+"/api/v1/offices", nil)
		req.AddCookie(&http.Cookie{Name: "office_dev_person", Value: user})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct{ Offices []any }
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out.Offices
	}
	if l := offices(priya); len(l) != 1 || l[0].(map[string]any)["officeId"] != firmID {
		t.Errorf("Priya's offices: %v", l)
	}
	if l := offices(elena); len(l) != 0 {
		t.Errorf("someone in no office has %v", l)
	}
	if code, _ := (&officeUser{e, countyID, priya}).call("GET", "/matters", nil); code != 404 {
		t.Errorf("an office Priya is not in: %d", code)
	}
	// Someone may work in both, and each still shows only itself.
	n.add("member", "", map[string]any{"userId": priya, "displayName": "Priya at the county", "role": "staff"})
	if l := offices(priya); len(l) != 2 {
		t.Errorf("Priya's two offices: %v", l)
	}
	if l := county(priya).get("/matters")["matters"].([]any); len(l) != 1 {
		t.Errorf("Priya's matters at the county: %v", l)
	}
	if l := county(priya).get("")["members"].([]any); len(l) != 3 {
		t.Errorf("the county's members, seen by someone in both offices: %v", l)
	}

	// The database holds to it even if the service had a bug.
	raw := func(office string, fn func(tx pgx.Tx) error) error {
		return pgx.BeginFunc(e.wp.ctx, e.db.Pool, func(tx pgx.Tx) error {
			if office != "" {
				if _, err := tx.Exec(e.wp.ctx, `SELECT set_config('office.id', $1, true)`, office); err != nil {
					return err
				}
			}
			return fn(tx)
		})
	}
	count := func(office string) (n int) {
		if err := raw(office, func(tx pgx.Tx) error {
			return tx.QueryRow(e.wp.ctx, `SELECT count(*) FROM office_matter`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("") != 0 || count(firmID) != 1 || count(countyID) != 1 {
		t.Errorf("rows with no office %d, the firm %d, the county %d", count(""), count(firmID), count(countyID))
	}
	insert := `INSERT INTO office_task (record_id, office_id, created_by, updated_by, matter_id, title, kind) VALUES (gen_random_uuid(), $1, $2, $2, $3, 'x', 'general')`
	if err := raw(countyID, func(tx pgx.Tx) error { _, err := tx.Exec(e.wp.ctx, insert, firmID, naomi, id(m)); return err }); err == nil {
		t.Error("the database accepted a row for another office")
	}
	if err := raw(countyID, func(tx pgx.Tx) error { _, err := tx.Exec(e.wp.ctx, insert, countyID, naomi, id(m)); return err }); err == nil {
		t.Error("the database accepted a record in another office's matter")
	}
	if err := raw(countyID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(e.wp.ctx, `UPDATE office_matter SET title = 'taken' WHERE record_id = $1`, id(m))
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("one office changed another's matter")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Leaving the office ends access at once. The last administrator stays.
	var pr map[string]any
	for _, x := range firm(marcusO).get("")["members"].([]any) {
		if x.(map[string]any)["userId"] == priya {
			pr = x.(map[string]any)
		}
	}
	firm(marcusO).set("member", pr, map[string]any{"active": false})
	if code, _ := firm(priya).call("GET", "/matters", nil); code != 404 {
		t.Errorf("a former member: %d", code)
	}
	var mb map[string]any
	for _, x := range firm(marcusO).get("")["members"].([]any) {
		if x.(map[string]any)["userId"] == marcusO {
			mb = x.(map[string]any)
		}
	}
	code, out = firm(marcusO).change("member", mb, map[string]any{"role": "attorney"})
	e.refused("the last administrator steps down", code, out, 422, "lastAdmin", "role")
	code, out = firm(marcusO).create("member", "", map[string]any{"userId": rosaU, "displayName": "Court staff", "role": "staff"})
	e.refused("court staff in an office", code, out, 422, "noAccount", "userId")
}

// A matter from intake to closing: numbers, repeated and stale requests,
// the steps an office set up, computed deadlines, and the log.
func TestOfficeMatter(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Firm", marcusO, "attorney", priya, "paralegal", tomas, "investigator", dana)
	boss, para, inv := as(marcusO), as(tomas), as(dana)
	code, out := boss.create("matter", "", map[string]any{"practice": "civil", "side": "plaintiff"})
	e.refused("no title", code, out, 422, "required", "title")
	code, out = boss.create("matter", "", map[string]any{"title": "x", "practice": "maritime", "side": "plaintiff"})
	e.refused("unknown practice", code, out, 422, "invalid", "practice")
	code, out = boss.create("matter", "", map[string]any{"title": "x", "practice": "civil", "side": "plaintiff", "number": "1"})
	e.refused("a chosen number", code, out, 422, "invalid", "number")
	code, out = inv.create("matter", "", map[string]any{"title": "x", "practice": "civil", "side": "plaintiff"})
	e.refused("an investigator opens a matter", code, out, 403, "notYourRole", "")

	boss.add("step", "", map[string]any{"stage": "intake", "makes": "task", "title": "Engagement letter", "kind": "general", "period": 3, "periodUnit": "courtDays", "assignTo": "lead"})
	boss.add("step", "", map[string]any{"stage": "trial", "practice": "civil", "makes": "deadline", "title": "Exhibit list", "kind": "discovery", "period": 5, "periodUnit": "days", "basis": "Example rule (fictional)"})
	code, out = boss.create("step", "", map[string]any{"stage": "trial", "makes": "deadline", "title": "x", "kind": "interview", "period": 5, "periodUnit": "days"})
	e.refused("a deadline of a task's kind", code, out, 422, "invalid", "kind")

	body := map[string]any{"requestId": "same", "values": map[string]any{"title": "Solano v. Example", "practice": "civil", "side": "plaintiff"}}
	code, first := boss.call("POST", "/records/matter", body)
	code2, again := boss.call("POST", "/records/matter", body)
	m := first["record"].(map[string]any)
	if code != 200 || code2 != 200 || id(again["record"].(map[string]any)) != id(m) || m["openedOn"] != "2027-02-01" {
		t.Fatalf("a repeated request: %d %d %v %v", code, code2, first, again)
	}
	body["values"] = map[string]any{"title": "Other", "practice": "civil", "side": "plaintiff"}
	code, out = boss.call("POST", "/records/matter", body)
	e.refused("one request ID for two things", code, out, 409, "requestReused", "requestId")
	if l := boss.get("/matters")["matters"].([]any); len(l) != 1 || l[0].(map[string]any)["lead"] != marcusO {
		t.Fatalf("matters %v", l)
	}
	// Three court days from Monday, February 1.
	tasks := boss.records(id(m), "task")
	if len(tasks) != 1 || tasks[0]["dueOn"] != "2027-02-04" || tasks[0]["assignee"] != marcusO {
		t.Errorf("the step's task: %v", tasks)
	}

	// Moving to a stage makes its deadline: February 6 is a Saturday.
	m = boss.set("matter", m, map[string]any{"stage": "trial"})
	dl := boss.records(id(m), "deadline")
	if len(dl) != 1 || dl[0]["dueOn"] != "2027-02-08" || dl[0]["trace"] == nil {
		t.Fatalf("the step's deadline: %v", dl)
	}
	code, out = boss.change("matter", map[string]any{"recordId": id(m), "revision": 1}, map[string]any{"title": "Old copy"})
	e.refused("a stale change", code, out, 409, "changedMeanwhile", "")

	// A limitation never rolls past its day: March 6, 2027 is a Saturday.
	lim := boss.add("deadline", id(m), map[string]any{"title": "Limitation", "kind": "limitation", "triggerOn": "2025-03-06", "period": 2, "periodUnit": "years"})
	if lim["dueOn"] != "2027-03-06" {
		t.Errorf("limitation %v", lim["dueOn"])
	}
	lim = boss.set("deadline", lim, map[string]any{"triggerOn": "2025-03-07"})
	if lim["dueOn"] != "2027-03-07" {
		t.Errorf("limitation from a new day %v", lim["dueOn"])
	}
	lim = boss.set("deadline", lim, map[string]any{"dueOn": "2027-03-01"})
	if lim["dueOn"] != "2027-03-01" || lim["trace"] != nil {
		t.Errorf("a date set by hand %v", lim)
	}
	code, out = boss.create("deadline", id(m), map[string]any{"title": "x", "kind": "motion", "triggerOn": "2050-01-01", "period": 5, "periodUnit": "courtDays"})
	e.refused("past the published calendar", code, out, 422, "dateNotComputed", "dueOn")
	code, out = boss.create("deadline", id(m), map[string]any{"title": "x", "kind": "motion"})
	e.refused("a deadline without a date", code, out, 422, "required", "dueOn")

	// Charges: a decision not to file needs its reason; offense language
	// comes from the office's table.
	boss.add("offense", "", map[string]any{"statute": "F 211", "description": "Robbery", "level": "felony", "language": "Took by force."})
	ch := boss.add("charge", id(m), map[string]any{"statute": "F 211", "description": "Robbery", "level": "felony"})
	if ch["language"] != "Took by force." || ch["decision"] != "pending" {
		t.Errorf("charge %v", ch)
	}
	code, out = boss.change("charge", ch, map[string]any{"decision": "declined"})
	e.refused("declined without a reason", code, out, 422, "required", "decisionReason")
	ch = boss.set("charge", ch, map[string]any{"decision": "accepted"})
	if ch["decidedOn"] != "2027-02-01" {
		t.Errorf("decided on %v", ch["decidedOn"])
	}

	// Approvals: an attorney decides, not the one who asked.
	x := para.add("expense", id(m), map[string]any{"category": "expert", "payee": "Lab", "amount": 120000, "incurredOn": "2027-02-01"})
	code, out = para.change("expense", x, map[string]any{"approval": "approved"})
	e.refused("a paralegal approves", code, out, 403, "notYourRole", "")
	code, out = boss.change("expense", x, map[string]any{"paidOn": "2027-02-01"})
	e.refused("paid before approval", code, out, 422, "notApproved", "paidOn")
	if a := as(priya).get("/day")["approvals"].([]any); len(a) != 1 {
		t.Errorf("waiting for approval: %v", a)
	}
	x = boss.set("expense", x, map[string]any{"approval": "approved"})
	if x["approvedBy"] != marcusO || x["approvedAt"] == nil {
		t.Errorf("approved %v", x)
	}
	code, out = boss.change("expense", x, map[string]any{"amount": 1})
	e.refused("an approved amount changes", code, out, 422, "alreadyApproved", "amount")
	mine := boss.add("expense", id(m), map[string]any{"category": "travel", "payee": "Air", "amount": 5, "incurredOn": "2027-02-01"})
	code, out = boss.change("expense", mine, map[string]any{"approval": "approved"})
	e.refused("approving one's own", code, out, 422, "ownRequest", "approval")
	for _, bad := range []any{-1, 1.5, "x"} {
		code, out = boss.create("expense", id(m), map[string]any{"category": "travel", "payee": "Air", "amount": bad, "incurredOn": "2027-02-01"})
		e.refused("amount", code, out, 422, "invalid", "amount")
	}

	// Time is a person's own to enter.
	code, out = para.create("time", id(m), map[string]any{"member": marcusO, "workedOn": "2027-02-01", "minutes": 30, "category": "drafting"})
	e.refused("another's time", code, out, 422, "notYourTime", "member")
	code, out = para.create("time", id(m), map[string]any{"member": tomas, "workedOn": "2027-02-02", "minutes": 30, "category": "drafting"})
	e.refused("tomorrow's time", code, out, 422, "future", "workedOn")
	para.add("time", id(m), map[string]any{"member": tomas, "workedOn": "2027-02-01", "minutes": 90, "category": "drafting", "billable": true})

	// Figures the office counts take only its own answers.
	f := boss.add("statisticField", "", map[string]any{"name": "Grant", "answers": "None, VOCA"})
	code, out = boss.create("statistic", id(m), map[string]any{"field": id(f), "value": "Maybe"})
	e.refused("an answer not offered", code, out, 422, "invalid", "value")
	boss.add("statistic", id(m), map[string]any{"field": id(f), "value": "VOCA"})
	if code, _ = boss.create("statistic", id(m), map[string]any{"field": id(f), "value": "None"}); code != 409 {
		t.Errorf("a second answer to one question: %d", code)
	}

	// Closing needs an outcome; reopening clears it.
	code, out = boss.change("matter", m, map[string]any{"status": "closed"})
	e.refused("closed without an outcome", code, out, 422, "required", "outcome")
	m = boss.set("matter", m, map[string]any{"status": "closed", "outcome": "settled"})
	if m["closedOn"] != "2027-02-01" || m["stage"] != "closed" {
		t.Errorf("closed %v", m)
	}
	report := boss.get("/reports/outcomes")
	if rows := fmt.Sprint(report["rows"]); rows != "[[civil settled 1]]" {
		t.Errorf("outcomes %s", rows)
	}
	m = boss.set("matter", m, map[string]any{"status": "open", "stage": "appeal"})
	if m["closedOn"] != nil || m["outcome"] != nil {
		t.Errorf("reopened %v", m)
	}

	// A removed record is gone from the matter and kept in the log.
	code, _ = para.call("DELETE", "/records/task/"+id(tasks[0]), nil)
	if code != 200 || len(boss.records(id(m), "task")) != 0 {
		t.Errorf("removed task: %d", code)
	}
	code, out = boss.call("DELETE", "/records/matter/"+id(m), nil)
	e.refused("removing a matter", code, out, 422, "cannotRemove", "")
	log := boss.get("/matters/" + id(m) + "/activity")["activity"].([]any)
	var acts []string
	for _, a := range log {
		r := a.(map[string]any)
		acts = append(acts, r["action"].(string)+" "+r["kind"].(string))
	}
	for _, want := range []string{"add matter", "change matter", "remove task", "add deadline", "change expense"} {
		if !slices.Contains(acts, want) {
			t.Errorf("the log has no %q: %v", want, acts)
		}
	}
	err := pgx.BeginFunc(e.wp.ctx, e.db.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(e.wp.ctx, `SELECT set_config('office.id', $1, true)`, boss.office)
		if err == nil {
			_, err = tx.Exec(e.wp.ctx, `UPDATE office_activity SET action = 'x'`)
		}
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "only ever added to") {
		t.Errorf("the log can be rewritten: %v", err)
	}
	// A request from another site changes nothing.
	req, _ := http.NewRequest("POST", e.hs.URL+"/api/v1/offices/"+boss.office+"/records/contact", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://elsewhere.example")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
		t.Errorf("another site's request: %v %v", res.StatusCode, err)
	}
}

// Walls: a screened member and a restricted matter, on every path.
func TestOfficeScreens(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Firm", marcusO, "attorney", priya, "paralegal", tomas)
	boss := as(marcusO)
	m := boss.matter("Wall of the firm")
	person := boss.add("contact", "", map[string]any{"name": "Lionel Pratt"})
	boss.add("participant", id(m), map[string]any{"contact": id(person), "role": "client"})
	boss.add("assignment", id(m), map[string]any{"member": priya, "role": "second"})
	boss.add("task", id(m), map[string]any{"title": "Wall task", "assignee": priya, "dueOn": "2027-02-02"})
	boss.add("event", id(m), map[string]any{"title": "Wall meeting", "kind": "meeting", "startsAt": "2027-02-02T09:00:00-08:00", "attendee": priya})
	boss.call("POST", "/notes", map[string]any{"requestId": "f", "about": "matter", "rowId": id(m), "kind": "flag", "body": "Wall flag"})
	other := boss.matter("Open matter")
	boss.add("related", id(other), map[string]any{"otherMatter": id(m), "relation": "sameIncident"})
	paths := []string{"/matters", "/day", "/calendar", "/search?q=Wall", "/contacts/" + id(person), "/reports/timeByMatter", "/reports/deadlines", "/matters/" + id(other), "/calendar.ics"}
	sees := func(u *officeUser) (seen []string) {
		for _, p := range paths {
			code, raw, _ := u.send("GET", p, "", nil)
			if code == 200 && strings.Contains(string(raw), "Wall") {
				seen = append(seen, p)
			}
		}
		return seen
	}
	if s := sees(as(priya)); len(s) != 8 {
		t.Fatalf("before the screen Priya sees it only on %v", s)
	}
	code, out := as(priya).create("screen", id(m), map[string]any{"member": tomas, "reason": "x"})
	e.refused("an attorney raises a screen", code, out, 403, "notYourRole", "")
	boss.add("screen", id(m), map[string]any{"member": priya, "reason": "Worked for the other side"})
	if s := sees(as(priya)); len(s) != 0 {
		t.Errorf("a screened member sees the matter on %v", s)
	}
	for _, p := range []string{"/matters/" + id(m), "/matters/" + id(m) + "/activity", "/matters/" + id(m) + "/export"} {
		if code, _ := as(priya).call("GET", p, nil); code != 404 {
			t.Errorf("screened, %s: %d", p, code)
		}
	}
	code, out = boss.create("assignment", id(m), map[string]any{"member": priya, "role": "second"})
	e.refused("a screened member on the team", code, out, 422, "screened", "member")
	for _, a := range boss.records(id(m), "assignment") {
		if a["member"] == priya && a["toOn"] == nil {
			t.Error("the screen left Priya on the team")
		}
	}
	if _, ok := as(tomas).get("/matters/" + id(m))["records"].(map[string]any)["screen"]; ok {
		t.Error("a paralegal reads who is screened")
	}
	// A conflict search says there is a matter, not which.
	_, out = as(priya).call("POST", "/conflicts", map[string]any{"requestId": "c", "names": []string{"Pratt, Lionel"}})
	f := out["record"].(map[string]any)["found"].([]any)
	if len(f) != 1 || f[0].(map[string]any)["restricted"] != float64(1) || strings.Contains(fmt.Sprint(f), "Wall") {
		t.Errorf("a screened member's conflict search: %v", f)
	}

	// A restricted matter: its team and administrators.
	if s := sees(as(tomas)); len(s) == 0 {
		t.Fatal("Tomas sees nothing of an open matter")
	}
	boss.set("matter", boss.get("/matters/" + id(m))["matter"].(map[string]any), map[string]any{"restricted": true})
	if s := sees(as(tomas)); len(s) != 0 {
		t.Errorf("outside the team, a restricted matter shows on %v", s)
	}
	boss.add("assignment", id(m), map[string]any{"member": tomas, "role": "paralegal"})
	if s := sees(as(tomas)); len(s) == 0 {
		t.Error("on the team, the restricted matter does not show")
	}
	// Someone outside the team who opens a matter is in its log.
	as(priya).get("/matters/" + id(other))
	if log := fmt.Sprint(boss.get("/matters/" + id(other) + "/activity")); !strings.Contains(log, "action:open") {
		t.Error("a visit from outside the team is not logged")
	}
}

// People: conflicts, protected victims, credibility, private notes.
func TestOfficePeople(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("County", naomi, "attorney", julian, "investigator", dana, "advocate", elena, "staff", tomas)
	boss := as(naomi)
	old := boss.matter("People v. Fenwick", map[string]any{"side": "prosecution"})
	garrett := boss.add("contact", "", map[string]any{"name": "Garrett Fenwick", "aliases": "Gary Fenn, G. F."})
	boss.add("participant", id(old), map[string]any{"contact": id(garrett), "role": "defendant"})
	find := func(name string) []any {
		_, out := boss.call("POST", "/conflicts", map[string]any{"requestId": uuid.NewString(), "names": []string{name}})
		return out["record"].(map[string]any)["found"].([]any)
	}
	for name, how := range map[string]string{"FENWICK, Garrett": "same", "Garett Fenwick": "close", "Fenn Gary": "alias"} {
		if f := find(name); len(f) != 1 || f[0].(map[string]any)["how"] != how || len(f[0].(map[string]any)["matters"].([]any)) != 1 {
			t.Errorf("%s: %v", name, f)
		}
	}
	if f := find("Nobody Known"); len(f) != 0 {
		t.Errorf("a stranger: %v", f)
	}
	// Adding someone the office knows searches by itself, and the attorney decides.
	m := boss.matter("New matter", map[string]any{"side": "prosecution"})
	p := boss.add("participant", id(m), map[string]any{"contact": id(garrett), "role": "witness"})
	if fmt.Sprint(p["notices"]) != "[conflictFound]" {
		t.Errorf("notices %v", p["notices"])
	}
	open := boss.get("/day")["conflicts"].([]any)
	if len(open) != 4 { // three searches by hand, and this one
		t.Fatalf("undecided conflicts: %d", len(open))
	}
	c := open[3].(map[string]any)
	code, out := boss.change("conflict", c, map[string]any{"decision": "waived"})
	e.refused("waived without a reason", code, out, 422, "required", "decisionReason")
	if c = boss.set("conflict", c, map[string]any{"decision": "waived", "decisionReason": "Written consent"}); c["decidedBy"] != naomi {
		t.Errorf("decided %v", c)
	}
	if l := fmt.Sprint(as(tomas).get("/records/conflict")); strings.Contains(l, "Written consent") {
		t.Error("staff read the reason for a conflict decision")
	}
	// The do-not-represent list.
	barred := boss.add("contact", "", map[string]any{"name": "Barred Person", "doNotRepresent": true, "doNotRepresentReason": "Threats"})
	code, out = as(dana).create("participant", id(m), map[string]any{"contact": id(barred), "role": "client"})
	e.refused("a barred client", code, out, 422, "doNotRepresent", "contact")
	if f := find("Barred Person"); len(f) != 1 {
		t.Errorf("the do-not-represent list: %v", f)
	}
	code, out = as(dana).change("contact", barred, map[string]any{"doNotRepresent": false})
	e.refused("an investigator lifts it", code, out, 403, "notYourRole", "")

	// Credibility information follows a witness into every matter.
	officer := boss.add("contact", "", map[string]any{"name": "Officer Stoll", "credibility": "A finding"})
	p = boss.add("participant", id(m), map[string]any{"contact": id(officer), "role": "officer"})
	if !strings.Contains(fmt.Sprint(p["notices"]), "credibility") || len(boss.records(id(m), "task")) != 1 {
		t.Errorf("credibility: %v %v", p["notices"], boss.records(id(m), "task"))
	}
	if c := as(dana).get("/contacts/" + id(officer))["contact"].(map[string]any); c["credibility"] != nil || c["name"] != "Officer Stoll" {
		t.Errorf("an investigator reads %v", c)
	}

	// A protected victim: only those who work with victims see who it is.
	alma := as(elena).add("contact", "", map[string]any{"name": "Alma Reyes", "protected": true, "pseudonym": "Victim A", "phone": "555-0177"})
	boss.set("contact", alma, map[string]any{"credibility": "A fictional note"})
	alma = as(elena).get("/contacts/" + id(alma))["contact"].(map[string]any)
	as(elena).add("participant", id(old), map[string]any{"contact": id(alma), "role": "victim"})
	as(elena).add("participant", id(m), map[string]any{"contact": id(alma), "role": "victim"})
	find("Alma Reyes")
	as(elena).add("victimService", id(m), map[string]any{"contact": id(alma), "service": "information", "providedOn": "2027-02-01"})
	for _, path := range []string{"/contacts", "/contacts/" + id(alma), "/matters/" + id(m), "/search?q=Reyes", "/contacts?q=555-0177", "/records/conflict", "/matters/" + id(m) + "/activity", "/matters/" + id(m) + "/export"} {
		_, raw, _ := as(tomas).send("GET", path, "", nil)
		if strings.Contains(string(raw), "Reyes") || strings.Contains(string(raw), "555-0177") {
			t.Errorf("staff see a protected victim on %s", path)
		}
	}
	if !strings.Contains(fmt.Sprint(as(tomas).get("/matters/" + id(m))["contacts"]), "Victim A") {
		t.Error("staff see no pseudonym")
	}
	if _, ok := as(tomas).get("/matters/" + id(m))["records"].(map[string]any)["victimService"]; ok {
		t.Error("staff read victim services")
	}
	code, out = as(tomas).change("contact", map[string]any{"recordId": id(alma), "revision": alma["revision"]}, map[string]any{"name": "X"})
	e.refused("staff change a protected contact", code, out, 403, "notYourRole", "")
	// Details keep their earlier values.
	as(elena).set("contact", alma, map[string]any{"phone": "555-0188"})
	if h := fmt.Sprint(as(elena).get("/contacts/" + id(alma))["history"]); !strings.Contains(h, "555-0177") {
		t.Errorf("the earlier phone is lost: %s", h)
	}

	// Notes: private ones are the author's; a flag waits until it is read.
	note := func(u *officeUser, kind, body string, to ...string) string {
		code, out := u.call("POST", "/notes", map[string]any{"requestId": uuid.NewString(), "about": "matter", "rowId": id(m), "kind": kind, "body": body, "flaggedTo": to})
		if code != 200 {
			t.Fatalf("note: %d %v", code, out)
		}
		return out["noteId"].(string)
	}
	private := note(as(julian), "private", "Only Julian")
	flag := note(as(julian), "flag", "Dana please look", dana)
	if s := fmt.Sprint(boss.get("/matters/" + id(m))); strings.Contains(s, "Only Julian") || !strings.Contains(s, "Dana please look") {
		t.Error("a private note is not private, or a flag not shown")
	}
	if s := fmt.Sprint(boss.get("/search?q=Only")); strings.Contains(s, "Only Julian") {
		t.Error("a search finds another's private note")
	}
	if code, _ := boss.call("POST", "/notes/"+private+"/seen", map[string]any{}); code != 404 {
		t.Errorf("another's private note: %d", code)
	}
	if len(boss.get("/day")["flags"].([]any)) != 0 || len(as(dana).get("/day")["flags"].([]any)) != 1 {
		t.Error("the flag went to the wrong people")
	}
	as(dana).call("POST", "/notes/"+flag+"/seen", map[string]any{})
	if len(as(dana).get("/day")["flags"].([]any)) != 0 {
		t.Error("a flag that was read still waits")
	}
	if code, _ := boss.call("DELETE", "/notes/"+flag, nil); code != 404 {
		t.Errorf("deleting another's note: %d", code)
	}
	code, _ = as(julian).call("POST", "/notes", map[string]any{"requestId": "bm", "about": "matter", "rowId": id(m), "kind": "bookmark"})
	if l := as(julian).get("/matters?marked=1")["matters"].([]any); code != 200 || len(l) != 1 {
		t.Errorf("bookmarked matters: %d %v", code, l)
	}
	if l := boss.get("/matters?marked=1")["matters"].([]any); len(l) != 0 {
		t.Error("a bookmark is not one's own")
	}
}

// Documents, evidence, and what is given to the other side.
func TestOfficeDiscovery(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("County", naomi, "attorney", julian, "paralegal", tomas, "investigator", dana)
	boss, para := as(naomi), as(tomas)
	m := boss.matter("People v. Example", map[string]any{"side": "prosecution"})
	doc := func(title string, more map[string]any) map[string]any {
		v := map[string]any{"title": title, "kind": "report"}
		for k, x := range more {
			v[k] = x
		}
		return para.add("document", id(m), v)
	}
	report, memo := doc("Police report", nil), doc("Strategy memo", map[string]any{"workProduct": true})
	if code, out := para.upload(id(report), "../report.txt", "first"); code != 200 || out["record"].(map[string]any)["version"] != float64(1) {
		t.Fatalf("upload: %d %v", code, out)
	}
	para.upload(id(memo), "memo.txt", "secret")
	if code, out := para.upload(id(report), "x.txt", ""); code != 422 {
		t.Errorf("an empty file: %d %v", code, out)
	}
	code, raw, h := para.send("GET", "/documents/"+id(report)+"/file", "", nil)
	if code != 200 || string(raw) != "first" || !strings.Contains(h.Get("Content-Disposition"), "attachment") || strings.Contains(h.Get("Content-Disposition"), "..") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("download: %d %s %v", code, raw, h)
	}

	defense := boss.add("contact", "", map[string]any{"name": "Defense Counsel"})
	prod := boss.add("production", id(m), map[string]any{"title": "First production", "direction": "sent"})
	item := func(v map[string]any) (int, map[string]any) {
		v["production"] = id(prod)
		return para.create("productionItem", id(m), v)
	}
	code, out := item(map[string]any{"document": id(memo)})
	e.refused("work product in a production", code, out, 422, "withheld", "document")
	code, out = item(map[string]any{})
	e.refused("an empty item", code, out, 422, "oneItem", "document")
	if code, out = item(map[string]any{"document": id(report)}); code != 200 {
		t.Fatalf("item: %d %v", code, out)
	}
	if code, _ = item(map[string]any{"document": id(report)}); code != 409 {
		t.Errorf("the same document twice: %d", code)
	}
	ev := boss.add("evidence", id(m), map[string]any{"tag": "E-1", "description": "Camera recording", "kind": "video"})
	item(map[string]any{"evidence": id(ev)})
	send := func(u *officeUser, p map[string]any) (int, map[string]any) {
		return u.call("POST", "/productions/"+id(p)+"/send", map[string]any{"requestId": uuid.NewString(), "revision": p["revision"]})
	}
	code, out = send(para, prod)
	e.refused("a paralegal sends", code, out, 403, "notYourRole", "")
	code, out = send(boss, prod)
	e.refused("to nobody", code, out, 422, "required", "contact")
	prod = boss.set("production", prod, map[string]any{"contact": id(defense)})
	if code, _, _ := boss.send("GET", "/productions/"+id(prod)+"/package", "", nil); code != 422 {
		t.Errorf("a package before sending: %d", code)
	}
	code, out = para.change("document", report, map[string]any{"workProduct": true})
	if code != 409 && code != 422 { // the upload moved the revision on
		t.Errorf("withholding what is in a production: %d %v", code, out)
	}
	if code, out = send(boss, prod); code != 200 {
		t.Fatalf("send: %d %v", code, out)
	}
	prod = out["record"].(map[string]any)
	if prod["status"] != "sent" || prod["sentOn"] != "2027-02-01" {
		t.Errorf("sent %v", prod)
	}
	// What was sent stays as it was, whatever happens to the document.
	para.upload(id(report), "report2.txt", "second")
	unzip := func() map[string]string {
		_, raw, _ := boss.send("GET", "/productions/"+id(prod)+"/package", "", nil)
		z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, f := range z.File {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			out[f.Name] = string(b)
		}
		return out
	}
	pkg := unzip()
	if len(pkg) != 2 || pkg["2027-00001-000001_report.txt"] != "first" || !strings.Contains(pkg["index.csv"], "2027-00001-000002,video,E-1 Camera recording") {
		t.Errorf("package %v", pkg)
	}
	code, out = boss.change("production", prod, map[string]any{"title": "Changed"})
	e.refused("a sent production changes", code, out, 422, "alreadySent", "title")
	code, out = item(map[string]any{"document": id(memo)})
	e.refused("one more item after sending", code, out, 422, "alreadySent", "production")
	items := boss.records(id(m), "productionItem")
	if code, _ = para.call("DELETE", "/records/productionItem/"+id(items[0]), nil); code != 422 {
		t.Errorf("removing what was sent: %d", code)
	}
	prod = boss.set("production", prod, map[string]any{"acknowledgedOn": "2027-02-01"})
	if prod["status"] != "acknowledged" {
		t.Errorf("acknowledged %v", prod)
	}
	// Numbers run on through the matter.
	second := boss.add("production", id(m), map[string]any{"title": "Second", "direction": "sent", "contact": id(defense)})
	prod = second
	item(map[string]any{"document": id(report)})
	send(boss, second)
	if l := boss.records(id(m), "productionItem"); l[len(l)-1]["controlNumber"] != "2027-00001-000003" || l[len(l)-1]["version"] != float64(2) {
		t.Errorf("the second production's item: %v", l[len(l)-1])
	}
	if rows := fmt.Sprint(boss.get("/reports/withheld")["rows"]); !strings.Contains(rows, "Strategy memo") {
		t.Errorf("the log of withheld documents: %s", rows)
	}

	// A final document is locked until an attorney reopens it.
	final := doc("Final", map[string]any{"status": "final"})
	code, out = para.upload(id(final), "x.txt", "x")
	e.refused("a file on a final document", code, out, 422, "finalLocked", "")
	code, out = para.change("document", final, map[string]any{"status": "draft"})
	e.refused("a paralegal reopens it", code, out, 403, "notYourRole", "")
	boss.set("document", final, map[string]any{"status": "draft"})

	// The chain of custody grows and never changes; destroying needs approval.
	custody := func(v map[string]any) (int, map[string]any) {
		return as(dana).call("POST", "/evidence/"+id(ev)+"/custody", map[string]any{"requestId": uuid.NewString(), "values": v})
	}
	if code, out = custody(map[string]any{"action": "checkedOut", "fromWhom": "Room", "toWhom": "Lab", "location": "Lab", "happenedAt": "2027-02-01T08:00:00-08:00"}); code != 200 || out["record"].(map[string]any)["location"] != "Lab" {
		t.Errorf("custody: %d %v", code, out)
	}
	code, out = custody(map[string]any{"action": "checkedIn", "fromWhom": "Lab", "toWhom": "Room", "happenedAt": "2027-03-01T08:00:00-08:00"})
	e.refused("custody in the future", code, out, 422, "future", "happenedAt")
	ev = boss.records(id(m), "evidence")[0]
	code, out = as(dana).change("evidence", ev, map[string]any{"status": "destroyed"})
	e.refused("destroyed without approval", code, out, 422, "notApproved", "status")
	ev = as(dana).set("evidence", ev, map[string]any{"approval": "requested"})
	ev = as(julian).set("evidence", ev, map[string]any{"approval": "approved"})
	as(dana).set("evidence", ev, map[string]any{"status": "destroyed"})
	if code, _ = as(dana).call("DELETE", "/records/evidence/"+id(ev), nil); code != 422 {
		t.Errorf("removing evidence with a chain of custody: %d", code)
	}

	// A public demonstration takes no files.
	e.cfg.NoUploads = true
	e.hs.Config.Handler = sweepAll(t, office.New(e.cfg))
	code, out = para.upload(id(report), "x.txt", "x")
	e.refused("a file where files are refused", code, out, 403, "noUploads", "")
}

// Drafts from templates, for one person or a batch, and tracking service.
func TestOfficeDrafts(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("County & Co", naomi, "staff", tomas)
	boss := as(naomi)
	m, m2 := boss.matter("People v. A", map[string]any{"side": "prosecution"}), boss.matter("People v. B", map[string]any{"side": "prosecution"})
	w1 := boss.add("contact", "", map[string]any{"name": "Wendy One", "address": "1 Fictional St"})
	w2 := boss.add("contact", "", map[string]any{"name": "Walt Two"})
	v := boss.add("contact", "", map[string]any{"name": "Alma Reyes", "protected": true, "pseudonym": "Victim A"})
	d := boss.add("contact", "", map[string]any{"name": "Garrett Fenwick"})
	for _, p := range [][2]string{{id(w1), "witness"}, {id(w2), "witness"}, {id(v), "victim"}, {id(d), "defendant"}} {
		boss.add("participant", id(m), map[string]any{"contact": p[0], "role": p[1]})
	}
	boss.add("charge", id(m), map[string]any{"statute": "F 211", "description": "Robbery", "level": "felony", "decision": "accepted", "language": "{{people.defendant}} robbed {{people.victim}}."})
	boss.add("charge", id(m), map[string]any{"statute": "F 9", "description": "Dropped", "level": "infraction", "decision": "declined", "decisionReason": "Weak"})
	sub := boss.add("template", "", map[string]any{"name": "Subpoena", "kind": "other", "body": "# SUBPOENA\nTo {{contact.name}}, {{contact.address}}\nOn {{ask.Day}} by {{office.name}}"})
	comp := boss.add("template", "", map[string]any{"name": "Complaint", "kind": "charging", "body": "{{charges}}"})
	gen := func(u *officeUser, v map[string]any) (int, map[string]any) {
		v["requestId"] = uuid.NewString()
		return u.call("POST", "/generate", v)
	}
	text := func(title string) string {
		for _, d := range boss.records(id(m), "document") {
			if d["title"] == title {
				_, raw, _ := boss.send("GET", "/documents/"+id(d)+"/file", "", nil)
				return unzipped(t, raw)
			}
		}
		t.Fatalf("no document %q", title)
		return ""
	}
	// Every witness of two matters at once; the second has none.
	code, out := gen(boss, map[string]any{"templateId": id(sub), "matterIds": []string{id(m), id(m2)}, "role": "witness", "answers": map[string]string{"Day": "March 1"}, "paper": "subpoena"})
	if code != 200 || out["made"] != float64(2) {
		t.Fatalf("a batch: %d %v", code, out)
	}
	if s := text("Subpoena: Wendy One"); !strings.Contains(s, "To Wendy One, 1 Fictional St") || !strings.Contains(s, "On March 1 by County &amp; Co") {
		t.Errorf("draft %s", s)
	}
	if s := text("Subpoena: Walt Two"); !strings.Contains(s, "Walt Two, ________") {
		t.Errorf("a missing address: %s", s)
	}
	papers := boss.records(id(m), "paper")
	if len(papers) != 2 || papers[0]["status"] != "draft" {
		t.Fatalf("papers to serve: %v", papers)
	}
	code, out = boss.change("paper", papers[0], map[string]any{"status": "served"})
	e.refused("served on no day", code, out, 422, "required", "servedOn")
	boss.set("paper", papers[0], map[string]any{"status": "served", "servedOn": "2027-02-01", "attempts": 2})
	// The charging document names the victim by pseudonym, and leaves out
	// what the office declined.
	gen(boss, map[string]any{"templateId": id(comp), "matterIds": []string{id(m)}})
	if s := text("Complaint"); !strings.Contains(s, "Garrett Fenwick robbed Victim A.") || strings.Contains(s, "Reyes") || strings.Contains(s, "Dropped") {
		t.Errorf("complaint %s", s)
	}
	code, out = gen(boss, map[string]any{"templateId": id(sub), "matterIds": []string{id(m)}, "contactIds": []string{id(w1)}})
	e.refused("a question not answered", code, out, 422, "unknownField", "ask.Day")
	code, out = gen(boss, map[string]any{"templateId": id(sub), "matterIds": []string{id(m2)}, "role": "witness", "answers": map[string]string{"Day": "x"}})
	e.refused("nobody to write to", code, out, 422, "nobody", "role")
	code, out = gen(as(tomas), map[string]any{"templateId": id(sub), "matterIds": []string{id(m)}, "contactIds": []string{id(v)}, "answers": map[string]string{"Day": "x"}})
	e.refused("staff write to a protected victim", code, out, 403, "notYourRole", "")
	// A draft to a protected person is titled by pseudonym, and only those
	// who work with victims open it.
	gen(boss, map[string]any{"templateId": id(sub), "matterIds": []string{id(m)}, "contactIds": []string{id(v)}, "answers": map[string]string{"Day": "x"}, "paper": "subpoena"})
	if s := text("Subpoena: Victim A"); !strings.Contains(s, "To Alma Reyes") {
		t.Errorf("the draft to a protected person: %s", s)
	}
	for _, x := range as(tomas).records(id(m), "document") {
		if x["title"] == "Subpoena: Victim A" {
			if code, _, _ := as(tomas).send("GET", "/documents/"+id(x)+"/file", "", nil); code != 403 {
				t.Errorf("staff open a draft to a protected person: %d", code)
			}
		}
	}
	if s := fmt.Sprint(as(tomas).get("/matters/" + id(m))); strings.Contains(s, "Reyes") {
		t.Error("staff read a protected person's name in the matter")
	}
}

// The kinds with no rules of their own are kept and changed like the rest,
// and money stays whole.
func TestOfficePlainKinds(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Firm", marcusO, "advocate", elena)
	u := as(marcusO)
	m, m2 := u.matter("People v. Example"), u.matter("Other")
	c := u.add("contact", "", map[string]any{"name": "Pat Example"})
	u.add("related", id(m), map[string]any{"otherMatter": id(m2), "relation": "codefendant"})
	if l := u.get("/matters/" + id(m2))["related"].([]any); len(l) != 1 {
		t.Errorf("a relation shows on one side only: %v", l)
	}
	mo := u.add("motion", id(m), map[string]any{"title": "Suppress", "filedBy": "us"})
	if mo = u.set("motion", mo, map[string]any{"status": "granted", "ruling": "Granted in part", "ruledOn": "2027-02-01"}); mo["status"] != "granted" {
		t.Errorf("motion %v", mo)
	}
	co := u.add("condition", id(m), map[string]any{"program": "diversion", "contact": id(c), "requirement": "40 hours of service", "dueOn": "2027-04-01"})
	if co = u.set("condition", co, map[string]any{"status": "met"}); co["status"] != "met" {
		t.Errorf("condition %v", co)
	}
	r := as(elena).add("restitution", id(m), map[string]any{"contact": id(c), "description": "Phone", "claimed": 82501})
	if r = as(elena).set("restitution", r, map[string]any{"ordered": 80000, "paid": 1, "status": "ordered"}); fmt.Sprint(r["claimed"], r["ordered"], r["paid"]) != "82501 80000 1" {
		t.Errorf("restitution %v", r)
	}
	h := u.get("/matters/" + id(m) + "/activity")["activity"].([]any)
	if s := fmt.Sprint(h[0]); !strings.Contains(s, "before") {
		t.Errorf("the change does not say what was there before: %s", s)
	}
}

// Many matters at once, calendars, and figures.
func TestOfficeCaseload(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Firm", marcusO, "attorney", priya, "paralegal", tomas)
	boss := as(marcusO)
	a, b := boss.matter("A", map[string]any{"weight": 2.5}), boss.matter("=B")
	task := boss.add("task", id(a), map[string]any{"title": "Draft", "assignee": marcusO})
	batch := func(v map[string]any) (int, map[string]any) {
		v["requestId"], v["matterIds"] = uuid.NewString(), []string{id(a), id(b)}
		return boss.call("POST", "/batch", v)
	}
	if code, out := batch(map[string]any{"from": marcusO, "to": priya, "values": map[string]any{"unit": "Trials"}, "task": map[string]any{"title": "Meet the client", "assignee": priya, "dueOn": "2027-02-03"}}); code != 200 || out["changed"] != float64(2) {
		t.Fatalf("batch: %d %v", code, out)
	}
	for _, m := range boss.get("/matters?unit=Trials&member=" + priya)["matters"].([]any) {
		if m.(map[string]any)["lead"] != priya {
			t.Errorf("lead %v", m)
		}
	}
	for _, x := range boss.records(id(a), "task") {
		if id(x) == id(task) && x["assignee"] != priya {
			t.Error("open work stayed behind")
		}
	}
	if len(boss.records(id(a), "assignment")) != 2 {
		t.Error("the earlier assignment is not kept")
	}
	if l := as(priya).get("/day")["assigned"].([]any); len(l) != 2 {
		t.Errorf("newly assigned: %v", l)
	}
	// All or none.
	code, out := batch(map[string]any{"values": map[string]any{"status": "closed"}})
	e.refused("closing many with no outcome", code, out, 422, "required", "outcome")
	if l := boss.get("/matters?status=open")["matters"].([]any); len(l) != 2 {
		t.Errorf("a refused batch changed something: %d open", len(l))
	}

	meet := func(m map[string]any, from, to string) {
		boss.add("event", id(m), map[string]any{"title": "Meet", "kind": "meeting", "startsAt": from, "endsAt": to, "attendee": priya})
	}
	meet(a, "2027-02-02T09:00:00-08:00", "2027-02-02T10:00:00-08:00")
	meet(b, "2027-02-02T09:30:00-08:00", "2027-02-02T11:00:00-08:00")
	if code, _ := boss.create("event", id(a), map[string]any{"title": "Back", "kind": "meeting", "startsAt": "2027-02-02T10:00:00Z", "endsAt": "2027-02-02T09:00:00Z"}); code == 200 {
		t.Error("an event ends before it starts")
	}
	entries := as(priya).get("/calendar?from=2027-02-01&to=2027-02-28&member=" + priya)["entries"].([]any)
	clash := 0
	for _, x := range entries {
		if x.(map[string]any)["clash"] == true {
			clash++
		}
	}
	if len(entries) != 4 || clash != 2 {
		t.Errorf("calendar: %d entries, %d clash: %v", len(entries), clash, entries)
	}
	if _, raw, h := as(priya).send("GET", "/calendar.ics?member="+priya, "", nil); strings.Count(string(raw), "BEGIN:VEVENT") != 4 || h.Get("Content-Type") != "text/calendar" {
		t.Errorf("ics %s", raw)
	}

	as(tomas).add("time", id(b), map[string]any{"member": tomas, "workedOn": "2027-01-15", "minutes": 90, "category": "research", "billable": true})
	if r := fmt.Sprint(boss.get("/reports/time?from=2027-01-01&to=2027-01-31")["rows"]); r != "[[Member paralegal research 90 90]]" {
		t.Errorf("time %s", r)
	}
	if r := fmt.Sprint(boss.get("/reports/time?from=2027-02-01&to=2027-02-02")["rows"]); r != "[]" {
		t.Errorf("time in another month %s", r)
	}
	if r := fmt.Sprint(boss.get("/reports/caseload")["rows"]); !strings.Contains(r, "[Member attorney attorney 2 3.50 0 3 0]") {
		t.Errorf("caseload %s", r)
	}
	code, out = as(tomas).call("GET", "/reports/time", nil)
	e.refused("everyone's time, to a paralegal", code, out, 403, "notYourRole", "")
	if _, raw, _ := boss.send("GET", "/reports/timeByMatter?format=csv", "", nil); !strings.Contains(string(raw), "2027-00002,'=B,criminal,90,0.00") {
		t.Errorf("csv %s", raw)
	}
	// Every report runs for whoever may open it.
	for _, u := range []string{marcusO, priya, tomas} {
		for _, r := range as(u).get("/reports")["reports"].([]any) {
			as(u).get("/reports/" + r.(map[string]any)["name"].(string))
		}
	}
}

// A matter tied to a court case: what the court says is read as the person
// asking, now, and never kept.
func TestOfficeCourtCase(t *testing.T) {
	e := newOfficeEnv(t)
	wp := e.wp
	base := startAPI(t, wp)
	judge, clerk, manager := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	caseID, _ := accessCase(t, wp, judge, clerk, manager)
	_, as := e.office("Firm", marcusO, "attorney", priya)
	boss := as(marcusO)
	m := boss.matter("Ours", map[string]any{"practice": "guardianship", "side": "petitioner"})
	code, out := boss.change("matter", m, map[string]any{"courtCaseId": caseID})
	e.refused("a case without an appearance", code, out, 422, "notYourCase", "courtCaseId")

	var key string
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT participant_key FROM case_participation WHERE case_id::text = $1 ORDER BY role LIMIT 1`, caseID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	enter := func(request string) {
		mustCommit(t, wp, clerk, map[string]any{"type": "appearance.enter", "requestId": request, "target": map[string]string{"list": caseID}, "input": map[string]string{"userId": marcusO, "participantKey": key}})
	}
	enter("of-1")
	m = boss.set("matter", m, map[string]any{"courtCaseId": caseID})
	court := boss.get("/matters/" + id(m))["court"].(map[string]any)
	number, _ := court["case"].(map[string]any)["caseNumber"].(string)
	if court["visible"] != true || number == "" {
		t.Fatalf("the court's case: %v", court)
	}
	// The service answers for the court case itself too, as the reader does.
	req, _ := http.NewRequest("GET", e.hs.URL+"/api/v1/cases/"+caseID, nil)
	req.AddCookie(&http.Cookie{Name: "office_dev_person", Value: marcusO})
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("the court's record: %v %v", res.StatusCode, err)
	}
	// A colleague who does not appear sees the matter, not the case.
	if c := as(priya).get("/matters/" + id(m))["court"].(map[string]any); c["visible"] != false || len(c) != 1 {
		t.Errorf("a colleague sees the court case: %v", c)
	}
	// Its number is on the matter, and in a letter drafted for it, for the
	// person who appears and for nobody else.
	letter := boss.add("template", "", vals{"name": "Carta ñ", "kind": "correspondence", "body": "Re: {{court.number}} / {{court.caption}}."})
	for u, sees := range map[string]bool{marcusO: true, priya: false} {
		list := as(u).get("/matters?q=OURS")["matters"].([]any)
		if len(list) != 1 || (list[0].(map[string]any)["courtNumber"] == number) != sees {
			t.Errorf("%s lists the matter as %v", u, list)
		}
		code, out := as(u).call("POST", "/generate", vals{"requestId": "g-" + u, "templateId": id(letter), "matterIds": []string{id(m)}})
		if code != 200 || out["made"] != float64(1) {
			t.Fatalf("a letter: %d %v", code, out)
		}
		docs := boss.records(id(m), "document")
		_, raw, _ := as(u).send("GET", "/documents/"+id(docs[len(docs)-1])+"/file", "", nil)
		if strings.Contains(unzipped(t, raw), number) != sees {
			t.Errorf("%s drafted %q", u, raw)
		}
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "of-hearing", "target": map[string]string{"list": caseID}})
	wp.waitReplica(t, "")
	// The court's hearings are on that person's calendar, and only theirs.
	var hearing string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT hearing_id::text FROM hearing WHERE case_id::text = $1 LIMIT 1`, caseID).Scan(&hearing); err == nil {
		for u, sees := range map[string]bool{marcusO: true, priya: false} {
			raw, _ := json.Marshal(as(u).get("/calendar?from=2027-01-01&to=2027-12-31"))
			if strings.Contains(string(raw), hearing) != sees {
				t.Errorf("%s has the court's hearing: %v", u, !sees)
			}
		}
	} else {
		t.Errorf("no hearing to show: %v", err)
	}
	note := map[string]any{"requestId": "n1", "about": "courtCase", "rowId": caseID, "kind": "note", "body": "Our view of the case"}
	if code, out := boss.call("POST", "/notes", note); code != 200 {
		t.Fatalf("a note on the case: %d %v", code, out)
	}
	if l := boss.get("/cases/" + caseID + "/notes")["notes"].([]any); len(l) != 1 {
		t.Errorf("notes on the case: %v", l)
	}
	if code, _ := as(priya).call("GET", "/cases/"+caseID+"/notes", nil); code != 404 {
		t.Errorf("a colleague reads notes on a case they may not see: %d", code)
	}
	// Nothing of the court's is in the office's database.
	var kept int
	if err := pgx.BeginFunc(wp.ctx, e.db.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(wp.ctx, `SELECT set_config('office.id', $1, true)`, boss.office); err != nil {
			return err
		}
		return tx.QueryRow(wp.ctx, `SELECT count(*) FROM office_matter m WHERE to_jsonb(m)::text LIKE '%' || $1 || '%'`, number).Scan(&kept)
	}); err != nil || kept != 0 {
		t.Errorf("the court's case number is kept in %d rows: %v", kept, err)
	}
	// Sealed: no caption in lists. Withdrawn: gone at once, notes too, and
	// the office keeps its own matter.
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "of-seal", "target": map[string]string{"list": caseID}, "input": map[string]string{"authority": "Fictional Order"}})
	if c := boss.get("/matters/" + id(m))["court"].(map[string]any)["case"].(map[string]any); c["caption"] != "Sealed case" {
		t.Errorf("a sealed case's caption: %v", c)
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.withdraw", "requestId": "of-2", "target": map[string]string{"list": caseID}, "input": map[string]string{"userId": marcusO}})
	if c := boss.get("/matters/" + id(m))["court"].(map[string]any); c["visible"] != false {
		t.Errorf("after withdrawing: %v", c)
	}
	if code, _ := boss.call("GET", "/cases/"+caseID+"/notes", nil); code != 404 {
		t.Errorf("notes after withdrawing: %d", code)
	}
	if boss.get("/matters/" + id(m))["matter"].(map[string]any)["title"] != "Ours" {
		t.Error("the office lost its matter")
	}
}

// An office asks for a database of its own: everything goes, once, and the
// others stay.
func TestOfficeMoves(t *testing.T) {
	e := newOfficeEnv(t)
	firmID, firm := e.office("Firm", marcusO, "attorney", priya)
	_, county := e.office("County", naomi)
	boss := firm(marcusO)
	m := boss.matter("Moves")
	d := boss.add("document", id(m), map[string]any{"title": "Letter", "kind": "correspondence"})
	boss.upload(id(d), "letter.txt", "the letter")
	ev := boss.add("evidence", id(m), map[string]any{"tag": "E", "description": "x", "kind": "photo"})
	custody := map[string]any{"requestId": "cu", "values": map[string]any{"action": "received", "fromWhom": "A", "toWhom": "B", "happenedAt": "2027-02-01T08:00:00-08:00"}}
	boss.call("POST", "/evidence/"+id(ev)+"/custody", custody)
	county(naomi).matter("Stays")

	to, files := officeDB(t, e.wp.ctx, "own"), t.TempDir()
	own := func(id string) objstore.Store { return objstore.Dir{Root: files + "/" + id} }
	moved, err := office.Move(e.wp.ctx, e.db, to, e.kept(firmID), own(firmID), uuid.MustParse(firmID))
	if err != nil {
		t.Fatal(err)
	}
	if moved["office_matter"] != 1 || moved["office_document_version"] != 1 || moved["office_member"] != 2 {
		t.Errorf("moved %v", moved)
	}
	if code, _ := boss.call("GET", "/matters", nil); code != 404 {
		t.Errorf("the office is still open where it was: %d", code)
	}
	if l := county(naomi).get("/matters")["matters"].([]any); len(l) != 1 {
		t.Errorf("the other office's matters: %v", l)
	}
	if _, err := office.Move(e.wp.ctx, e.db, to, e.kept(firmID), own(firmID), uuid.MustParse(firmID)); err == nil {
		t.Error("it moved twice")
	}
	// The closed copy can go, and only a closed one.
	if err := office.Delete(e.wp.ctx, to, uuid.MustParse(firmID)); err == nil {
		t.Error("an office was deleted where it is the only copy")
	}
	if err := office.Delete(e.wp.ctx, e.db, uuid.MustParse(firmID)); err != nil {
		t.Error(err)
	}
	if _, err := office.Move(e.wp.ctx, e.db, to, e.kept(firmID), own(firmID), uuid.MustParse(firmID)); err == nil || !strings.Contains(err.Error(), "no such office") {
		t.Errorf("after deleting: %v", err)
	}
	if l := county(naomi).get("/matters")["matters"].([]any); len(l) != 1 {
		t.Errorf("the other office's matters after deleting: %v", l)
	}
	// The same service over the office's own database.
	cfg := e.cfg
	cfg.Offices, cfg.Files = to, own
	e.hs.Config.Handler = sweepAll(t, office.New(cfg))
	if _, raw, _ := boss.send("GET", "/documents/"+id(d)+"/file", "", nil); string(raw) != "the letter" {
		t.Errorf("the letter after the move: %s", raw)
	}
	if next := boss.matter("After"); next["number"] != "2027-00002" {
		t.Errorf("the next number %v", next["number"])
	}
	custody["requestId"] = "cu2"
	if code, out := boss.call("POST", "/evidence/"+id(ev)+"/custody", custody); code != 200 {
		t.Errorf("custody after the move: %d %v", code, out)
	}
	if c := boss.get("/matters/" + id(m))["custody"].([]any); len(c) != 2 {
		t.Errorf("the chain of custody: %v", c)
	}
	if code, _ := (&officeUser{e, county(naomi).office, naomi}).call("GET", "/matters", nil); code != 404 {
		t.Errorf("the other office is in the moved one's database: %d", code)
	}
}

// The development samples go in through the same checks, once.
func TestOfficeSamples(t *testing.T) {
	e := newOfficeEnv(t)
	srv := office.New(e.cfg)
	for range 2 {
		if err := srv.SeedDev(e.wp.ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, who := range []string{marcusO, naomi, odette} {
		var n int
		err := pgx.BeginFunc(e.wp.ctx, e.db.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(e.wp.ctx, `SELECT set_config('office.user', $1, true)`, who); err != nil {
				return err
			}
			return tx.QueryRow(e.wp.ctx, `SELECT count(*) FROM office`).Scan(&n)
		})
		if err != nil || n != 1 {
			t.Errorf("%d sample offices: %v", n, err)
		}
	}
}
