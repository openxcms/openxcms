package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openxcms/internal/api"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
)

type integrationState struct {
	Parts map[string]struct {
		Revision int
		Body     map[string]any
	}
	NextRun *time.Time
	Attempt int
	Runs    []struct {
		Due, Started time.Time
		Attempt      int
		Succeeded    bool
		Problem      string
		Simulated    bool
	}
}

// Publishing an integration's parts, who may, and what its schedule then does.
func TestIntegrationPages(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	mux := http.NewServeMux()
	if err := dataarea.Mount(mux, st.Pool, severalAdmins{configarea.DevAdmin{Replica: wp.replica}}, "../../ui"); err != nil {
		t.Fatal(err)
	}
	pages := sweepAll(t, mux)
	call := func(user, path, body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "/data/api/v1/data/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		}
		rec := httptest.NewRecorder()
		pages.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s %s: %d, want %d: %s", method, path, body, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	get := func(path string) (s integrationState) {
		t.Helper()
		if err := json.Unmarshal([]byte(call(rosaU, path, "", 200)), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	const jail = "integrations/jail/outgoing"
	target := `{"revision":0,"body":{"organization":"Example Jail","contact":"","email":"","mechanism":"sftp","host":"sftp.example.invalid","port":22,"path":"/in","username":"court","credential":"kv/demo/jail"}}`
	call("", jail, "", 401)
	call(fiscalU, jail, "", 403)
	call("", jail+"/party", target, 401)
	call(fiscalU, jail+"/party", target, 403)
	if s := get(jail); s.NextRun != nil || len(s.Runs) != 0 || s.Parts["party"].Revision != 0 || len(s.Parts) != 3 {
		t.Fatalf("new integration: %+v", s)
	}
	// Only the directions in the catalog exist.
	call(rosaU, "integrations/mail/outgoing", "", 200)
	for _, path := range []string{"integrations/mail/incoming", "integrations/primary/outgoing", "integrations/jail/sideways", "integrations/nothing/outgoing", "integrations/" + rosaU + "/outgoing"} {
		call(rosaU, path, "", 404)
		call(rosaU, path+"/party", target, 404)
	}
	call(rosaU, jail+"/analytics", target, 404)

	// Each publish is a new revision over the one the editor had.
	call(rosaU, jail+"/party", target, 200)
	call(rosaU, jail+"/party", target, 409)
	if s := get(jail); s.Parts["party"].Revision != 1 || s.Parts["party"].Body["host"] != "sftp.example.invalid" {
		t.Fatalf("published: %+v", s)
	}
	if s := get("integrations/jail/incoming"); s.Parts["party"].Revision != 0 {
		t.Fatal("the other direction changed")
	}
	if got := call(rosaU, jail+"/party", strings.Replace(target, `"host":"sftp.example.invalid"`, `"host":""`, 1), 400); !strings.Contains(got, `"field":"host"`) {
		t.Fatalf("refusal: %s", got)
	}
	call(rosaU, jail+"/party", strings.Replace(target, `"port"`, `"password":"x","port"`, 1), 400)

	call(rosaU, jail+"/definition", `{"revision":0,"body":{"source":"caseload","sql":"SELECT caseNumber FROM caseload"}}`, 200)
	for field, body := range map[string]string{
		"sql": `{"source":"caseload","sql":"DELETE FROM caseload"}`, "source": `{"source":"nothing","sql":"SELECT 1"}`,
	} {
		if got := call(rosaU, jail+"/definition", `{"revision":1,"body":`+body+`}`, 400); !strings.Contains(got, `"field":"`+field+`"`) {
			t.Errorf("%s: %s", field, got)
		}
	}
	call(rosaU, "integrations/jail/incoming/definition", `{"revision":0,"body":{"process":"custody.booking"}}`, 200)
	call(rosaU, "integrations/jail/incoming/definition", `{"revision":1,"body":{"source":"caseload","sql":"SELECT 1"}}`, 400)

	// A run that fails repeats after 5, then 10 minutes, and then waits for
	// the next scheduled time.
	call(rosaU, jail+"/schedule", `{"revision":0,"body":{"frequency":"hourly","at":"00:15","weekday":0,"ordinal":0,"retry":true,"attempts":3,"wait":5,"backoff":true}}`, 200)
	s := get(jail)
	if s.NextRun == nil || s.NextRun.Minute() != 15 || s.Attempt != 1 {
		t.Fatalf("scheduled: %+v", s)
	}
	due := *s.NextRun
	works := map[int]bool{}
	runs := dataarea.Runs{Pool: st.Pool, Zone: time.UTC, Simulated: true, Run: func(id, direction string, _ time.Time, attempt int) dataarea.Result {
		if id != "jail" || direction != "outgoing" {
			t.Errorf("ran %s %s", id, direction)
		}
		if works[attempt] {
			return dataarea.Result{Took: time.Second, Records: 7}
		}
		return dataarea.Result{Took: time.Second, Problem: "timeout"}
	}}
	tick := func(at time.Time, wantRuns int, wantNext time.Time) {
		t.Helper()
		if err := runs.Tick(wp.ctx, at); err != nil {
			t.Fatal(err)
		}
		if s = get(jail); len(s.Runs) != wantRuns || s.NextRun == nil || !s.NextRun.Equal(wantNext) {
			t.Fatalf("at %v: %d runs, next %v, want %d and %v", at, len(s.Runs), s.NextRun, wantRuns, wantNext)
		}
	}
	tick(due.Add(-time.Second), 0, due)
	tick(due, 1, due.Add(5*time.Minute+time.Second))
	second := due.Add(5*time.Minute + time.Second)
	tick(second.Add(-time.Second), 1, second)
	tick(second, 2, second.Add(10*time.Minute+time.Second))
	third := second.Add(10*time.Minute + time.Second)
	tick(third, 3, due.Add(time.Hour))
	if s.Runs[0].Attempt != 3 || s.Runs[0].Succeeded || s.Runs[0].Problem != "timeout" || !s.Runs[2].Due.Equal(due) || !s.Runs[0].Simulated {
		t.Fatalf("runs: %+v", s.Runs)
	}
	works[2] = true
	tick(due.Add(time.Hour), 4, due.Add(time.Hour+5*time.Minute+time.Second))
	tick(due.Add(time.Hour+5*time.Minute+time.Second), 5, due.Add(2*time.Hour))
	if !s.Runs[0].Succeeded {
		t.Fatal("a repeat that works ends the run")
	}

	// A retired service waits, and Off stops the schedule.
	if _, err := st.Pool.Exec(wp.ctx, `UPDATE config_item SET retired_at=now() WHERE item_id='jail'`); err != nil {
		t.Fatal(err)
	}
	call(rosaU, jail, "", 404)
	if err := runs.Tick(wp.ctx, due.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(wp.ctx, `UPDATE config_item SET retired_at=NULL WHERE item_id='jail'`); err != nil {
		t.Fatal(err)
	}
	if s = get(jail); len(s.Runs) != 5 {
		t.Fatal("a retired integration ran")
	}
	// So does a direction the catalog no longer lists.
	if _, err := st.Pool.Exec(wp.ctx, `UPDATE config_item SET directions='{incoming}' WHERE item_id='jail'`); err != nil {
		t.Fatal(err)
	}
	if err := runs.Tick(wp.ctx, due.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(wp.ctx, `UPDATE config_item SET directions='{incoming,outgoing}' WHERE item_id='jail'`); err != nil {
		t.Fatal(err)
	}
	if s = get(jail); len(s.Runs) != 5 {
		t.Fatal("a removed direction ran")
	}
	call(rosaU, jail+"/schedule", `{"revision":1,"body":{"frequency":"off","at":"","weekday":0,"ordinal":0,"retry":false,"attempts":1,"wait":0,"backoff":false}}`, 200)
	if s = get(jail); s.NextRun != nil {
		t.Fatal("still scheduled")
	}

	// An extract saved on its own follows its sharing: a viewer cannot publish.
	raw, _ := json.Marshal(map[string]any{
		"requestId": "7b1f0c52-3a4d-4c8e-9f60-5d2e8a7c1b34", "revision": 0, "adminCreate": true, "integration": "jail", "name": "Example extract", "mode": "listing",
		"sql": "SELECT caseNumber FROM caseload", "columns": []string{"{caseNumber}"}, "figures": []string{}, "charts": []string{},
		"viewRoles": []string{}, "editRoles": []string{},
	})
	var saved struct{ ID string }
	if err := json.Unmarshal([]byte(call(rosaU, "caseload/clone", string(bytes.TrimSpace(raw)), 200)), &saved); err != nil {
		t.Fatal(err)
	}
	extract := "integrations/" + saved.ID + "/outgoing"
	call(rosaU, extract+"/party", target, 200)
	call(rosaU, extract+"/definition", `{"revision":0,"body":{"source":"caseload","sql":"SELECT 1"}}`, 404)
	call(rosaU, "integrations/"+saved.ID+"/incoming", "", 404)
	call(danielU, extract, "", 404)
	call(danielU, extract+"/party", target, 404)

	// A copy whose owner is no longer a System Admin passes to one, with its
	// grants and without its schedule.
	if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO report_copy(copy_id,revision,owner_id,template,name,initial_view,figures,charts,columns_shown,view_roles,edit_roles,changed_by,request_id,request_digest,listing_sql,backlinks)
 SELECT $1,1,$2::uuid,template,'Left behind',initial_view,figures,charts,columns_shown,'{judge}','{}',$2::uuid,gen_random_uuid(),'',listing_sql,backlinks FROM report_copy WHERE copy_id=$3`,
		"5d0e9a37-6c1b-4f28-8e5a-9b3c7d1f2a46", fiscalU, saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO data_schedule(copy_id,revision,method,frequency,at_local,weekday,ordinal,next_run) VALUES($1,1,'binder','daily','09:00',0,0,$2)`, "5d0e9a37-6c1b-4f28-8e5a-9b3c7d1f2a46", due); err != nil {
		t.Fatal(err)
	}
	staff := configarea.DevAdmin{Replica: wp.replica} // Mo is the only System Admin
	worker := dataarea.Scheduler{Pool: st.Pool, Staff: staff, Zone: time.UTC}
	for range 2 {
		if err := worker.Tick(wp.ctx, due); err != nil {
			t.Fatal(err)
		}
	}
	var owner, name string
	var revision, grants, scheduled int
	if err := st.Pool.QueryRow(wp.ctx, `SELECT owner_id::text,name,revision,cardinality(view_roles),(SELECT count(*) FROM data_schedule d WHERE d.copy_id=c.copy_id AND d.revision=c.revision)
 FROM report_copy c WHERE copy_id=$1 ORDER BY revision DESC LIMIT 1`, "5d0e9a37-6c1b-4f28-8e5a-9b3c7d1f2a46").Scan(&owner, &name, &revision, &grants, &scheduled); err != nil {
		t.Fatal(err)
	}
	if owner != moU || name != "Left behind" || revision != 2 || grants != 1 || scheduled != 0 {
		t.Fatalf("adopted: %s %q revision %d grants %d scheduled %d", owner, name, revision, grants, scheduled)
	}

	// The example setup fills only what nobody has published.
	now := time.Now()
	for range 2 {
		if err := dataarea.Demo(wp.ctx, st.Pool, time.UTC, now); err != nil {
			t.Fatal(err)
		}
	}
	if s = get(jail); len(s.Runs) != 5 || s.Parts["party"].Body["organization"] != "Example Jail" {
		t.Fatal("the example replaced published parts")
	}
	if s = get("integrations/efiling/incoming"); len(s.Runs) < 300 || s.NextRun == nil || !s.NextRun.After(now) || s.Parts["definition"].Body["process"] != "filing.submit" {
		t.Fatalf("example: %d runs", len(s.Runs))
	}
	// An example's own query is brought up to date, one a person published is not.
	const history = "integrations/criminal-history/outgoing"
	full := get(history).Parts["definition"]
	if sql, _ := full.Body["sql"].(string); full.Revision != 1 || !strings.Contains(sql, "JOIN case_number") {
		t.Fatalf("example query: %+v", full)
	}
	for i, by := range []string{"00000000-0000-0000-0000-000000000000", moU} {
		if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO integration_revision VALUES ('criminal-history','outgoing','definition',$1,'{"source":"criminal_count","sql":"SELECT number FROM criminal_count;"}',$2,now())`, 2+2*i, by); err != nil {
			t.Fatal(err)
		}
		if err := dataarea.Demo(wp.ctx, st.Pool, time.UTC, now); err != nil {
			t.Fatal(err)
		}
		if got := get(history).Parts["definition"].Revision; got != []int{3, 4}[i] {
			t.Fatalf("after %s published: revision %d", by, got)
		}
	}
}
