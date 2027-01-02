package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/api"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
)

// Publishing a built-in report changes it for every admin, keeps its name,
// and leaves copies and new reports alone (ADR 0058).
func TestPublishOriginalReport(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	mux := http.NewServeMux()
	auth := severalAdmins{configarea.DevAdmin{Replica: wp.replica}}
	if err := dataarea.Mount(mux, st.Pool, auth, "../../ui"); err != nil {
		t.Fatal(err)
	}
	pages := sweepAll(t, mux)
	post := func(user, id string, revision int, change map[string]any, want int) string {
		t.Helper()
		body := map[string]any{
			"requestId": uuid.NewString(), "revision": revision, "name": "Anything", "mode": "listing",
			"columns": []string{"{caseNumber}"}, "figures": []string{"{stats.active|number}"}, "charts": []string{},
			"viewRoles": []string{}, "editRoles": []string{}, "sql": "SELECT caseNumber FROM caseload LIMIT 3",
		}
		for k, v := range change {
			body[k] = v
		}
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/data/api/v1/data/"+id, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		w := httptest.NewRecorder()
		pages.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s at %d: status %d, want %d", id, revision, w.Code, want)
		}
		var saved struct{ ID string }
		_ = json.Unmarshal(w.Body.Bytes(), &saved)
		return saved.ID
	}
	catalog := func(user string) (cat struct{ Copies, Originals []dataarea.Copy }) {
		t.Helper()
		r := httptest.NewRequest("GET", "/data/api/v1/data/catalog", nil)
		r.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		w := httptest.NewRecorder()
		pages.ServeHTTP(w, r)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &cat) != nil {
			t.Fatalf("catalog %d", w.Code)
		}
		return cat
	}

	post(fiscalU, "caseload", 0, nil, 403)
	post(rosaU, "caseload", 1, nil, 409)
	for name, value := range map[string]any{
		"viewRoles": []string{"clerk"}, "integration": "@custom",
		"schedule": dataarea.Schedule{Method: "binder", Frequency: "daily", At: "09:00", Weekday: 1, Ordinal: 1},
	} {
		post(rosaU, "caseload", 0, map[string]any{name: value}, 400)
	}
	stored := post(rosaU, "caseload", 0, nil, 200)
	post(danielU, "caseload", 0, nil, 409) // Rosa published first
	post(danielU, "caseload", 1, map[string]any{"mode": "dashboard"}, 200)
	for _, user := range []string{rosaU, danielU} {
		cat := catalog(user)
		if len(cat.Copies) != 0 || len(cat.Originals) != 1 {
			t.Fatalf("%d copies, %d originals", len(cat.Copies), len(cat.Originals))
		}
		if o := cat.Originals[0]; o.ID != "caseload" || o.Name != "Active caseload" || o.Revision != 2 || o.Mode != "dashboard" || !o.CanEdit {
			t.Fatalf("original %+v", o)
		}
	}
	// Its stored ID is no way around those rules.
	post(rosaU, stored, 2, nil, 404)
	post(rosaU, stored+"/clone", 2, nil, 404)
	// A clone takes the published version or, for a new report, the standard one.
	post(rosaU, "caseload/clone", 1, map[string]any{"name": "Stale"}, 409)
	post(rosaU, "caseload/clone", 2, map[string]any{"name": "Cloned"}, 200)
	post(rosaU, "caseload/clone", 0, map[string]any{"name": "New", "adminCreate": true}, 200)
	// Its publisher leaving does not add a revision to it.
	if err := (dataarea.Scheduler{Pool: st.Pool, Staff: onlyAdmin{auth, danielU}, Zone: time.UTC}).Tick(wp.ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if cat := catalog(danielU); cat.Originals[0].Revision != 2 || len(cat.Copies) != 2 {
		t.Fatalf("after adoption: %+v", cat)
	}
}

// onlyAdmin lists one user as staff.
type onlyAdmin struct {
	severalAdmins
	user string
}

func (a onlyAdmin) Users(ctx context.Context) ([]configarea.Viewer, error) {
	users, err := a.severalAdmins.Users(ctx)
	return slices.DeleteFunc(users, func(v configarea.Viewer) bool { return v.UserID != a.user }), err
}
