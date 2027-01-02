package api

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"net/url"
	"openxcms/internal/store"
	"slices"
	"strings"
	"testing"
	"time"

	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/objstore"
	"openxcms/internal/uigen"
	"openxcms/ui/specs"
)

func TestWorkQueueRow(t *testing.T) {
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	var opens, other *forms.Packet
	for _, p := range lib.Packets {
		if p.Opens != nil {
			opens = p
		} else {
			other = p
		}
	}
	if opens == nil || other == nil {
		t.Fatal("the examples need a packet that opens a case and one that does not")
	}
	s := &Server{cfg: Config{Forms: lib}}
	at := time.Date(2027, 3, 16, 9, 0, 0, 0, time.UTC)
	clerk, filer := viewer{ID: "c", Roles: []string{"clerk"}}, viewer{ID: "f"}
	restricted := viewer{ID: "r", Roles: []string{intake.RestrictedRole}}
	base := filingRow{ID: "1", Receipt: "R-ñ", Caption: "Estate of “O'Neil”", Packet: opens.Code, Status: "received", ReceivedAt: at, VisibleForms: 2}
	for _, tc := range []struct {
		name   string
		v      viewer
		change func(*filingRow)
		want   map[string]any
	}{
		{"new, for a clerk", clerk, func(*filingRow) {}, map[string]any{"status": "awaiting_review", "issueState": "ready", "assignmentState": "ready", "isNew": true,
			"summary": "Court forms page, 2 forms. Receipt R-ñ.", "caseNumber": "No case number yet", "title": opens.Title, "due": "2027-03-16"}},
		{"for its filer", filer, func(*filingRow) {}, map[string]any{"issueState": "", "assignmentState": ""}},
		{"one attachment", clerk, func(f *filingRow) { f.Attachments = 1 }, map[string]any{"summary": "Court forms page, 2 forms and 1 attachment. Receipt R-ñ."}},
		{"several attachments", clerk, func(f *filingRow) { f.Attachments = 12 }, map[string]any{"summary": "Court forms page, 2 forms and 12 attachments. Receipt R-ñ."}},
		{"already issued", clerk, func(f *filingRow) { f.Issued, f.CaseNumber = true, "GC-7" }, map[string]any{"issueState": "issued", "isNew": false, "caseNumber": "GC-7", "assignmentState": ""}},
		{"returned", clerk, func(f *filingRow) { f.Status = "returned" }, map[string]any{"status": "returned", "issueState": "", "isNew": false}},
		{"no case to open", clerk, func(f *filingRow) { f.Packet = other.Code }, map[string]any{"assignmentState": "", "title": other.Title}},
		{"a packet the court dropped", clerk, func(f *filingRow) { f.Packet = "GONE-ñ" }, map[string]any{"assignmentState": "", "title": "GONE-ñ"}},
		{"confidential, for the role that may", restricted, func(f *filingRow) { f.Confidential = true }, map[string]any{"issueState": "ready"}},
		{"confidential, for a role that may not", viewer{ID: "x", Roles: []string{"observer"}}, func(f *filingRow) { f.Confidential = true }, map[string]any{"issueState": ""}},
	} {
		f := base
		tc.change(&f)
		got := s.row(tc.v, f)
		for k, want := range tc.want {
			if got[k] != want {
				t.Errorf("%s: %s = %v, want %v", tc.name, k, got[k], want)
			}
		}
	}
}

func TestViewerInQueries(t *testing.T) {
	if (viewer{ID: "a"}).staff() || !(viewer{ID: "a", Roles: []string{"observer"}}).staff() {
		t.Error("staff are those with a role")
	}
	args := caseFilters{judge: "O'Neil; --", county: "Ñuble"}.args(viewer{ID: "u", Roles: []string{intake.RestrictedRole}})
	if len(args) != 8 || args[0] != "u" || args[1] != true || args[2] != true || args[3] != nil && args[3] != "" || args[5] != "O'Neil; --" || args[6] != "Ñuble" {
		t.Errorf("%#v", args)
	}
	if (recordRef{}).visible() || !(recordRef{Kind: "case"}).visible() {
		t.Error("only a record that was found is visible")
	}
}

func TestOldConflictsAreDropped(t *testing.T) {
	now := time.Now()
	s := &Server{conflicts: map[string]conflict{"old": {at: now.Add(-conflictTTL - time.Second)}, "new": {at: now}, "nearly": {at: now.Add(-conflictTTL + time.Minute)}}}
	s.pruneConflictsLocked()
	if _, old := s.conflicts["old"]; old || len(s.conflicts) != 2 {
		t.Errorf("%v", s.conflicts)
	}
}

