package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/api"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/internal/forms"
)

// A person's name in letters that take three bytes makes a caption of more
// than 500 bytes and fewer than 500 characters. Intake takes the filing, so
// the clerk must be able to open the case.
func TestLongAccentedCaptionOpensACase(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	filer, clerk := wp.client(t, base, celia), wp.client(t, base, rosaU)
	mustCommit(t, wp, wp.client(t, base, configManager), map[string]any{"type": "caseType.publish", "requestId": "pub", "target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"},
		"input": map[string]any{"definition": mustJSON(t, "../../definitions/examples/conservatorship-estate.v3.yaml")}})
	packet := wp.packet(t, "GC-PETITION-PACKET")
	p, _ := wp.lib.Packet("GC-PETITION-PACKET")
	i, j := strings.Index(p.Caption, "{"), strings.Index(p.Caption, "}")
	key, name := p.Caption[i+1:j], strings.Repeat("王", 200)
	for _, f := range packet.Forms {
		for _, fd := range wp.lib.Forms[f.Code].AllFields() {
			if fd.Shared == key && !fd.CourtUse {
				f.Values[fd.ID] = forms.Value{Text: name}
			}
		}
	}
	filed := mustCommit(t, wp, filer, map[string]any{"type": "filing.submit", "requestId": "pet", "input": packet})
	opened := mustCommit(t, wp, clerk, map[string]any{"type": "filing.accept", "requestId": "acc", "target": map[string]string{"list": "filing-" + filed["filingId"].(string)}})
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_caption WHERE case_id = $1 AND caption LIKE '%' || $2 || '%' AND octet_length(caption) > 500`, opened["caseId"], name); n != 1 {
		t.Errorf("%d captions hold the whole name", n)
	}
}

// Configuration limits are counted in characters, as they are told.
func TestConfigurationSaveLimits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	st := configStore(t, ctx)
	it := st.Catalog.Item("primary")
	who := configarea.Who{UserID: configManager, Name: "Ñusta Ficticia"}
	const key = "wal_limit.public-replica"
	rev := 0
	save := func(id, reason string, changes ...configarea.Change) error {
		_, err := st.Apply(ctx, it, who, configarea.Save{RequestID: id, Reason: reason, Changes: changes})
		return err
	}
	for reason, ok := range map[string]bool{"字": false, "字字": false, "字字字": true, strings.Repeat("ñ", 500): true, strings.Repeat("ñ", 501): false} {
		rev++
		err := save(uuid.NewString(), reason, configarea.Change{Key: key, Value: float64(5000 + rev), Revision: revisionOf(ctx, st, it, key)})
		var fe *configarea.FieldError
		if (err == nil) != ok || (!ok && (!errors.As(err, &fe) || fe.Key != "reason")) {
			t.Errorf("a reason of %d bytes: %v", len(reason), err)
		}
	}
	current := revisionOf(ctx, st, it, key)
	for name, c := range map[string]struct {
		id      string
		changes []configarea.Change
		field   string
		is      error
	}{
		"no request ID":            {"", nil, "requestId", nil},
		"a request ID of 101":      {strings.Repeat("ñ", 101), nil, "requestId", nil},
		"a setting nobody knows":   {"u", []configarea.Change{{Key: "señal"}}, "señal", nil},
		"the same setting twice":   {"t", []configarea.Change{{Key: key, Value: float64(8192), Revision: current}, {Key: key, Value: float64(4096), Revision: current}}, key, nil},
		"nothing":                  {"n", nil, "", configarea.ErrNoChange},
		"a revision not yet there": {"r", []configarea.Change{{Key: key, Value: float64(8192), Revision: current + 1}}, "", configarea.ErrConflict},
	} {
		err := save(c.id, "Motivo ficticio", c.changes...)
		var fe *configarea.FieldError
		if c.is != nil && !errors.Is(err, c.is) || c.is == nil && (!errors.As(err, &fe) || fe.Key != c.field) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := st.Apply(ctx, it, configarea.Who{UserID: "yo"}, configarea.Save{RequestID: "w", Reason: "Motivo"}); err == nil {
		t.Error("nobody saved a setting")
	}
	eachFailure(t, "read the history", func(ctx context.Context) error { _, err := st.Values(ctx, it); return err })
	eachFailure(t, "save a setting", func(ctx context.Context) error {
		rev++
		_, err := st.Apply(ctx, it, who, configarea.Save{RequestID: uuid.NewString(), Reason: "Motivo", Changes: []configarea.Change{{Key: key, Value: float64(4096 * (1 + rev%7)), Revision: revisionOf(context.Background(), st, it, key)}}})
		if errors.Is(err, configarea.ErrNoChange) {
			return nil
		}
		return err
	})
}

// revisionOf is a setting's current revision.
func revisionOf(ctx context.Context, st *configarea.Store, it *configarea.Item, key string) int {
	v, _ := st.Values(ctx, it)
	return v[key].Revision
}

// The data area, with its schedules running: its files, its two languages,
// and what a saved query or note may be.
func TestDataAreaFilesAndLimits(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO editor_column VALUES ('example_case','id',1,'uuid',false,1)`); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(wp.ctx)
	defer stop()
	mail := &dataarea.Email{Endpoint: "https://mail.example.invalid/send", Token: "ficticia", From: "tribunal@example.test", Origin: "https://court.example.invalid", Replica: wp.replica}
	admin := configarea.DevAdmin{Replica: wp.replica}
	mux := http.NewServeMux()
	if err := dataarea.MountScheduled(ctx, http.NewServeMux(), st.Pool, admin, "../../ui", &dataarea.Email{}); err == nil {
		t.Error("mail with no address was accepted")
	}
	if err := dataarea.MountScheduled(ctx, http.NewServeMux(), st.Pool, admin, "../../nada", nil); err == nil {
		t.Error("a user interface that is not there was accepted")
	}
	if err := dataarea.MountScheduled(ctx, mux, st.Pool, admin, "../../ui", mail); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/data/"+path, strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: moU})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	for path, kind := range map[string]string{"query-worker.js": "text/javascript", "styles.css": "text/css"} {
		w := call("GET", path, nil)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), kind) || w.Body.Len() == 0 {
			t.Errorf("%s: %d %s", path, w.Code, w.Header())
		}
	}
	if p := call("GET", "query-worker.js", nil).Header().Get("Content-Security-Policy"); !strings.Contains(p, "default-src 'none'") {
		t.Errorf("the worker may load anything: %q", p)
	}
	en, es := call("GET", "api/v1/data/catalog", nil), call("GET", "api/v1/data/catalog?lang=es", nil)
	if en.Code != 200 || es.Code != 200 || en.Body.String() == es.Body.String() || !strings.Contains(es.Body.String(), `"email"`) {
		t.Errorf("the catalog in two languages: %d, %d", en.Code, es.Code)
	}
	design := func(name, sql string) int {
		return call("POST", "api/v1/data/designs", map[string]any{"service": "", "source": "example_case", "name": name, "sql": sql, "revision": 0}).Code
	}
	for name, want := range map[string]int{strings.Repeat("ñ", 100): 200, strings.Repeat("ñ", 101): 400, " \u00a0": 400, "x\x00": 400} {
		if code := design(name, "SELECT id FROM example_case"); code != want {
			t.Errorf("a design named with %d bytes: %d, want %d", len(name), code, want)
		}
	}
	note := "SELECT id FROM example_case WHERE '" + strings.Repeat("ñ", 8000) + "' <> ''"
	if code := design("Larga", note); code != 200 {
		t.Errorf("a query of %d bytes and fewer than 8,192 characters: %d", len(note), code)
	}
	if code := design("Más larga", note+strings.Repeat(" ", 300)+"--"); code != 400 {
		t.Errorf("a query of more: %d", code)
	}
	for _, a := range []map[string]string{{"object": "", "key": "a"}, {"object": "x", "key": " "}, {"object": strings.Repeat("x", 257), "key": "a"}, {"object": "x", "key": "a", "value": strings.Repeat("x", 2001)}} {
		if code := call("POST", "api/v1/data/attributes", a).Code; code != 400 {
			t.Errorf("attribute %.60v: %d", a, code)
		}
	}
}

