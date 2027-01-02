package portal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func example(t *testing.T) *Spec {
	t.Helper()
	s, err := Load("../../ui/portal/portal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var reConfig = regexp.MustCompile(`<script id="portal-config" type="application/json">(.*?)</script>`)

func config(t *testing.T, page string) map[string]any {
	t.Helper()
	m := reConfig.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no portal-config")
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(m[1]), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestGenerateExample(t *testing.T) {
	files, err := Generate(example(t), Options{APIBase: "/workspace", HomeHref: "/demo/"})
	if err != nil {
		t.Fatal(err)
	}
	index, advanced := string(files["index.html"]), string(files["advanced/index.html"])
	for _, want := range []string{
		`<span class="state">Riverside State</span> <span class="title">Court Public Access Portal</span>`,
		`<input id="q" name="q" type="search"`,
		`<button class="btn primary" type="submit">Search</button>`,
		`<a class="advanced-link" href="advanced/">Advanced Search</a>`,
		`role="listbox"`,
		`<a class="foot-brand" href="/demo/">`, // OPEN x CMS in the footer
		`<link rel="stylesheet" href="portal.css?v=`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html is missing %s", want)
		}
	}
	for _, want := range []string{
		`<select id="a-type" name="type"><option value="case">Case</option><option value="party">Party</option><option value="hearing">Hearing</option><option value="po">PO #</option></select>`,
		`<input id="a-from" name="filedFrom" type="date">`,
		`<input id="a-to" name="filedTo" type="date">`,
		`<select id="a-county" name="county"><option value="">All counties</option></select>`,
		`<label for="a-q">Search text</label>`,
		`href="../portal.css?v=`,
	} {
		if !strings.Contains(advanced, want) {
			t.Errorf("advanced/index.html is missing %s", want)
		}
	}
	if strings.Contains(advanced, "advanced-link") {
		t.Error("advanced search links back to the basic search")
	}
	// The product name is only in the footer and the title, not the head.
	head := index[strings.Index(index, "<header"):strings.Index(index, "</header>")]
	if strings.Contains(head, "OPEN x CMS") {
		t.Error("OPEN x CMS is in the page head")
	}
	cfg := config(t, index)
	if cfg["apiBase"] != "/workspace" || cfg["timeZone"] != "America/Los_Angeles" || cfg["page"] != "search" || cfg["root"] != "" {
		t.Errorf("index config %v", cfg)
	}
	if c := config(t, advanced); c["page"] != "advanced" || c["root"] != "../" {
		t.Errorf("advanced config %v", c)
	}
}

func TestCatalogTranslates(t *testing.T) {
	files, err := Generate(example(t), Options{Lang: "es", Catalog: map[string]string{
		"Search": "Buscar", "Advanced Search": "Búsqueda avanzada", "Court Public Access Portal": "Portal de acceso público", "Party": "Parte",
	}})
	if err != nil {
		t.Fatal(err)
	}
	index := string(files["index.html"])
	for _, want := range []string{`<html lang="es" data-theme="dark">`, ">Buscar</button>", ">Búsqueda avanzada</a>", "Portal de acceso público"} {
		if !strings.Contains(index, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(string(files["advanced/index.html"]), `<option value="party">Parte</option>`) {
		t.Error("search type not translated")
	}
	if msgs := config(t, index)["messages"].(map[string]any); msgs["search"] != "Buscar" {
		t.Errorf("runtime messages not translated: %v", msgs["search"])
	}
}

// Spec text is escaped in the page and in its configuration script.
func TestGenerateEscapes(t *testing.T) {
	s := example(t)
	s.State = `Riverside </script><script>alert(1)</script> & "Co"`
	files, err := Generate(s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	index := string(files["index.html"])
	if strings.Contains(index, "<script>alert(1)") {
		t.Fatal("state name not escaped")
	}
	if cfg := config(t, index); cfg["state"] != s.State {
		t.Fatalf("config state %q", cfg["state"])
	}
}

func TestRejects(t *testing.T) {
	if _, err := Generate(example(t), Options{HomeHref: "javascript:alert(1)"}); err == nil {
		t.Error("unsafe home link accepted")
	}
	if _, err := Generate(example(t), Options{APIBase: "natcms/"}); err == nil {
		t.Error("bad api base accepted")
	}
	base := "portalSpec: 1\nstate: S\ntitle: T\ntimeZone: America/Los_Angeles\n"
	for name, body := range map[string]string{
		"wrong version":  strings.Replace(base, "portalSpec: 1", "portalSpec: 2", 1) + "searchTypes: [{type: case, label: Case}]\n",
		"no types":       base,
		"unknown type":   base + "searchTypes: [{type: docket, label: Docket}]\n",
		"duplicate type": base + "searchTypes: [{type: case, label: Case}, {type: case, label: Again}]\n",
		"no label":       base + "searchTypes: [{type: case}]\n",
		"bad zone":       strings.Replace(base, "America/Los_Angeles", "Mars/Olympus", 1) + "searchTypes: [{type: case, label: Case}]\n",
		"unknown field":  base + "colour: red\nsearchTypes: [{type: case, label: Case}]\n",
	} {
		p := filepath.Join(t.TempDir(), "portal.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A portal without a name, a state, or a clock it can tell is refused with
// the reason, before a page is made of it.
func TestLoadNamesWhatIsMissing(t *testing.T) {
	base := map[string]string{"portalSpec": "1", "state": "Ribera Ñ", "title": "Portal 公開", "timeZone": "America/Los_Angeles"}
	for field, values := range map[string]map[string]string{
		"state and title": {"state": `""`, "title": "''"},
		"timeZone":        {"timeZone": "América/Los_Ángeles"},
		"portalSpec":      {"portalSpec": "2"},
		"searchTypes":     {},
	} {
		for key, value := range values {
			check(t, base, key, value, field)
		}
		if len(values) == 0 {
			check(t, base, "", "", field)
		}
	}
	check(t, base, "timeZone", `""`, "timeZone is required")
	check(t, base, "señal", "1", "señal")
}

func check(t *testing.T, base map[string]string, key, value, want string) {
	t.Helper()
	var b strings.Builder
	for k, v := range base {
		if k != key {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	if key != "" {
		b.WriteString(key + ": " + value + "\n")
	}
	file := filepath.Join(t.TempDir(), "portal.yaml")
	if err := os.WriteFile(file, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(file); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: %s gives %v, want %q", key, value, err, want)
	}
}
