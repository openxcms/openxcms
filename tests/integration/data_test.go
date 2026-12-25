package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/api"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/ui/roles"
)

// severalAdmins signs in the staff member a test names. All but the fiscal
// clerk also hold the System Admin role, to test owners, sharing, and
// delivery between accounts.
type severalAdmins struct{ configarea.DevAdmin }

const fiscalU = "4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66"

func (a severalAdmins) Users(ctx context.Context) ([]configarea.Viewer, error) {
	users, err := a.DevAdmin.Users(ctx)
	for i := range users {
		if users[i].UserID != fiscalU {
			users[i].Roles = append(users[i].Roles, roles.SystemAdmin)
		}
	}
	return users, err
}

func (a severalAdmins) Viewer(r *http.Request) (configarea.Viewer, bool) {
	c, err := r.Cookie(api.DevCookie)
	if err != nil {
		return configarea.Viewer{}, false
	}
	users, _ := a.Users(r.Context())
	for _, v := range users {
		if v.UserID == c.Value {
			return v, true
		}
	}
	return configarea.Viewer{}, false
}

func TestDataBinder(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	mux := http.NewServeMux()
	auth := severalAdmins{configarea.DevAdmin{Replica: wp.replica}}
	if err := dataarea.Mount(mux, st.Pool, auth, "../../ui"); err != nil {
		t.Fatal(err)
	}
	const path = "/data/api/v1/data/"
	call := func(user, id string, body any, want int) []byte {
		t.Helper()
		b, _ := json.Marshal(body)
		method := "GET"
		if body != nil {
			method = "POST"
		}
		req := httptest.NewRequest(method, path+id, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s status %d want %d", method, id, rec.Code, want)
		}
		return rec.Body.Bytes()
	}
	call("", "catalog", nil, 401)
	call(fiscalU, "catalog", nil, 403)
	body := map[string]any{
		"requestId": uuid.NewString(), "revision": 0, "name": "Weekly counts", "mode": "dashboard",
		"columns": []string{"{caseNumber}"}, "figures": []string{"{stats.active|number}"}, "charts": []string{},
		"viewRoles": []string{}, "editRoles": []string{},
	}
	call("", "caseload/clone", body, 401)
	call(fiscalU, "caseload/clone", body, 403)
	body["owner"] = true
	call(rosaU, "caseload/clone", body, 400)
	delete(body, "owner")
	body["name"] = " Active caseload "
	call(rosaU, "caseload/clone", body, 400)
	body["name"] = "Weekly counts"
	call(rosaU, "caseload", body, 403)
	const query = "SELECT caseNumber FROM caseload LIMIT 3"
	const link = "caseNumber=filings.caseNumber"
	body["sql"] = query
	body["backlinks"] = []string{link}
	result := call(rosaU, "caseload/clone", body, 200)
	if !bytes.Equal(result, call(rosaU, "caseload/clone", body, 200)) {
		t.Fatal("duplicate clone")
	}
	var saved struct{ ID string }
	if json.Unmarshal(result, &saved) != nil || saved.ID == "" {
		t.Fatal("missing copy ID")
	}
	id := saved.ID
	check := func(user string, want string) {
		t.Helper()
		var cat struct{ Copies []dataarea.Copy }
		if json.Unmarshal(call(user, "catalog", nil, 200), &cat) != nil {
			t.Fatal("catalog")
		}
		if want == "" && len(cat.Copies) == 0 {
			return
		}
		if len(cat.Copies) != 1 || cat.Copies[0].ID != id || cat.Copies[0].CanEdit != (want == "edit") || want == "" {
			t.Fatalf("expected access %q", want)
		}
		copy := cat.Copies[0]
		if copy.SQL == nil || *copy.SQL != query || len(copy.Backlinks) != 1 || copy.Backlinks[0] != link {
			t.Fatal("query metadata lost")
		}
	}
	check(rosaU, "edit")
	check(danielU, "")
	body["revision"] = 1
	call(rosaU, id, body, 409) // reused request with a different target
	save := func(user string, status int) {
		t.Helper()
		body["requestId"] = uuid.NewString()
		call(user, id, body, status)
	}
	call(danielU, id+"/clone", body, 404)
	save(danielU, 404)
	delete(body, "sql")
	delete(body, "backlinks")
	body["viewRoles"] = []string{"observer"}
	save(rosaU, 400)
	body["viewRoles"] = []string{"examiner"}
	save(rosaU, 200)
	check(danielU, "view")
	body["revision"] = 2
	save(danielU, 403)
	body["viewRoles"] = []string{}
	body["editRoles"] = []string{"examiner"}
	save(rosaU, 200)
	check(danielU, "edit")
	save(danielU, 409)
	body["revision"] = 3
	body["name"] = "Court totals"
	save(danielU, 200)
	body["revision"] = 4
	body["editRoles"] = []string{}
	save(danielU, 403)
	save(rosaU, 200)
	check(danielU, "")
	if strings.Contains(string(call(danielU, "catalog", nil, 200)), "Court totals") {
		t.Fatal("revoked copy in catalog")
	}
	body["revision"] = 5
	body["name"] = "Another copy"
	body["requestId"] = uuid.NewString()
	call(rosaU, id+"/clone", body, 200)
	var n int
	if err := st.Pool.QueryRow(wp.ctx, "SELECT count(*) FROM report_copy").Scan(&n); err != nil || n != 6 {
		t.Fatalf("history %d %v", n, err)
	}

	// Two tabs editing the same revision must never both succeed.
	codes := make(chan int, 2)
	for range 2 {
		body["requestId"] = uuid.NewString()
		b, _ := json.Marshal(body)
		go func() {
			r := httptest.NewRequest("POST", path+id, bytes.NewReader(b))
			r.AddCookie(&http.Cookie{Name: api.DevCookie, Value: rosaU})
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	first, second := <-codes, <-codes
	if min(first, second) != 200 || max(first, second) != 409 {
		t.Fatalf("concurrent edits: %d %d", first, second)
	}

	// Integration extracts reuse report grants and carry the service on each revision.
	body["revision"] = 0
	body["mode"] = "listing"
	body["figures"] = []string{}
	body["name"] = "Example extract"
	body["integration"] = "primary"
	body["sql"] = query
	body["requestId"] = uuid.NewString()
	call(rosaU, "caseload/clone", body, 400)
	body["integration"] = "efiling"
	body["backlinks"] = []string{link}
	result = call(rosaU, "caseload/clone", body, 200)
	if json.Unmarshal(result, &saved) != nil || saved.ID == "" {
		t.Fatal("extract ID")
	}
	id = saved.ID
	body["revision"] = 1
	save(danielU, 404)
	body["integration"] = "mail"
	save(rosaU, 400)
	body["integration"] = "efiling"
	body["viewRoles"] = []string{"examiner"}
	save(rosaU, 200)
	check(danielU, "view")
	body["revision"] = 2
	save(danielU, 403)
	var count int
	if err := st.Pool.QueryRow(wp.ctx, `SELECT count(*) FROM report_copy WHERE copy_id=$1 AND integration_id='efiling' AND listing_sql=$2`, id, query).Scan(&count); err != nil || count != 2 {
		t.Fatal("extract history", count, err)
	}

	if _, err := st.Pool.Exec(wp.ctx, "UPDATE config_item SET retired_at=now() WHERE item_id='efiling'"); err != nil {
		t.Fatal(err)
	}
	check(danielU, "")
	save(rosaU, 400)

	body["integration"] = "@custom"
	body["name"] = "Scheduled export"
	body["revision"] = 0
	body["viewRoles"] = []string{"clerk"}
	body["adminCreate"] = true
	body["requestId"] = uuid.NewString()
	body["schedule"] = dataarea.Schedule{Method: "binder", Frequency: "monthly", At: "09:00", Weekday: 1, Ordinal: 2}
	result = call(danielU, "caseload/clone", body, 200)
	if json.Unmarshal(result, &saved) != nil {
		t.Fatal("missing scheduled copy")
	}
	id = saved.ID
	zone, _ := time.LoadLocation("America/Los_Angeles")
	worker := dataarea.Scheduler{Pool: st.Pool, Staff: auth, Zone: zone}
	read := func(user string) dataarea.Copy {
		var cat struct{ Copies []dataarea.Copy }
		if err := json.Unmarshal(call(user, "catalog", nil, 200), &cat); err != nil {
			t.Fatal(err)
		}
		for _, c := range cat.Copies {
			if c.ID == id {
				return c
			}
		}
		return dataarea.Copy{}
	}
	firstRun := read(rosaU)
	if firstRun.NextRun == nil || firstRun.Schedule == nil || firstRun.Schedule.Ordinal != 2 || firstRun.LastSent != nil {
		t.Fatal("missing pending schedule")
	}
	due := *firstRun.NextRun
	for range 2 {
		if err := worker.Tick(wp.ctx, due); err != nil {
			t.Fatal(err)
		}
	}
	received := read(rosaU)
	if received.Delivered == nil || received.LastSent == nil || !received.LastSent.Equal(due) || received.NextRun == nil || !received.NextRun.After(due) || received.NextRun.In(zone).Weekday() != time.Monday {
		t.Fatal("missing second Monday delivery")
	}
	delete(body, "adminCreate")
	delete(body, "schedule")
	body["revision"] = 1
	body["viewRoles"] = []string{}
	save(danielU, 200)
	if read(rosaU).ID != "" || read(danielU).Schedule != nil {
		t.Fatal("revocation or cancellation failed")
	}
	if err := worker.Tick(wp.ctx, *received.NextRun); err != nil {
		t.Fatal(err)
	}

	// An immediate email occurrence has two recipients. Simulate a partial
	// outage without contacting any mail service.
	body["revision"] = 2
	body["viewRoles"] = []string{"clerk"}
	save(danielU, 200)
	_, err := st.Pool.Exec(wp.ctx, `INSERT INTO data_schedule(copy_id,revision,method,frequency,at_local,weekday,ordinal,next_run)
 VALUES($1,3,'email','now','09:00',0,0,$2)`, id, due)
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]int{}
	var retryKey string
	worker.Send = func(_ context.Context, copyID, user, key string) error {
		calls[user]++
		if copyID != id || key == "" {
			t.Fatal("wrong email target")
		}
		if user == rosaU {
			if calls[user] == 1 {
				retryKey = key
				return errors.New("simulated outage")
			}
			if retryKey != key {
				t.Fatal("changed mail idempotency key")
			}
		}
		return nil
	}
	if worker.Tick(wp.ctx, due) == nil || read(danielU).RetryAt == nil {
		t.Fatal("expected retry")
	}
	for _, minutes := range []int{1, 5, 10} {
		if err := worker.Tick(wp.ctx, due.Add(time.Duration(minutes)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if calls[danielU] != 1 || calls[rosaU] != 2 || read(danielU).NextRun != nil || read(rosaU).Delivered == nil {
		t.Fatal("incorrect mail replay")
	}
}

// Only the System Admin's role opens the data binder and its results, which
// the workspace API computes as that account, whoever the browser's
// workspace session belongs to.
func TestDataOpensForTheSystemAdminOnly(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	workspace, err := url.Parse(startAPI(t, wp))
	if err != nil {
		t.Fatal(err)
	}
	admin := configarea.DevAdmin{Replica: wp.replica}
	paths := map[string]int{"data/catalog": 200, "data/schema": 200, "reports/caseload": 200, "reports/nothing": 404, "table-rows?table=court_case&table=app_user": 200}
	site := func(auth configarea.Auth) *http.ServeMux {
		mux := http.NewServeMux()
		if err := dataarea.Mount(mux, st.Pool, auth, "../../ui"); err != nil {
			t.Fatal(err)
		}
		dataarea.MountResults(mux, auth, workspace)
		return mux
	}
	get := func(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/data/api/v1/"+path, nil)
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: rosaU}) // the browser's workspace user
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	mux := site(admin)
	for path, want := range paths {
		rec := get(mux, path)
		if rec.Code != want || len(rec.Result().Cookies()) != 0 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %.200s", path, rec.Code, rec.Body)
		}
	}
	if b := get(mux, "data/catalog").Body.String(); !strings.Contains(b, `"userId":"`+moU+`","userName":"Maren Solvik"`) {
		t.Errorf("signed in as someone else: %.300s", b)
	}
	users, err := admin.Users(wp.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range users {
		if v.UserID == moU {
			continue
		}
		other := site(fixedUser{v})
		for path := range paths {
			if code := get(other, path).Code; code != 403 {
				t.Errorf("%s opens %s: %d", v.Name, path, code)
			}
		}
	}
}

type fixedUser struct{ v configarea.Viewer }

func (f fixedUser) Viewer(*http.Request) (configarea.Viewer, bool) { return f.v, true }