func TestUploadAnswer(t *testing.T) {
	got := asUpload(objstore.Upload{ID: "ID", Name: "año.pdf", MediaType: "application/pdf", Size: 1 << 40, SHA256: "ab"})
	if got.UploadID != "ID" || got.Name != "año.pdf" || got.MediaType != "application/pdf" || got.Size != 1<<40 || got.SHA256 != "ab" {
		t.Errorf("%+v", got)
	}
}

func TestCapturedAnswer(t *testing.T) {
	a := &answer{}
	var _ http.ResponseWriter = a
	a.WriteHeader(http.StatusTeapot)
	n, err := a.Write([]byte("ñ"))
	if a.code != http.StatusTeapot || n != 2 || err != nil || a.body.String() != "ñ" {
		t.Errorf("%d %q", a.code, a.body.String())
	}
}

func TestRolesAndViewsOfUserAdmin(t *testing.T) {
	if !builtIn("clerk") || builtIn("Clerk") || builtIn("") {
		t.Error("the wrong built-in roles")
	}
	before := orderedViews()
	specs.Workspace.Views["aaHidden"] = uigen.View{Label: "Off the rail"}
	defer delete(specs.Workspace.Views, "aaHidden")
	after := orderedViews()
	if len(after) != len(before)+1 || !slices.Contains(after, "aaHidden") || after[0] != before[0] {
		t.Errorf("%v", after)
	}
}

// signedOut is a sign-in with nobody signed in.
type signedOut struct{ SignIn }

func (signedOut) User(*http.Request) string         { return "" }
func (signedOut) Who(*http.Request) (string, error) { return "", nil }
func (signedOut) SameOrigin(*http.Request) bool     { return true }
func (signedOut) Routes(m *http.ServeMux, b string) {
	m.HandleFunc("GET "+b+"/auth/signin", http.NotFound)
}

// Every route is served, and without a session each one but the public
// pages asks the caller to sign in before it touches any database: this
// server has none, so a read would crash the test.
func TestEveryRouteAsksForSignIn(t *testing.T) {
	s := New(Config{Base: "/workspace", Auth: signedOut{}, Judges: &store.Annotation{}})
	n := 0
	for _, route := range apiRoutes(t) {
		method, path, _ := strings.Cut(route, " ")
		r := httptest.NewRequest(method, "/workspace/api/v1"+strings.ReplaceAll(path, "{}", "%C3%B1-1"), strings.NewReader("{}"))
		if _, pattern := s.mux.Handler(r); pattern == "" || pattern == "/" {
			t.Errorf("%s is not served", route)
		}
		if strings.HasPrefix(path, "/public/") {
			continue
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `/workspace/api/v1/auth/signin`) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", route, w.Code, w.Body)
		}
		n++
	}
	if n < 40 {
		t.Errorf("only %d routes tried", n)
	}
	// The development user switcher never sits beside a real sign-in.
	w := httptest.NewRecorder()
	if s.ServeHTTP(w, httptest.NewRequest("GET", "/workspace/api/v1/dev/users", nil)); w.Code != http.StatusNotFound {
		t.Errorf("dev users: %d", w.Code)
	}
}

func TestDevelopmentRoutes(t *testing.T) {
	standIn, _ := url.Parse("http://127.0.0.1:1")
	s := New(Config{Base: "/workspace", Auth: plainAuth{}, Fallback: standIn})
	for _, r := range []*http.Request{httptest.NewRequest("GET", "/workspace/api/v1/dev/users", nil), httptest.NewRequest("POST", "/workspace/api/v1/dev/session", nil)} {
		if _, pattern := s.mux.Handler(r); !strings.Contains(pattern, "/dev/") {
			t.Errorf("%s goes to %q", r.URL, pattern)
		}
	}
	bare := New(Config{Base: "/workspace", Auth: plainAuth{}})
	if _, pattern := bare.mux.Handler(httptest.NewRequest("GET", "/workspace/api/v1/dev/users", nil)); pattern != "" {
		t.Errorf("without a stand-in, the user switcher is still served at %q", pattern)
	}
}

type plainAuth struct{}

func (plainAuth) User(*http.Request) string { return "" }

// A query that could not start is reported as failed, not as no rows.
func TestFailedQueryIsNotNoRows(t *testing.T) {
	why := errors.New("the replica is away ñ")
	rows := errRows{why}
	if _, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string]); !errors.Is(err, why) || errors.Is(err, pgx.ErrNoRows) {
		t.Error(err)
	}
	if v, err := rows.Values(); v != nil || err != why || rows.Next() || rows.Scan() != why || rows.RawValues() != nil || rows.Conn() != nil || rows.FieldDescriptions() != nil || rows.CommandTag().RowsAffected() != 0 {
		t.Error("a failed query gave something")
	}
	rows.Close()
}
