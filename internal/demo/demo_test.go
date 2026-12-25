package demo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxcms/internal/forms"
	"openxcms/internal/testenv"
	"openxcms/internal/uigen"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const root = "../.."

func load(t *testing.T) (*Spec, []User, *uigen.Roles, *forms.Library) {
	t.Helper()
	s, err := Load(filepath.Join(root, "ui/demo/demo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "ui/preview/clerk.preview.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Users []User `json:"/api/v1/dev/users"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	roles, err := uigen.LoadRoles(filepath.Join(root, "ui/roles/clerk.roles.json"))
	if err != nil {
		t.Fatal(err)
	}
	lib, err := forms.Load(filepath.Join(root, "definitions/forms"))
	if err != nil {
		t.Fatal(err)
	}
	return s, data.Users, roles, lib
}

func TestGenerateExample(t *testing.T) {
	s, users, roles, lib := load(t)
	examples, err := LoadExamples(filepath.Join(root, "docs/research/legal-forms/examples"))
	if err != nil || len(examples) != 118 {
		t.Fatalf("examples: %d, %v", len(examples), err)
	}
	files, err := Generate(s, users, roles, lib, Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/", HomeHref: "/", Examples: examples})
	if err != nil {
		t.Fatal(err)
	}
	start, formsPage := string(files["index.html"]), string(files["forms/index.html"])
	for _, want := range []string{
		`href="/workspace/?as=7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11"`, // Rosa, clerk
		`<span class="tile-title">Probate clerk</span><span class="tile-who">Rosa Okafor · Clerk</span>`,
		`<span class="tile-title">Probate examiner</span>`,
		`<span class="tile-title">Probate judge</span><span class="tile-who">Celia Moreno · Judge</span>`,
		// Other kinds of staff, and staff of the other practice areas.
		`<span class="tile-title">Court investigator</span><span class="tile-who">Grace Mwangi · Court investigator</span>`,
		`<span class="tile-title">Family courtroom clerk</span><span class="tile-who">Amir Haddad · Courtroom clerk</span>`,
		`<span class="tile-title">Fiscal clerk</span>`,
		`<span class="tile-title">Civil clerk</span><span class="tile-who">Kenji Nakamura · Clerk</span>`,
		`<span class="tile-title">Criminal clerk</span>`,
		`<span class="tile-title">Family law judge</span>`,
		`<span class="tile-title">Criminal judge</span><span class="tile-who">Naomi Turner · Judge</span>`,
		`src="/workspace/assets/avatars/naomi-turner.svg"`,
		`<span class="tile-title">System Admin</span><span class="tile-who">Maren Solvik · System Admin</span>`,
		`src="/workspace/assets/avatars/celia-moreno.svg"`,
		`<a class="tile" href="forms/" data-id="forms">`,
		`<a class="tile" href="/workspace/portal/" data-id="portal">`,
		`<span>OPEN x CMS</span>`,
	} {
		if !strings.Contains(start, want) {
			t.Errorf("start page is missing %s", want)
		}
	}
	for _, want := range []string{
		`href="/workspace/forms/#packet=GC-PETITION-PACKET"`,
		`<span class="tile-title">Start a civil lawsuit</span>`, // the packet's own title
		`href="/workspace/forms/#packet=CV-ANSWER-PACKET"`,
		`href="/workspace/forms/#packet=CR-COMPLAINT-PACKET"`,
		`<span class="tile-title">Adopt a child</span>`,
		`href="/workspace/forms/#packet=CA-ADOPT-PACKET"`,
		`<h2 id="library-title">Every form</h2>`,
		`<a href="examples/CA-GC-310.svg"><span class="code">CA-GC-310</span> Petition for Appointment of Probate Conservator</a>`,
		`Filed with: Ask for a conservator of an adult`,
		`Issued by the court with: Ask for a conservator of an adult`,
		`Signed by the judge on the order page`,
		`<h3 id="library-4">Criminal <span class="count">(13)</span></h3>`,
		`<h2 id="area-2">Family</h2>`,
		`<link rel="stylesheet" href="../demo.css">`,
		`<a class="bar-link" href="../">Demo</a>`,
	} {
		if !strings.Contains(formsPage, want) {
			t.Errorf("forms page is missing %s", want)
		}
	}
	if !strings.Contains(formsPage, `id="form-finder"`) || strings.Contains(start, `id="form-finder"`) ||
		strings.Index(formsPage, `class="fictional"`) > strings.Index(formsPage, `id="form-finder"`) || len(files["forms/form-finder.js"]) == 0 {
		t.Error("the form finder should appear directly below the fictional-data warning on the forms page")
	}
	// A planned use case is not a link.
	if i := strings.Index(formsPage, "Change your name"); strings.LastIndex(formsPage[:i], "<a ") > strings.LastIndex(formsPage[:i], "<li>") {
		t.Error("the planned name change use case is a link")
	}
	// Every research form is drawn as its completed example, and listed once.
	for _, ex := range examples {
		svg := string(files["forms/examples/"+ex.Doc.Name+".svg"])
		if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, "Transaction ID: "+ex.Doc.TransactionID) {
			t.Errorf("%s: example not drawn", ex.Doc.Name)
		}
		if n := strings.Count(formsPage, `href="examples/`+ex.Doc.Name+`.svg"`); n != 1 {
			t.Errorf("%s is listed %d times", ex.Doc.Name, n)
		}
	}
	bad := append([]Example{{Folder: "civil", Doc: forms.Completed{Name: "NO-SUCH-FORM", Version: 1}}}, examples...)
	if _, err := Generate(s, users, roles, lib, Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/", Examples: bad}); err == nil {
		t.Error("an example without a form definition was accepted")
	}
}

func TestCatalogTranslates(t *testing.T) {
	s, users, roles, lib := load(t)
	files, err := Generate(s, users, roles, lib, Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/", Lang: "es",
		Catalog: map[string]string{"Coming soon": "Próximamente", "Change your name": "Cambiar su nombre", "Judge": "Juez", "Probate judge": "Jueza de sucesiones"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"forms/index.html": "Próximamente", "index.html": ">Jueza de sucesiones<"} {
		if !strings.Contains(string(files[name]), want) {
			t.Errorf("%s is missing %q", name, want)
		}
	}
	if !strings.Contains(string(files["index.html"]), `<html lang="es" data-theme="dark">`) || !strings.Contains(string(files["index.html"]), "Celia Moreno · Juez<") {
		t.Error("start page is not in Spanish")
	}
}

func TestGenerateRejects(t *testing.T) {
	s, users, roles, lib := load(t)
	opt := Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/"}

	bad := *s
	bad.Forms.UseCases = []UseCase{{Area: "Civil", Packet: "NO-SUCH-PACKET"}}
	if _, err := Generate(&bad, users, roles, lib, opt); err == nil || !strings.Contains(err.Error(), "NO-SUCH-PACKET") {
		t.Errorf("unknown packet: %v", err)
	}
	u := append([]User(nil), users...)
	u[0].Role = "bailiff"
	if _, err := Generate(s, u, roles, lib, opt); err == nil || !strings.Contains(err.Error(), "bailiff") {
		t.Errorf("unknown role: %v", err)
	}
	if _, err := Generate(s, users, roles, lib, Options{WorkspaceHref: `javascript:alert(1)`}); err == nil {
		t.Error("unsafe workspace link accepted")
	}
	if _, err := Generate(s, nil, roles, lib, opt); err == nil {
		t.Error("no users accepted")
	}
}

func TestLoadRejects(t *testing.T) {
	for name, body := range map[string]string{
		"wrong version":     "demoSpec: 2\ntitle: D\nheading: H\nforms: {title: F, heading: H}\n",
		"unknown field":     "demoSpec: 1\ntitle: D\nheading: H\ncolour: red\nforms: {title: F, heading: H}\n",
		"planned with href": "demoSpec: 1\ntitle: D\nheading: H\nmore: [{id: x, title: X, description: Y, href: x/, planned: true}]\nforms: {title: F, heading: H}\n",
		"unsafe href":       "demoSpec: 1\ntitle: D\nheading: H\nmore: [{id: x, title: X, description: Y, href: 'javascript:x'}]\nforms: {title: F, heading: H}\n",
		"unknown icon":      "demoSpec: 1\ntitle: D\nheading: H\nmore: [{id: x, icon: rocket, title: X, description: Y, href: x/}]\nforms: {title: F, heading: H}\n",
		"planned no title":  "demoSpec: 1\ntitle: D\nheading: H\nforms: {title: F, heading: H, useCases: [{area: Family, planned: true}]}\n",
		"packet and plan":   "demoSpec: 1\ntitle: D\nheading: H\nforms: {title: F, heading: H, useCases: [{area: Civil, packet: P, planned: true, title: T, description: D}]}\n",
	} {
		p := filepath.Join(t.TempDir(), "demo.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
