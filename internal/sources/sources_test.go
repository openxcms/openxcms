package sources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const repo = "../.."

// The committed pages say what the requirement documents say now.
func TestPagesAreCurrent(t *testing.T) {
	if err := Check(repo); err != nil {
		t.Fatal(err)
	}
}

// Every requirement is on the page of at least one source, and every page is
// listed in the documentation binder.
func TestEveryRequirementAndPageIsListed(t *testing.T) {
	pages, err := Pages(repo)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, body := range pages {
		all.Write(body)
	}
	n := 0
	for _, doc := range documents {
		raw, err := os.ReadFile(filepath.Join(repo, requirements, doc+".md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if m := row.FindStringSubmatch(line); m != nil {
				n++
				if !strings.Contains(all.String(), "\n| "+m[1]+" | ") {
					t.Errorf("%s is on no source's page", m[1])
				}
			}
		}
	}
	if n < 300 {
		t.Errorf("only %d requirements read", n)
	}
	raw, err := os.ReadFile(filepath.Join(repo, "docs/binder.json"))
	if err != nil {
		t.Fatal(err)
	}
	var binder struct {
		Groups []struct {
			Label string
			Tiles []struct{ Filename string }
		}
	}
	if err := json.Unmarshal(raw, &binder); err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, g := range binder.Groups {
		for _, tile := range g.Tiles {
			if g.Label == "Sources" {
				listed[tile.Filename] = true
			}
		}
	}
	for name := range pages {
		if !listed[Dir+"/"+name] {
			t.Errorf("the binder's Sources group does not list %s", name)
		}
	}
}

func TestSplit(t *testing.T) {
	got := split(`ND-62–ND-64, HI-CIV "bond, probate", ND (measures 1, 2), [a, b](../x.md)`)
	want := []string{"ND-62–ND-64", `HI-CIV "bond, probate"`, "ND (measures 1, 2)", "[a, b](../x.md)"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// A small repository of its own: links move one folder down, two citations
// of one source share a row, a source that is gone loses its page, and a
// code nobody explained stops the build.
func TestWrite(t *testing.T) {
	root := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const head = "| ID | Requirement | Built on | Source | Pilot |\n| --- | --- | --- | --- | --- |\n"
	for _, doc := range documents {
		put(requirements+"/"+doc+".md", "# "+doc+"\n")
	}
	put(catalogFile, `
- {code: ND, title: North, file: north, about: A, gives: B, links: [{title: L, url: "https://example.org/a"}]}
- {code: NDX, title: Other, file: other, about: A, gives: B}
- {code: Project, title: Own, file: own, about: A, gives: B, names: [Domain model]}
`)
	put(requirements+"/civil.md", "# Civil\n"+head+
		"| CV-01 | See [money](../financial.md) and [web](https://example.org/). | X | ND-1, ND-2, SH-9 | Later |\n")
	put(Dir+"/gone.md", "old")
	if _, err := Write(root); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(root, Dir, name))
		return string(b)
	}
	if want := "| CV-01 | See [money](../../financial.md) and [web](https://example.org/). | ND-1, ND-2 |\n"; !strings.Contains(read("north.md"), want) {
		t.Errorf("north.md: %s", read("north.md"))
	}
	if !strings.Contains(read("own.md"), "| SH-9 |") || !strings.Contains(read("other.md"), "No requirement cites") {
		t.Error("a citation of another requirement, or of nothing, is on the wrong page")
	}
	if read("gone.md") != "" {
		t.Error("a page without a source was kept")
	}
	if err := Check(root); err != nil {
		t.Error(err)
	}
	put(Dir+"/north.md", "edited by hand")
	if err := Check(root); err == nil || !strings.Contains(err.Error(), "north.md is out of date") {
		t.Errorf("an edited page passed: %v", err)
	}
	for _, source := range []string{"ZZ-1", ""} {
		put(requirements+"/civil.md", "# Civil\n"+head+"| CV-01 | Text | X | "+source+" | |\n")
		if _, err := Pages(root); err == nil {
			t.Errorf("source %q was accepted", source)
		}
	}
}

// A new requirement document whose ID prefix the generator does not know
// would leave its sources with no requirements and say nothing.
func TestEveryDocumentIsRead(t *testing.T) {
	list, err := load("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range documents {
		if n, _, err := read("../..", doc, list); err != nil || n == 0 {
			t.Errorf("%s: %d requirements, %v", doc, n, err)
		}
	}
}
