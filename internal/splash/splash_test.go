package splash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const root = "../.."

func load(t *testing.T) *Spec {
	t.Helper()
	s, err := Load(filepath.Join(root, "ui/splash/splash.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGenerateHomePage(t *testing.T) {
	files, err := Generate(load(t), Options{TryHref: "/try/", DocsHref: "/docs/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(files["splash.css"]) == 0 {
		t.Fatal("no style sheet")
	}
	page := string(files["index.html"])
	for _, overlay := range []string{`class="chip `, "Audit entry recorded", "Committed · LSN"} {
		if strings.Contains(page, overlay) {
			t.Errorf("unexpected status overlay on the flower logo: %q", overlay)
		}
	}
	for _, want := range []string{
		`<html lang="en">`,
		`<a class="btn btn-primary" href="/try/" data-cta="try">Try it`,
		`href="/docs/" data-cta="docs">Documentation</a>`,
		// Download and Get the source go to the project's repository.
		`href="https://github.com/openxcms/openxcms" data-cta="download">Download</a>`,
		`href="https://github.com/openxcms/openxcms" data-cta="source">Get the source</a>`,
		`id="download"`,
		"No longer tied to vendors.",
		"The only cost is your hardware",
		"Every change has a witness.",
		"Add the changes you want.",
		`<link rel="icon" href="data:image/svg`,
		`<a class="skip" href="#main">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("home page is missing %s", want)
		}
	}
	// Static: no script and nothing fetched from another site.
	for _, banned := range []string{"<script", `src="http`, `href="http:`, "url(http", "ZgotmplZ"} {
		if strings.Contains(page, banned) {
			t.Errorf("home page contains %q", banned)
		}
	}
	if n := strings.Count(page, "<h1"); n != 1 {
		t.Errorf("%d h1 headings, want 1", n)
	}
}

// A spec with no repository sends Download to the page's own download
// section, which says the repository opens soon.
func TestDownloadWithoutRepositoryShowsPendingNote(t *testing.T) {
	s := load(t)
	s.Download.Href = ""
	files, err := Generate(s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["index.html"])
	for _, want := range []string{`href="#download" data-cta="download">Download</a>`, "The public repository opens on GitHub soon."} {
		if !strings.Contains(page, want) {
			t.Errorf("home page is missing %s", want)
		}
	}
}

func TestDownloadLinksToRepositoryWhenGiven(t *testing.T) {
	files, err := Generate(load(t), Options{DownloadHref: "https://github.com/example/openxcms"})
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["index.html"])
	if !strings.Contains(page, `href="https://github.com/example/openxcms" data-cta="download"`) {
		t.Error("Download does not link to the repository")
	}
	if !strings.Contains(page, `data-cta="source">Get the source</a>`) {
		t.Error("the download section has no source button")
	}
	if strings.Contains(page, "opens on GitHub soon") {
		t.Error("the pending note is shown with a repository")
	}
	if _, err := Generate(load(t), Options{DownloadHref: "javascript:alert(1)"}); err == nil {
		t.Error("an unsafe download link was accepted")
	}
}

func TestCatalogTranslatesTexts(t *testing.T) {
	files, err := Generate(load(t), Options{Lang: "es", Catalog: map[string]string{
		"Try it":          "Pruébelo",
		"Skip to content": "Ir al contenido",
	}})
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["index.html"])
	for _, want := range []string{`<html lang="es">`, "Pruébelo", "Ir al contenido"} {
		if !strings.Contains(page, want) {
			t.Errorf("translated page is missing %q", want)
		}
	}
}

func TestLoadRejectsBadSpecs(t *testing.T) {
	good, err := os.ReadFile(filepath.Join(root, "ui/splash/splash.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string][2]string{
		"unknown icon":   {"icon: coin", "icon: nope"},
		"unknown field":  {"splashSpec: 1", "splashSpec: 1\nextra: x"},
		"duplicate id":   {"id: trust", "id: free"},
		"unsafe href":    {`href: https://github.com/openxcms/openxcms`, `href: "javascript:x"`},
		"missing title":  {"heading: Every change has a witness.\n", "heading: Every change has a witness.\n  points:\n    - title: ''\n      text: x\n"},
		"missing button": {"button: Get the source", "button: ''"},
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(string(good), edit[0], edit[1], 1)
			if src == string(good) {
				t.Fatalf("edit %q did not apply", edit[0])
			}
			p := filepath.Join(t.TempDir(), "s.yaml")
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(p); err == nil {
				t.Error("accepted")
			}
		})
	}
}
