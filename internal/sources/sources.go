// Package sources writes one page for each source of the project's
// requirements: what the source is, where to read it, and every requirement
// that cites it. It joins docs/requirements/sources.yaml with the Source
// column of the requirement documents, so a page is never edited by hand and
// cannot disagree with them.
package sources

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Dir holds the pages, relative to the repository.
const Dir = "docs/requirements/sources"

const (
	requirements = "docs/requirements"
	catalogFile  = requirements + "/sources.yaml"
	projectCode  = "Project" // cited by links to our own documents and by other requirements' IDs
)

// The requirement documents, in the order a page lists them.
var documents = []string{"shared", "guardianship", "probate", "civil", "family", "criminal", "attorney-offices", "supervision", "judges", "ui"}

// Source is one entry of sources.yaml.
type Source struct {
	Code   string   `yaml:"code"`
	Names  []string `yaml:"names"`
	Title  string   `yaml:"title"`
	File   string   `yaml:"file"`
	About  string   `yaml:"about"`
	Gives  string   `yaml:"gives"`
	Review string   `yaml:"review"`
	Links  []struct {
		Title string `yaml:"title"`
		URL   string `yaml:"url"`
	} `yaml:"links"`
	Documents []struct {
		Title string `yaml:"title"`
		Path  string `yaml:"path"`
	} `yaml:"documents"`

	cited map[string][]citation // by requirement document
	count int
}

type citation struct{ id, text, as string }

var (
	row        = regexp.MustCompile(`^\| ((?:SH|GC|PB|CV|FM|JV|CR|TR|AO|SV|JE|UI)-\d+) \|`)
	ownID      = regexp.MustCompile(`^(?:SH|GC|PB|CV|FM|JV|CR|TR|AO|SV|JE|UI)-\d+$`)
	ownLink    = regexp.MustCompile(`^\[[^\]]+\]\([^)]+\)$`)
	relative   = regexp.MustCompile(`\]\(([^):#][^):]*)\)`)
	fileName   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	outsideURL = regexp.MustCompile(`^https://[^\s()]+$`)
)

// Pages makes every page, by file name.
func Pages(root string) (map[string][]byte, error) {
	list, err := load(root)
	if err != nil {
		return nil, err
	}
	titles := map[string]string{}
	total := 0
	for _, doc := range documents {
		n, title, err := read(root, doc, list)
		if err != nil {
			return nil, err
		}
		titles[doc] = title
		total += n
	}
	pages := map[string][]byte{"README.md": index(list, total)}
	for _, s := range list {
		pages[s.File+".md"] = s.page(titles)
	}
	return pages, nil
}

func load(root string) ([]*Source, error) {
	raw, err := os.ReadFile(filepath.Join(root, catalogFile))
	if err != nil {
		return nil, err
	}
	var list []*Source
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if err := d.Decode(&list); err != nil {
		return nil, fmt.Errorf("sources: %s: %w", catalogFile, err)
	}
	seen := map[string]bool{}
	for _, s := range list {
		if s.Code == "" || s.Title == "" || s.About == "" || s.Gives == "" || !fileName.MatchString(s.File) {
			return nil, fmt.Errorf("sources: %q needs a code, title, about, gives and a plain file name", s.Code)
		}
		for _, key := range append([]string{"file " + s.File, s.Code}, s.Names...) {
			if seen[key] {
				return nil, fmt.Errorf("sources: %q is listed twice", key)
			}
			seen[key] = true
		}
		for _, l := range s.Links {
			if l.Title == "" || !outsideURL.MatchString(l.URL) {
				return nil, fmt.Errorf("sources: %s has a link without a title or an https address: %q", s.Code, l.URL)
			}
		}
		for _, d := range s.Documents {
			if _, err := os.Stat(filepath.Join(root, d.Path)); err != nil || d.Title == "" {
				return nil, fmt.Errorf("sources: %s names a document that is missing or has no title: %q", s.Code, d.Path)
			}
		}
		s.cited = map[string][]citation{}
	}
	return list, nil
}

// read adds one document's requirements to the sources they cite, and
// returns their number and the document's title.
func read(root, doc string, list []*Source) (int, string, error) {
	raw, err := os.ReadFile(filepath.Join(root, requirements, doc+".md"))
	if err != nil {
		return 0, "", err
	}
	title, column, n := "", -1, 0
	for _, line := range strings.Split(string(raw), "\n") {
		if t, ok := strings.CutPrefix(line, "# "); ok && title == "" {
			title = t
		}
		if strings.HasPrefix(line, "| ID |") {
			column = slices.Index(cells(line), "Source")
		}
		m := row.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		c := cells(line)
		if column < 0 || column >= len(c) {
			return 0, "", fmt.Errorf("sources: %s.md: %s has no Source column", doc, m[1])
		}
		n++
		tokens := split(c[column])
		if len(tokens) == 0 {
			return 0, "", fmt.Errorf("sources: %s.md: %s cites no source", doc, m[1])
		}
		for _, token := range tokens {
			s := find(list, token)
			if s == nil {
				return 0, "", fmt.Errorf("sources: %s.md: %s cites %q, which %s does not list", doc, m[1], token, catalogFile)
			}
			s.cite(doc, m[1], rebase(c[1]), rebase(token))
		}
	}
	return n, title, nil
}

