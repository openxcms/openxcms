package configarea

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxcms/internal/binder"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func repoCatalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load("../../ui/config/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The catalog in the repository is valid, has its three areas, gives the
// primary a WAL limit for each replica, and reads the configuration files
// its file items name.
func TestRepositoryCatalog(t *testing.T) {
	c := repoCatalog(t)
	var areas []string
	for _, a := range c.Areas {
		areas = append(areas, a.ID)
	}
	if strings.Join(areas, ",") != "databases,integrations,files" {
		t.Errorf("areas %v", areas)
	}
	p := c.Item("primary")
	for _, r := range []string{"workspace-replica", "public-replica"} {
		for _, k := range []string{"wal_limit.", "wal_limit_action.", "lag_alert."} {
			if _, ok := p.Setting(k + r); !ok {
				t.Errorf("primary lacks %s%s", k, r)
			}
		}
	}
	if s, _ := p.Setting("wal_limit.public-replica"); s.Label != "WAL retention limit: Public replica" {
		t.Errorf("label %q", s.Label)
	}
	// An item's defaults replace its kind's.
	if s, _ := c.Item("workspace-replica").Setting("uses"); len(s.Default.([]any)) != 3 {
		t.Errorf("workspace replica uses %v", s.Default)
	}
	// Logging never offers statement kinds that would write case data.
	if s, _ := p.Setting("log_statement"); strings.Contains(strings.Join(s.Options, ","), "all") || strings.Contains(strings.Join(s.Options, ","), "mod") {
		t.Errorf("log_statement offers %v", s.Options)
	}
	for _, it := range c.Items() {
		if it.Icon == "" || it.Summary == "" {
			t.Errorf("%s needs an icon and a summary", it.ID)
		}
	}
	// The files area shows the court's configuration files, byte for byte.
	for id, want := range map[string]struct{ file, format string }{
		"clerk-roles":         {"ui/roles/clerk.roles.json", "JSON"},
		"guardianship-packet": {"definitions/forms/1-guardianship.packet.yaml", "YAML"},
		"account-packet":      {"definitions/forms/4-account.packet.yaml", "YAML"},
	} {
		it := c.Item(id)
		if it == nil || !it.IsFile() || it.Area() != "files" || it.File != want.file || it.Format() != want.format {
			t.Errorf("file item %s: %+v", id, it)
			continue
		}
		body, _ := os.ReadFile(filepath.Join("../..", want.file))
		if len(body) == 0 || it.Text() != string(body) {
			t.Errorf("%s does not hold %s", id, want.file)
		}
		if len(it.Sections()) != 0 {
			t.Errorf("file item %s has settings", id)
		}
	}
}

