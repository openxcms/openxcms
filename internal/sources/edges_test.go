package sources

import (
	"os"
	"path/filepath"
	"testing"
)

// A missing list or a missing document stops the run: no page is written
// from half of the sources.
func TestPagesNeedEveryDocument(t *testing.T) {
	root := t.TempDir()
	if _, err := Pages(root); err == nil {
		t.Error("made pages from nothing")
	}
	real := "../.."
	n := 0
	err := filepath.WalkDir(filepath.Join(real, "docs"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(p) != "sources.yaml" {
			return err
		}
		rel, _ := filepath.Rel(real, p)
		to := filepath.Join(root, rel)
		b, err := os.ReadFile(p)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(to), 0o755)
		}
		if err == nil {
			n++
			err = os.WriteFile(to, b, 0o644)
		}
		return err
	})
	if err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if pages, err := Pages(root); err == nil || pages != nil {
		t.Errorf("made %d pages without the documents", len(pages))
	}
}
