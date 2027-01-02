package binder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

// A build that runs out of disk leaves the site that was there and none of
// its own files.
func TestAFullDiskKeepsTheOldSite(t *testing.T) {
	root := t.TempDir()
	doc, catalog := filepath.Join(root, "año.md"), filepath.Join(root, "c.json")
	for path, body := range map[string]string{doc: "# Año\n", catalog: `{"groups":[{"label":"G","tiles":[{"title":"x","type":"Markdown","filename":"año.md"}]}]}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Load(root, catalog)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err := s.Build(out); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.Repeat("王", 1<<19)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("full", func(t *testing.T) {
		testenv.FullDisk(t, 1<<20)
		if s.Build(out) == nil {
			t.Error("a document larger than the disk was copied")
		}
	})
	if b, err := os.ReadFile(filepath.Join(out, FilesDir, "año.md.txt")); err != nil || string(b) != "# Año\n" {
		t.Errorf("the old copy: %.20q %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(out, ".build-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	if err := s.Build(out); err != nil {
		t.Errorf("with room again: %v", err)
	}
}