func cells(line string) []string {
	out := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

// split divides a Source cell at its commas, but not inside quotes or
// brackets.
func split(cell string) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	for i, r := range cell {
		switch r {
		case '"':
			quoted = !quoted
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 && !quoted {
				add(cell[start:i])
				start = i + 1
			}
		}
	}
	add(cell[start:])
	return out
}

func find(list []*Source, token string) *Source {
	own := ownID.MatchString(token) || ownLink.MatchString(token)
	for _, s := range list {
		if own {
			if s.Code == projectCode {
				return s
			}
			continue
		}
		rest, ok := strings.CutPrefix(token, s.Code)
		if ok && (rest == "" || rest[0] == '-' || rest[0] == ' ') || slices.Contains(s.Names, token) {
			return s
		}
	}
	return nil
}

func (s *Source) cite(doc, id, text, as string) {
	list := s.cited[doc]
	if n := len(list); n > 0 && list[n-1].id == id {
		list[n-1].as += ", " + as
		return
	}
	s.cited[doc] = append(list, citation{id, text, as})
	s.count++
}

// rebase turns a link relative to the requirement documents into one
// relative to the pages, one folder deeper.
func rebase(text string) string {
	return relative.ReplaceAllString(text, "](../$1)")
}

const note = "This page is generated by `go run ./cmd/sourcegen`. Change the requirement documents or [sources.yaml](../sources.yaml), not this page.\n"

func (s *Source) page(titles map[string]string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# %s\n\n%s\n\n**What it contributed.** %s\n\n", s.Title, s.About, s.Gives)
	fmt.Fprintf(&b, "- **Cited as:** %s\n", s.Code)
	if s.Review != "" {
		fmt.Fprintf(&b, "- **How much was read:** %s\n", s.Review)
	}
	var links []string
	for _, l := range s.Links {
		links = append(links, fmt.Sprintf("[%s](%s)", l.Title, l.URL))
	}
	if len(links) > 0 {
		fmt.Fprintf(&b, "- **Read it:** %s\n", strings.Join(links, " · "))
	}
	links = nil
	for _, d := range s.Documents {
		rel, _ := filepath.Rel(Dir, d.Path)
		links = append(links, fmt.Sprintf("[%s](%s)", d.Title, filepath.ToSlash(rel)))
	}
	if len(links) > 0 {
		fmt.Fprintf(&b, "- **In this project:** %s\n", strings.Join(links, " · "))
	}
	fmt.Fprintf(&b, "\n## Requirements from this source (%d)\n", s.count)
	if s.count == 0 {
		b.WriteString("\nNo requirement cites this source directly.\n")
	}
	for _, doc := range documents {
		list := s.cited[doc]
		if len(list) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n### %s (%d)\n\nFrom [%s](../%s.md).\n\n| ID | Requirement | Cited as |\n| --- | --- | --- |\n", titles[doc], len(list), titles[doc], doc)
		for _, c := range list {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", c.id, c.text, c.as)
		}
	}
	b.WriteString("\n" + note)
	return b.Bytes()
}

func index(list []*Source, total int) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Sources of the requirements\n\nThe %d requirements come from the %d sources below. Each source has a page that says what it is, how much of it was read, and which requirements cite it. A requirement with several sources is on each of their pages.\n\n", total, len(list))
	b.WriteString("| Code | Source | Requirements | What it contributed |\n| --- | --- | ---: | --- |\n")
	for _, s := range list {
		fmt.Fprintf(&b, "| %s | [%s](%s.md) | %d | %s |\n", s.Code, s.Title, s.File, s.count, s.Gives)
	}
	b.WriteString("\nThe published sources are public documents. The requirements paraphrase them and add no data about real cases or people.\n\n" + note)
	return b.Bytes()
}

// Write replaces the pages under root, and removes a page whose source is
// gone.
func Write(root string) (int, error) {
	pages, err := Pages(root)
	if err != nil {
		return 0, err
	}
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	old, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return 0, err
	}
	for _, name := range old {
		if _, keep := pages[filepath.Base(name)]; !keep {
			if err := os.Remove(name); err != nil {
				return 0, err
			}
		}
	}
	for name, body := range pages {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			return 0, err
		}
	}
	return len(pages), nil
}

// Check says which pages differ from what the requirements would give.
func Check(root string) error {
	pages, err := Pages(root)
	if err != nil {
		return err
	}
	var wrong []string
	files, err := filepath.Glob(filepath.Join(root, Dir, "*.md"))
	if err != nil {
		return err
	}
	for _, name := range files {
		if _, ok := pages[filepath.Base(name)]; !ok {
			wrong = append(wrong, path.Join(Dir, filepath.Base(name))+" has no source")
		}
	}
	for name, body := range pages {
		if got, err := os.ReadFile(filepath.Join(root, Dir, name)); err != nil || !bytes.Equal(got, body) {
			wrong = append(wrong, path.Join(Dir, name)+" is out of date")
		}
	}
	if len(wrong) > 0 {
		slices.Sort(wrong)
		return errors.New("sources: run go run ./cmd/sourcegen:\n" + strings.Join(wrong, "\n"))
	}
	return nil
}
