package binder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogsThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir, filepath.Join(dir, "índice.json")); !os.IsNotExist(err) {
		t.Errorf("a missing catalog: %v", err)
	}
	for body, want := range map[string]string{"": "end of JSON", `{"groups":[{"label":"ñ"`: "end of JSON", `{"groups":"ñ"}`: "cannot unmarshal",
		`{}`: "no documents", `{"groups":[{"label":"Vacío","tiles":[]}]}`: "no documents",
		`{"groups":[{"label":"G","tiles":[{"title":"x","type":"Markdown","filename":""}]}]}`: "relative"} {
		p := filepath.Join(dir, "c.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir, p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

// A build that fails leaves the site that was there.
func TestFailedBuildKeepsTheOldSite(t *testing.T) {
	root := t.TempDir()
	put := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, "a.md"), "# Año\n")
	put(filepath.Join(root, "c.json"), `{"groups":[{"label":"G","tiles":[{"title":"x","type":"Markdown","filename":"a.md"}]}]}`)
	s, err := Load(root, filepath.Join(root, "c.json"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := s.Build(out); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "a.md")); err != nil {
		t.Fatal(err)
	}
	if err := s.Build(out); !os.IsNotExist(err) {
		t.Errorf("a document gone since the catalog was read: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(out, FilesDir, "a.md.txt")); err != nil || string(b) != "# Año\n" {
		t.Errorf("the old copy: %q %v", b, err)
	}
	left, _ := filepath.Glob(filepath.Join(out, ".build-*"))
	if len(left) > 0 {
		t.Errorf("the failed build left %v", left)
	}
	if err := s.Build(filepath.Join(root, "c.json")); err == nil {
		t.Error("built into a file")
	}
	put(filepath.Join(root, "a.md"), "# Año\n")
	put(filepath.Join(root, "blocked", "index.html", "x"), "")
	if err := s.Build(filepath.Join(root, "blocked")); err == nil {
		t.Error("replaced a full folder with the page")
	}
}

func TestOnlyImagesKeepTheirNames(t *testing.T) {
	s := &Site{files: map[string]bool{"a/escudo ñ.svg": true, "a/página.html": false}}
	for name, want := range map[string]string{"a/escudo ñ.svg": FilesDir + "/a/escudo ñ.svg", "a/página.html": FilesDir + "/a/página.html.txt", "AGENTS.md": FilesDir + "/AGENTS.md.txt"} {
		if got := s.Served(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
