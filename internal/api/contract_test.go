package api

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var (
	// s.mux.HandleFunc("GET "+b+"/cases/{id}", …) and "GET "+p+"search".
	reRoute = regexp.MustCompile(`HandleFunc\("(GET|POST|PUT|PATCH|DELETE) "\s*\+\s*(\w+)\s*\+\s*"([^"]*)"`)
	reParam = regexp.MustCompile(`\{[^}]+\}`)
)

// apiRoutes reads the routes the package registers, as "METHOD /path" with
// parameters written {} and the base path left off.
func apiRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reRoute.FindAllStringSubmatch(string(src), -1) {
			path := m[3]
			if strings.HasSuffix(path, "/conversations/") {
				path += courtNoticesConv
			}
			switch m[2] {
			case "b": // the API base
			case "dev": // the development build's user switcher
				continue
			case "p": // the public prefix, base + "/public/"
				path = "/public/" + path
			default:
				t.Fatalf("%s: a route on an unknown prefix %q", f, m[2])
			}
			out = append(out, m[1]+" "+reParam.ReplaceAllString(path, "{}"))
		}
	}
	if len(out) < 30 {
		t.Fatalf("found only %d routes: the pattern no longer matches how routes are registered", len(out))
	}
	return out
}

// documented reads every operation in schemas/*.openapi.yaml, each of which
// must parse.
func documented(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("../../schemas/*.openapi.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no OpenAPI documents: %v", err)
	}
	ops := map[string]bool{}
	for _, f := range files {
		// The external reader has different permissions and response types.
		if filepath.Base(f) == "reader.openapi.yaml" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Paths map[string]map[string]any `yaml:"paths"`
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Errorf("%s does not parse: %v", filepath.Base(f), err)
			continue
		}
		for p, methods := range doc.Paths {
			for m := range methods {
				switch m := strings.ToUpper(m); m {
				case "GET", "POST", "PUT", "PATCH", "DELETE":
					ops[m+" "+reParam.ReplaceAllString(strings.TrimPrefix(p, "/api/v1"), "{}")] = true
				}
			}
		}
	}
	return ops
}

// Every workspace route needs its own contract, even where the reader
// happens to expose the same path.
func TestRoutesHaveContracts(t *testing.T) {
	ops := documented(t)
	for _, r := range apiRoutes(t) {
		if !ops[r] {
			t.Errorf("%s has no OpenAPI contract under schemas/", r)
		}
	}
}
