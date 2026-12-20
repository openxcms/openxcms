package binder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func repoSite(t *testing.T) (*Site, string) {
	t.Helper()
	s, err := Load("../..", "../../docs/binder.json")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := s.Build(out); err != nil {
		t.Fatal(err)
	}
	return s, out
}

// The repository's catalog is valid, and the build holds a copy of every
// document it lists, byte for byte, where the page asks for it.
func TestEveryTileIsBuilt(t *testing.T) {
	s, out := repoSite(t)
	for _, name := range []string{"index.html", "styles.css", "data.json"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Error(err)
		}
	}
	catalog, _ := os.ReadFile("../../docs/binder.json")
	if built, _ := os.ReadFile(filepath.Join(out, "data.json")); !bytes.Equal(built, catalog) {
		t.Error("data.json is not the catalog")
	}
	for _, name := range s.Documents() {
		want, _ := os.ReadFile(filepath.Join("../..", name))
		got, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(s.Served(name))))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %v", name, err)
		}
		served := s.Served(name)
		if strings.HasSuffix(name, ".svg") || strings.HasSuffix(name, ".png") {
			if served != "files/"+name {
				t.Errorf("image %s served at %s", name, served)
			}
		} else if served != "files/"+name+".txt" {
			t.Errorf("document %s served at %s", name, served)
		}
	}
	if len(s.Documents()) < 10 {
		t.Errorf("only %d documents", len(s.Documents()))
	}
}

// Only the listed documents are built: no other file of the repository.
func TestOnlyListedFilesAreBuilt(t *testing.T) {
	s, out := repoSite(t)
	listed := map[string]bool{}
	for _, name := range s.Documents() {
		listed[s.Served(name)] = true
	}
	err := filepath.WalkDir(filepath.Join(out, FilesDir), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		if !listed[filepath.ToSlash(rel)] {
			t.Errorf("unlisted file %s", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A rebuild leaves nothing of an older catalog behind, and no staging folder.
func TestRebuildReplacesTheOldSite(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("# A\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.md"), []byte("# B\n"), 0o644)
	write := func(file string) *Site {
		catalog := filepath.Join(dir, "c.json")
		os.WriteFile(catalog, []byte(`{"groups":[{"label":"G","tiles":[{"title":"x","type":"Markdown","filename":"`+file+`"}]}]}`), 0o644)
		s, err := Load(dir, catalog)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	out := filepath.Join(t.TempDir(), "docs")
	if err := write("a.md").Build(out); err != nil {
		t.Fatal(err)
	}
	if err := write("b.md").Build(out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "files/a.md.txt")); !os.IsNotExist(err) {
		t.Error("the old document is still there")
	}
	if _, err := os.Stat(filepath.Join(out, "files/b.md.txt")); err != nil {
		t.Error(err)
	}
	entries, _ := os.ReadDir(out)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("left behind %s", e.Name())
		}
	}
}

// The page is static and read-only: it sends nothing to a server, has no
// sign-in, uses only relative addresses, and has no View/Text tabs.
func TestPageIsStaticAndReadOnly(t *testing.T) {
	page, _ := web.ReadFile("web/index.html")
	for _, banned := range []string{"Sign out", "auth.js", "/binder/", "getq5.com", "fetch('layout'", "fetch('lists", "fetch(`${", "/load", "json-text-tab", "json-view-tab", `role="tab"`, "Search Markdown"} {
		if bytes.Contains(page, []byte(banned)) {
			t.Errorf("the page still has %q", banned)
		}
	}
	for _, want := range []string{"Content-Security-Policy", "localStorage", "Search document…"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// The search box comes before the path, in the same toolbar.
	form := regexp.MustCompile(`(?s)<form id="json-form"[^>]*>(.*?)</form>`).FindSubmatch(page)
	if form == nil || bytes.Index(form[1], []byte(`id="json-search"`)) < 0 || bytes.Index(form[1], []byte(`id="json-search"`)) > bytes.Index(form[1], []byte(`id="json-path"`)) {
		t.Error("the search box is not left of the path")
	}
}

func TestBadCatalogsAreRefused(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "doc.md"), []byte("# Doc\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "page.html"), []byte("<h1>Page</h1>\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".secret.md"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(dir, "folder"), 0o755)
	for name, tc := range map[string]struct{ tile, want string }{
		"absolute":            {`{"title":"x","type":"Markdown","filename":"/etc/passwd"}`, "relative"},
		"parent":              {`{"title":"x","type":"Markdown","filename":"../doc.md"}`, "relative"},
		"unclean":             {`{"title":"x","type":"Markdown","filename":"a/../doc.md"}`, "relative"},
		"hidden":              {`{"title":"x","type":"Markdown","filename":".secret.md"}`, "hidden"},
		"missing":             {`{"title":"x","type":"Markdown","filename":"nope.md"}`, "no such file"},
		"folder":              {`{"title":"x","type":"Markdown","filename":"folder"}`, "not a file"},
		"page tile":           {`{"title":"x","type":"Page","filename":"doc.md"}`, "use Markdown"},
		"test tile":           {`{"title":"x","type":"Test","filename":"doc.md"}`, "use Markdown"},
		"image of a document": {`{"title":"x","type":"Image","filename":"doc.md"}`, ".svg or .png"},
		"html of a document":  {`{"title":"x","type":"HTML","filename":"doc.md"}`, ".html file"},
		"valid tile":          {`{"title":"x","type":"Markdown","filename":"doc.md"}`, ""},
		"valid link tile":     {`{"title":"x","type":"Link","href":"../config/"}`, ""},
		"outside link":        {`{"title":"x","type":"Link","href":"https://example.invalid/"}`, "another part of this site"},
		"rooted link":         {`{"title":"x","type":"Link","href":"/config/"}`, "another part of this site"},
		"script link":         {`{"title":"x","type":"Link","href":"javascript:alert(1)"}`, "another part of this site"},
		"deep link":           {`{"title":"x","type":"Link","href":"../../etc/"}`, "another part of this site"},
		"link with a file":    {`{"title":"x","type":"Link","href":"../config/","filename":"doc.md"}`, "no filename"},
		"href on a document":  {`{"title":"x","type":"Markdown","filename":"doc.md","href":"../config/"}`, "only a Link tile"},
		"valid html tile":     {`{"title":"x","type":"HTML","filename":"page.html"}`, ""},
	} {
		catalog := filepath.Join(dir, name+".json")
		os.WriteFile(catalog, []byte(`{"groups":[{"label":"G","tiles":[`+tc.tile+`,{"title":"d","type":"Markdown","filename":"doc.md"}]}]}`), 0o644)
		_, err := Load(dir, catalog)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// The Configuration group is one tile, a link to the configuration area at
// /config/: the court's configuration files are shown there, not here.
func TestConfigurationIsALink(t *testing.T) {
	raw, _ := os.ReadFile("../../docs/binder.json")
	var c struct {
		Groups []struct {
			Label string
			Tiles []struct{ Title, Type, Href, Filename string }
		}
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range c.Groups {
		if g.Label != "Configuration" {
			continue
		}
		found = true
		if len(g.Tiles) != 1 || g.Tiles[0].Title != "Configuration" || g.Tiles[0].Type != "Link" || g.Tiles[0].Href != "../config/" || g.Tiles[0].Filename != "" {
			t.Errorf("the Configuration group is %+v", g.Tiles)
		}
	}
	if !found {
		t.Error("no Configuration group")
	}
	page, _ := web.ReadFile("web/index.html")
	if !bytes.Contains(page, []byte("function isLink(tile)")) {
		t.Error("the page does not draw Link tiles")
	}
}
