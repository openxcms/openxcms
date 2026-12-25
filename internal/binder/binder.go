// Package binder builds the OPEN x CMS documentation binder: a static,
// read-only dashboard of tiles, in groups, over the project's documents
// (docs/binder.md). No service runs it: Build writes the page, its styles,
// the catalog, and a copy of each listed document into a directory any web
// server can serve, such as openxcms.org/docs/.
//
// The page and its styles come from the Q5 binder. The catalog is
// docs/binder.json. Only the documents the catalog lists are copied, so the
// site holds no other file of the repository. Moving and resizing groups is
// kept in each browser (localStorage); nothing is written back.
package binder

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed web/index.html web/styles.css web/layout.js
var web embed.FS

// Kinds of tile the binder shows.
var documentTypes = map[string]bool{"markdown": true, "html": true, "text": true, "json": true, "image": true}

// A Link tile opens another part of this site, such as the configuration
// area: a relative address of one folder beside the binder's, such as
// "../config/". It names no document and never leads off the site.
var linkPattern = regexp.MustCompile(`^\.\./[a-z][a-z0-9-]*/$`)

// Image file extensions an Image tile may name.
var imageTypes = map[string]bool{".svg": true, ".png": true}

// MaxDocument limits the size of one document.
const MaxDocument = 4 << 20

// FilesDir is the folder of the site that holds the documents' copies.
const FilesDir = "files"

// Catalog is docs/binder.json, as far as the build needs it.
type Catalog struct {
	Groups []struct {
		Label string `json:"label"`
		Tiles []Tile `json:"tiles"`
	} `json:"groups"`
}

// Tile is one tile of the catalog. A Group tile holds tiles of its own. A
// tile with a Ref points to the document another tile lists, and may
// describe it anew; it has no type, file or title.
type Tile struct {
	Title    string `json:"title"`
	Type     string `json:"type"`
	Filename string `json:"filename"`
	Href     string `json:"href"`
	Ref      string `json:"ref"`
	Tiles    []Tile `json:"tiles"`
}

// Site is a checked catalog, ready to build.
type Site struct {
	root    string
	catalog []byte
	files   map[string]bool // relative filename → is an image
}

// Load reads and checks the catalog. Every tile must be of a known type and
// name a file under root that exists, is not hidden, and is not too large.
func Load(root, catalog string) (*Site, error) {
	raw, err := os.ReadFile(catalog)
	if err != nil {
		return nil, err
	}
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("binder: %s: %w", catalog, err)
	}
	s := &Site{root: root, catalog: raw, files: map[string]bool{}}
	var refs []string
	for _, g := range c.Groups {
		tiles := make([]Tile, 0, len(g.Tiles))
		for _, t := range g.Tiles {
			if strings.ToLower(t.Type) != "group" {
				tiles = append(tiles, t)
				continue
			}
			if t.Title == "" || len(t.Tiles) == 0 || t.Filename != "" || t.Href != "" || t.Ref != "" {
				return nil, fmt.Errorf("binder: group tile %q in %q needs a title and tiles, and no file, href or ref", t.Title, g.Label)
			}
			for _, u := range t.Tiles {
				if strings.ToLower(u.Type) == "group" {
					return nil, fmt.Errorf("binder: group tile %q holds another group; groups nest once", t.Title)
				}
			}
			tiles = append(tiles, t.Tiles...)
		}
		for _, t := range tiles {
			if len(t.Tiles) > 0 {
				return nil, fmt.Errorf("binder: tile %q: only a Group tile holds tiles", t.Title)
			}
			if t.Ref != "" {
				if t.Title != "" || t.Type != "" || t.Filename != "" || t.Href != "" {
					return nil, fmt.Errorf("binder: the reference to %s has a title, type, filename or href; those come from the document's own tile", t.Ref)
				}
				refs = append(refs, t.Ref)
				continue
			}
			kind := strings.ToLower(t.Type)
			if kind == "link" {
				if t.Filename != "" || !linkPattern.MatchString(t.Href) {
					return nil, fmt.Errorf("binder: link tile %q needs an href of another part of this site, such as ../config/, and no filename", t.Title)
				}
				continue
			}
			if !documentTypes[kind] {
				return nil, fmt.Errorf("binder: tile %q in %q has type %q; use Markdown, HTML, Text, JSON, Image, or Link", t.Title, g.Label, t.Type)
			}
			if t.Href != "" {
				return nil, fmt.Errorf("binder: tile %q: only a Link tile has an href", t.Title)
			}
			name, err := clean(t.Filename)
			if err != nil {
				return nil, fmt.Errorf("binder: tile %q: %w", t.Title, err)
			}
			image := kind == "image"
			if image && !imageTypes[strings.ToLower(path.Ext(name))] {
				return nil, fmt.Errorf("binder: image tile %q must name an .svg or .png file", t.Title)
			}
			if kind == "html" && strings.ToLower(path.Ext(name)) != ".html" {
				return nil, fmt.Errorf("binder: HTML tile %q must name an .html file", t.Title)
			}
			info, err := os.Stat(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return nil, fmt.Errorf("binder: tile %q: %w", t.Title, err)
			}
			if !info.Mode().IsRegular() || info.Size() > MaxDocument {
				return nil, fmt.Errorf("binder: tile %q: %s is not a file of at most %d bytes", t.Title, name, MaxDocument)
			}
			if _, listed := s.files[name]; listed {
				return nil, fmt.Errorf("binder: tile %q: %s already has a tile; use a ref to it", t.Title, name)
			}
			s.files[name] = image
		}
	}
	for _, ref := range refs {
		if _, listed := s.files[ref]; !listed {
			return nil, fmt.Errorf("binder: a reference names %s, which has no tile", ref)
		}
	}
	if len(s.files) == 0 {
		return nil, errors.New("binder: the catalog has no documents")
	}
	return s, nil
}