// A file item's file must exist under the catalog's root, and be a file.
func TestFileItemsAreRead(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "conf", "roles"), 0o755)
	os.WriteFile(filepath.Join(dir, "conf", "roles", "a.json"), []byte(`{"roles":{}}`), 0o644)
	write := func(file string) error {
		cat := filepath.Join(dir, "conf", "catalog.yaml")
		os.WriteFile(cat, []byte("brand: {name: N, label: L}\nroot: .\nareas:\n  - id: files\n    label: Files\n    items:\n      - {id: f, file: "+file+", title: F}\n"), 0o644)
		_, err := Load(cat)
		return err
	}
	if err := write("roles/a.json"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"roles/missing.json", "roles"} {
		if err := write(bad); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

func TestBadCatalogs(t *testing.T) {
	base := `brand: {name: N, label: L}
kinds:
  k:
    sections:
      - label: S
        settings:
          - {key: a, label: A, type: number, min: 1, max: 9, default: 5, takes_effect: x}
areas:
  - id: one
    label: One
    items:
      - {id: i, kind: k, title: I}
`
	if _, err := Parse([]byte(base)); err != nil {
		t.Fatalf("the base catalog: %v", err)
	}
	for name, bad := range map[string]string{
		"unknown field":        strings.Replace(base, "title: I", "title: I, colour: red", 1),
		"unknown kind":         strings.Replace(base, "kind: k,", "kind: z,", 1),
		"default out of range": strings.Replace(base, "default: 5", "default: 50", 1),
		"unknown type":         strings.Replace(base, "type: number", "type: colour", 1),
		"no takes_effect":      strings.Replace(base, ", takes_effect: x", "", 1),
		"bad item id":          strings.Replace(base, "id: i,", "id: I_1,", 1),
		"default for nothing":  strings.Replace(base, "title: I}", "title: I, defaults: {b: 1}}", 1),
		"bad fact":             strings.Replace(base, "title: I}", "title: I, facts: [[only]]}", 1),
		"options on number":    strings.Replace(base, "min: 1", "options: [x], min: 1", 1),
		"file with a kind":     strings.Replace(base, "title: I}", "title: I}\n      - {id: f, kind: k, file: a.json, title: F}", 1),
		"file with defaults":   strings.Replace(base, "title: I}", "title: I}\n      - {id: f, file: a.json, title: F, defaults: {a: 2}}", 1),
		"absolute file":        strings.Replace(base, "title: I}", "title: I}\n      - {id: f, file: /etc/passwd, title: F}", 1),
		"file outside root":    strings.Replace(base, "title: I}", "title: I}\n      - {id: f, file: ../a.json, title: F}", 1),
		"unclean file":         strings.Replace(base, "title: I}", "title: I}\n      - {id: f, file: x/../a.json, title: F}", 1),
		"hidden file":          strings.Replace(base, "title: I}", "title: I}\n      - {id: f, file: x/.env, title: F}", 1),
		"absolute root":        strings.Replace(base, "kinds:", "root: /etc\nkinds:", 1),
		"kind named file":      strings.Replace(base, "  k:\n", "  file:\n", 1),
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNormalize(t *testing.T) {
	min, max := 1.0, 100.0
	num := Setting{Key: "n", Type: "number", Min: &min, Max: &max}
	for in, ok := range map[any]bool{float64(5): true, "7": true, float64(0): false, float64(101): false, 2.5: false, "x": false, true: false} {
		if _, err := num.Normalize(in); (err == nil) != ok {
			t.Errorf("number %v: %v", in, err)
		}
	}
	ch := Setting{Key: "c", Type: "choice", Options: []string{"on", "off"}}
	if _, err := ch.Normalize("maybe"); err == nil {
		t.Error("choice accepted maybe")
	}
	many := Setting{Key: "m", Type: "choices", Options: []string{"a", "b", "c"}}
	v, err := many.Normalize([]any{"c", "a", "c"})
	if err != nil || strings.Join(v.([]string), ",") != "a,c" {
		t.Errorf("choices: %v %v", v, err)
	}
	if _, err := many.Normalize([]any{"z"}); err == nil {
		t.Error("choices accepted z")
	}
	u := Setting{Key: "u", Type: "url"}
	for in, ok := range map[string]bool{"": true, "https://efile.example.invalid/ecf": true, "http://x.invalid": false, "https://user:pw@x.invalid": false, "javascript:alert(1)": false} {
		if _, err := u.Normalize(in); (err == nil) != ok {
			t.Errorf("url %q: %v", in, err)
		}
	}
	sr := Setting{Key: "s", Type: "secret_ref"}
	for in, ok := range map[string]bool{"kv/efile/client": true, "env/DEEPSEEK_KEY": true, "": true, "hunter2 with spaces": false, "-x": false} {
		if _, err := sr.Normalize(in); (err == nil) != ok {
			t.Errorf("secret_ref %q: %v", in, err)
		}
	}
	b := Setting{Key: "b", Type: "boolean"}
	if _, err := b.Normalize("true"); err == nil {
		t.Error("boolean accepted a string")
	}
	if _, err := (Setting{Key: "t", Type: "text"}).Normalize(strings.Repeat("x", 501)); err == nil {
		t.Error("text over 500 characters")
	}
}

func TestCron(t *testing.T) {
	for in, ok := range map[string]bool{
		"0 2 * * *": true, "*/15 * * * *": true, "0 1-5 * * 1,3,5": true, "30 3 1 */2 0": true,
		"60 * * * *": false, "* 24 * * *": false, "* * 0 * *": false, "* * * * * *": false, "@daily": false, "a b c d e": false,
	} {
		if err := checkCron(in); (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
}

// The primary shows the one slot limit PostgreSQL applies: the largest of
// the replicas' WAL limits.
func TestDerivedSlotLimit(t *testing.T) {
	p := repoCatalog(t).Item("primary")
	vals := map[string]Value{"wal_limit.workspace-replica": {Value: float64(20480)}, "wal_limit.public-replica": {Value: float64(4096)}}
	d := derived(p, vals)
	if len(d) != 1 || !strings.HasPrefix(d[0][1], "20480 MB") || !strings.Contains(d[0][1], "workspace-replica") {
		t.Errorf("derived %v", d)
	}
	if derived(repoCatalog(t).Item("queue"), vals) != nil {
		t.Error("derived for the queue database")
	}
}

type fakeAuth struct{ v *Viewer }

func (f fakeAuth) Viewer(*http.Request) (Viewer, bool) {
	if f.v == nil {
		return Viewer{}, false
	}
	return *f.v, true
}

func TestServerWithoutADatabase(t *testing.T) {
	cat := repoCatalog(t)
	serve := func(v *Viewer, method, path, ctype, origin, body string) *httptest.ResponseRecorder {
		srv := &Server{Base: "/config", Store: &Store{Catalog: cat}, Auth: fakeAuth{v}, BinderStyles: []byte("/* binder */")}
		h := srv.Handler()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	clerk := &Viewer{UserID: "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11", Name: "Rosa Okafor", Roles: []string{"clerk"}}
	manager := &Viewer{UserID: "2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb", Name: "Maren Solvik", Roles: []string{"system_admin"}}

	// Signed out: the page loads, the configuration does not.
	if w := serve(nil, "GET", "/config/", "", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `src="config.js"`) {
		t.Errorf("page %d", w.Code)
	}
	if w := serve(nil, "GET", "/config/api/catalog", "", "", ""); w.Code != 401 {
		t.Errorf("signed-out catalog %d", w.Code)
	}
	if w := serve(nil, "GET", "/config/api/me", "", "", ""); !strings.Contains(w.Body.String(), `"signedIn":false`) {
		t.Errorf("me %s", w.Body)
	}
	// Other staff, a former deployment manager included, open nothing.
	for _, v := range []*Viewer{clerk, {UserID: clerk.UserID, Roles: []string{"examiner", "deployment_manager"}}} {
		for _, path := range []string{"catalog", "items/primary", "items/clerk-roles"} {
			if w := serve(v, "GET", "/config/api/"+path, "", "", ""); w.Code != 403 {
				t.Errorf("%v reads %s: %d", v.Roles, path, w.Code)
			}
		}
		if w := serve(v, "GET", "/config/api/me", "", "", ""); !strings.Contains(w.Body.String(), `"signedIn":false`) {
			t.Errorf("%v me %s", v.Roles, w.Body)
		}
	}
	// The System Admin sees the catalog; it carries no setting values.
	w := serve(manager, "GET", "/config/api/catalog", "", "", "")
	var out struct {
		Areas []struct {
			Items []map[string]any
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Areas) != 3 || len(out.Areas[0].Items) == 0 {
		t.Fatalf("catalog %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "16384") {
		t.Error("the catalog listing includes values")
	}
	// Only the System Admin saves, and only from the page.
	save := `{"requestId":"r","reason":"because","changes":[]}`
	if w := serve(clerk, "POST", "/config/api/items/primary", "application/json", "", save); w.Code != 403 {
		t.Errorf("clerk save %d", w.Code)
	}
	if w := serve(manager, "POST", "/config/api/items/primary", "text/plain", "", save); w.Code != 403 {
		t.Errorf("save as text/plain %d", w.Code)
	}
	if w := serve(manager, "POST", "/config/api/items/primary", "application/json", "https://elsewhere.invalid", save); w.Code != 403 {
		t.Errorf("cross-site save %d", w.Code)
	}
	if w := serve(manager, "POST", "/config/api/items/nothing", "application/json", "", save); w.Code != 404 {
		t.Errorf("unknown item %d", w.Code)
	}
	// A configuration file is shown read-only, without the database, and
	// never saved here.
	w = serve(manager, "GET", "/config/api/items/clerk-roles", "", "", "")
	var file struct {
		Kind string
		File struct{ Path, Format, Text string }
	}
	roles, _ := os.ReadFile("../../ui/roles/clerk.roles.json")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &file) != nil || file.Kind != FileKind || file.File.Path != "ui/roles/clerk.roles.json" || file.File.Format != "JSON" || file.File.Text != string(roles) {
		t.Errorf("file item %d %.200s", w.Code, w.Body)
	}
	if w := serve(manager, "POST", "/config/api/items/clerk-roles", "application/json", "", save); w.Code != 400 {
		t.Errorf("save to a file %d", w.Code)
	}
	// Headers: a strict content security policy, nothing cached from the API.
	w = serve(manager, "GET", "/config/api/catalog", "", "", "")
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("csp %q", csp)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the API may be cached")
	}
	if w := serve(nil, "GET", "/config/styles.css", "", "", ""); w.Body.String() != "/* binder */" {
		t.Errorf("styles %q", w.Body)
	}
	// There is no user picker.
	if w := serve(nil, "GET", "/config/api/dev/users", "", "", ""); w.Code == 200 {
		t.Error("development users are listed")
	}
}

// The page sets every server text as text, never as markup, and loads no
// script but its own.
func TestPageWritesNoMarkup(t *testing.T) {
	js, err := web.ReadFile("web/config.js")
	if err != nil {
		t.Fatal(err)
	}
	layout := httptest.NewRecorder()
	binder.ServeLayout(layout, nil)
	js = append(js, layout.Body.Bytes()...)
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if strings.Contains(string(js), bad) {
			t.Errorf("configuration scripts use %s", bad)
		}
	}
	html, _ := web.ReadFile("web/index.html")
	if strings.Count(string(html), "<script") != 2 || !strings.Contains(string(html), `<script src="layout.js" defer>`) || !strings.Contains(string(html), `<script src="config.js" defer>`) {
		t.Error("the page loads another script")
	}
}