// Delivering a scheduled result, with each query failing in turn: the
// failure is reported and the occurrence is delivered later, once.
func TestSchedulesSurviveAnyFailedQuery(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	const copyID = "5d0e9a37-6c1b-4f28-8e5a-9b3c7d1f2a46"
	if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO report_copy(copy_id,revision,owner_id,template,name,initial_view,figures,charts,columns_shown,view_roles,edit_roles,changed_by,request_id,request_digest,listing_sql)
 VALUES ($1,1,$2,'caseload','Diario ñ','dashboard','{}','{}','{}','{judge}','{}',$2,gen_random_uuid(),'','')`, copyID, moU); err != nil {
		t.Fatal(err)
	}
	sent := 0
	due := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	for _, method := range []string{"binder", "email"} {
		if _, err := st.Pool.Exec(wp.ctx, `TRUNCATE data_schedule CASCADE`); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(wp.ctx, `INSERT INTO data_schedule(copy_id,revision,method,frequency,at_local,weekday,ordinal,next_run) VALUES($1,1,$2,'daily','09:00',0,0,$3)`, copyID, method, due); err != nil {
			t.Fatal(err)
		}
		w := dataarea.Scheduler{Pool: st.Pool, Staff: configarea.DevAdmin{Replica: wp.replica}, Zone: time.UTC, Send: func(context.Context, string, string, string) error { sent++; return nil }}
		now := due
		eachFailure(t, "deliver by "+method, func(ctx context.Context) error {
			now = now.AddDate(0, 0, 1)
			return w.Tick(ctx, now)
		})
	}
	if sent == 0 {
		t.Error("nothing was mailed")
	}
}