// clean checks a catalog filename: relative, inside the repository, and not
// a hidden file.
func clean(name string) (string, error) {
	c := path.Clean(name)
	if name == "" || path.IsAbs(name) || c != name || strings.HasPrefix(c, "../") || c == ".." {
		return "", fmt.Errorf("filename %q must be a clean path relative to the repository", name)
	}
	for _, part := range strings.Split(c, "/") {
		if strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("filename %q names a hidden file", name)
		}
	}
	return c, nil
}

// Documents lists the catalog's files, sorted.
func (s *Site) Documents() []string {
	out := make([]string, 0, len(s.files))
	for name := range s.files {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Served is the path under the site at which a document's copy is served.
// A text document, an HTML page included, gets ".txt" added, so a web server
// serves it as plain text whatever its name, and does not refuse a name such
// as AGENTS.md or a .sql file. An HTML page is never served as a page of the
// site: the binder draws it, keeping only safe elements. An image keeps its
// name, so it is served as an image.
func (s *Site) Served(name string) string {
	if s.files[name] {
		return FilesDir + "/" + name
	}
	return FilesDir + "/" + name + ".txt"
}

// Build writes the site into out: index.html, styles.css, data.json, and
// files/ with a copy of each document. It replaces what a previous build
// wrote there, and leaves nothing of an older catalog behind.
func (s *Site) Build(out string) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(out, ".build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range []string{"index.html", "styles.css"} {
		body, _ := web.ReadFile("web/" + name)
		if err := os.WriteFile(filepath.Join(stage, name), body, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(stage, "data.json"), s.catalog, 0o644); err != nil {
		return err
	}
	for _, name := range s.Documents() {
		body, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		dest := filepath.Join(stage, filepath.FromSlash(s.Served(name)))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, body, 0o644); err != nil {
			return err
		}
	}
	// Swap in the new build: the old files/ goes, the new one takes its place.
	if err := os.RemoveAll(filepath.Join(out, FilesDir)); err != nil {
		return err
	}
	for _, name := range []string{FilesDir, "data.json", "styles.css", "index.html"} {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(out, name)); err != nil {
			return err
		}
	}
	return nil
}

// Styles is the binder's stylesheet, which the configuration area
// (internal/configarea) shares so the two pages look alike.
func Styles() []byte {
	b, _ := web.ReadFile("web/styles.css")
	return b
}

// ServeLayout supplies the shared layout editor for the two staff binders.
func ServeLayout(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	body, _ := web.ReadFile("web/layout.js")
	_, _ = w.Write(body)
}
