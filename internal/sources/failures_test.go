package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tableHead = "| ID | Requirement | Built on | Source | Pilot |\n| --- | --- | --- | --- | --- |\n"

// tree is a fictional repository: a catalog of one source, and every
// requirement document, empty except civil.md.
func tree(t *testing.T, catalog, civil string) string {
	t.Helper()
	root := t.TempDir()
	put := func(name, body string) {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, doc := range documents {
		put(requirements+"/"+doc+".md", "# "+doc+"\n")
	}
	put(requirements+"/civil.md", "# Civil ñ\n"+civil)
	put(catalogFile, catalog)
	return root
}

func TestCatalogsThatAreRefused(t *testing.T) {
	const ok = "{code: ND, title: North, file: north, about: A, gives: B"
	for name, c := range map[string]struct{ catalog, civil, want string }{
		"unknown key":        {"- " + ok + ", colour: red}", "", "colour"},
		"no title":           {"- {code: ND, file: north, about: A, gives: B}", "", "needs a code"},
		"path as a file":     {"- {code: ND, title: N, file: ../north, about: A, gives: B}", "", "plain file name"},
		"accented file":      {"- {code: ND, title: N, file: señal, about: A, gives: B}", "", "plain file name"},
		"twice by code":      {"- " + ok + "}\n- {code: ND, title: O, file: other, about: A, gives: B}", "", "listed twice"},
		"twice by name":      {"- " + ok + ", names: [Ñandú, Ñandú]}", "", `"Ñandú" is listed twice`},
		"twice by file":      {"- " + ok + "}\n- {code: NE, title: O, file: north, about: A, gives: B}", "", `"file north" is listed twice`},
		"plain http":         {"- " + ok + `, links: [{title: L, url: "http://example.invalid/"}]}`, "", "https address"},
		"script link":        {"- " + ok + `, links: [{title: L, url: "javascript:alert(1)//https://x"}]}`, "", "https address"},
		"untitled link":      {"- " + ok + `, links: [{url: "https://example.invalid/"}]}`, "", "without a title"},
		"missing document":   {"- " + ok + `, documents: [{title: D, path: docs/nada.md}]}`, "", "missing or has no title"},
		"untitled document":  {"- " + ok + `, documents: [{path: ` + requirements + `/civil.md}]}`, "", "missing or has no title"},
		"row before a table": {"- " + ok + "}", "| CV-01 | Text | X | ND-1 | Later |\n", "CV-01 has no Source column"},
		"short row":          {"- " + ok + "}", tableHead + "| CV-02 | Text |\n", "CV-02 has no Source column"},
		"no source cited":    {"- " + ok + "}", tableHead + "| CV-03 | Text | X |  | Later |\n", "CV-03 cites no source"},
		"unknown source":     {"- " + ok + "}", tableHead + "| CV-04 | Text | X | Ø-9 | Later |\n", "CV-04"},
	} {
		t.Run(name, func(t *testing.T) {
			root := tree(t, c.catalog, c.civil)
			for what, err := range map[string]error{"check": Check(root), "write": second(Write(root))} {
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Errorf("%s: %v, want %q", what, err, c.want)
				}
			}
			if _, err := os.Stat(filepath.Join(root, Dir)); !os.IsNotExist(err) {
				t.Error("pages were written from a refused catalog")
			}
		})
	}
}

func second(_ int, err error) error { return err }

func TestCheckNamesEveryStalePage(t *testing.T) {
	root := tree(t, "- {code: ND, title: Ñorth, file: north, about: A, gives: B}", tableHead+"| CV-01 | Text | X | ND-1 | Later |\n")
	if err := Check(root); err == nil || !strings.Contains(err.Error(), "north.md is out of date") {
		t.Errorf("a page not written yet: %v", err)
	}
	if n, err := Write(root); err != nil || n < 1 {
		t.Fatal(n, err)
	}
	if err := Check(root); err != nil {
		t.Errorf("just written: %v", err)
	}
	dir := filepath.Join(root, Dir)
	if err := os.WriteFile(filepath.Join(dir, "vieja.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "north.md"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(" ")
	f.Close()
	err = Check(root)
	if err == nil || !strings.Contains(err.Error(), "north.md is out of date\n") || !strings.HasSuffix(err.Error(), "vieja.md has no source") {
		t.Errorf("one trailing space and one page too many: %v", err)
	}
}

// A page that cannot be written or removed fails the run.
func TestPagesThatCannotBeWritten(t *testing.T) {
	const catalog = "- {code: ND, title: North, file: north, about: A, gives: B}"
	for name, block := range map[string]string{"folder is a file": Dir, "page is a folder": Dir + "/north.md/x", "old page is a full folder": Dir + "/old.md/x"} {
		root := tree(t, catalog, "")
		p := filepath.Join(root, filepath.FromSlash(block))
		_ = os.RemoveAll(filepath.Join(root, Dir))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Write(root); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}

func TestEachDocumentIsNeeded(t *testing.T) {
	root := tree(t, "- {code: ND, title: North, file: north, about: A, gives: B}", "")
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(requirements), "civil.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Pages(root); !os.IsNotExist(err) {
		t.Errorf("%v", err)
	}
}
