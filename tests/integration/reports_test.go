package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"openxcms/internal/api"
	"openxcms/internal/devdata"
	"openxcms/internal/devserver"
	"openxcms/internal/reports"
	"openxcms/internal/store"
	"openxcms/internal/uigen"
)

// rowCases are the case IDs of a report's rows.
func rowCases(res reports.Result) []string {
	var out []string
	for _, r := range res.Rows {
		if id, ok := r["caseId"].(string); ok {
			out = append(out, id)
		}
	}
	return out
}

// Reports read the write path's cases from the replica, by the same
// disclosure rule as every read: staff count a case opened through the
// engine, a sealed case is counted with its caption masked for those who
// may see it and not at all for those who may not, and outside users run
// no reports.
func TestReportsReadTheReplicaUnderDisclosure(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	wp.apiNow = func() time.Time { return pacific("2027-03-16 12:00") }
	base := startAPI(t, wp)
	clerk, examiner, attorney := wp.client(t, base, rosaU), wp.client(t, base, danielU), wp.client(t, base, marcus)
	caseID, _ := accessCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")

	var res reports.Result
	if code := clerk.do("GET", "/reports/caseload", "", nil, &res); code != 200 {
		t.Fatalf("clerk caseload: HTTP %d", code)
	}
	if res.ReplayLSN == "" {
		t.Fatal("missing report replay position")
	}
	if res.Total != 1 || !slices.Contains(rowCases(res), caseID) || res.Rows[0]["practice"] != "Guardianship and conservatorship" {
		t.Fatalf("caseload %+v", res)
	}
	if code := clerk.do("GET", "/reports/guardianship", "", nil, &res); code != 200 || res.Stats["active"].(float64) != 1 {
		t.Fatalf("guardianship %d %+v", code, res.Stats)
	}
	if code := clerk.do("GET", "/reports/filings", "", nil, &res); code != 200 || res.Stats["last12"].(float64) != 1 {
		t.Fatalf("filings %d %+v", code, res.Stats)
	}
	if code := attorney.do("GET", "/reports/caseload", "", nil, nil); code != 403 {
		t.Errorf("an attorney ran a report: HTTP %d", code)
	}
	for path, want := range map[string]int{"/reports/nope": 404, "/reports/caseload?rows=all": 200, "/reports/caseload?rows=10001": 400} {
		if code := clerk.do("GET", path, "", nil, nil); code != want {
			t.Errorf("GET %s: HTTP %d, want %d", path, code, want)
		}
	}

	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "rep-seal", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of February 1, 2027"}})
	if code := clerk.do("GET", "/reports/caseload", "", nil, &res); code != 200 || res.Total != 1 || res.Rows[0]["caption"] != "Sealed case" {
		t.Fatalf("the clerk's sealed case: %d %+v", code, res.Rows)
	}
	if code := examiner.do("GET", "/reports/caseload", "", nil, &res); code != 200 || res.Total != 0 || res.Stats["active"].(float64) != 0 {
		t.Fatalf("the examiner counts a case sealed from them: %d %+v", code, res.Stats)
	}
}

// In development the API counts the stand-in's generated cases with the
// write path's: one report over both, not two added together.
func TestReportsMergeTheStandInsCases(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	wp.apiNow = func() time.Time { return pacific("2027-03-16 12:00") }
	raw, err := os.ReadFile("../../ui/preview/clerk.preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var preview map[string]json.RawMessage
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	spec, err := uigen.Load("../../ui/specs/clerk.ui.yaml")
	if err != nil {
		t.Fatal(err)
	}
	roles, err := uigen.LoadRoles("../../ui/roles/clerk.roles.json")
	if err != nil {
		t.Fatal(err)
	}
	stand, err := devserver.New(devserver.Config{Preview: preview, Data: devdata.Generate(7, 300), Spec: spec, Roles: roles})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(stand.Handler())
	t.Cleanup(hs.Close)
	fallback, _ := url.Parse(hs.URL)
	base := startAPIWith(t, wp, fallback)
	clerk := wp.client(t, base, rosaU)
	caseID, _ := accessCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")

	var facts reports.Facts
	if code := clerk.do("GET", "/dev/report-facts", "", nil, &facts); code != 200 || len(facts.Cases) == 0 {
		t.Fatalf("stand-in facts %d: %d cases", code, len(facts.Cases))
	}
	var res reports.Result
	if code := clerk.do("GET", "/reports/caseload?rows=all", "", nil, &res); code != 200 {
		t.Fatalf("caseload: HTTP %d", code)
	}
	ids := rowCases(res)
	if !slices.Contains(ids, caseID) {
		t.Fatal("the write path's case is not counted")
	}
	generated := 0
	for _, c := range facts.Cases {
		if slices.Contains(ids, c.ID) {
			generated++
		}
	}
	if generated == 0 || res.Total != generated+1 {
		t.Fatalf("caseload counts %d: %d generated cases and the write path's", res.Total, generated)
	}
}

// With the reporting pool offline, an ordinary report must fail without
// loading the workspace pool. An explicit consistency token routes there.
func TestReportReplicaSelection(t *testing.T) {
	wp := newWritePath(t)
	wp.waitReplica(t, "")
	reporting, err := store.OpenReplica(wp.ctx, os.Getenv("OPENXCMS_TEST_REPLICA_URL"), store.Options{SearchPath: wp.schema + ", public"})
	if err != nil {
		t.Fatal(err)
	}
	reporting.Pool.Close()
	srv := api.New(api.Config{Queue: wp.queue, Replica: wp.replica, Reporting: reporting, Auth: api.DevSessions{Replica: wp.replica}})
	for token, want := range map[string]int{"": http.StatusServiceUnavailable, "0/1": http.StatusOK} {
		req := httptest.NewRequest("GET", "/api/v1/reports/caseload", nil)
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: rosaU})
		req.Header.Set("X-Consistency-Token", token)
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, req)
		if res.Code != want {
			t.Errorf("token %q got HTTP %d, want %d", token, res.Code, want)
		}
	}
}
