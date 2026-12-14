package api

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// undocumented are routes the API serves that no OpenAPI document under
// schemas/ describes yet (engineering backlog, item 49). Remove a route from
// this list in the change that documents it; never add one.
var undocumented = []string{
	"GET /bookmarks",
	"GET /calendars",
	"GET /calendars/{}/settings",
	"GET /cases/{}/history",
	"GET /conversations",
	"GET /conversations/",
	"GET /dashboard/annotations",
	"GET /dashboard/changes",
	"GET /dashboard/flags",
	"GET /events",
	"GET /filings/{}/items/{}",
	"GET /filings/{}/items/{}/file",
	"GET /hearing-week",
	"GET /hearings/{}",
	"GET /hearings/{}/history",
	"GET /notices",
	"GET /parties/{}",
	"GET /queues",
	"GET /queues/{}/tasks",
	"GET /search",
	"GET /tasks/{}",
}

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
			switch m[2] {
			case "b": // the API base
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

// Every route the API serves has an OpenAPI contract (AGENTS.md: a change
// is done when its contracts are updated), apart from the known gaps above,
// which may only shrink.
func TestRoutesHaveContracts(t *testing.T) {
	ops := documented(t)
	routes := apiRoutes(t)
	for _, r := range routes {
		if !ops[r] && !slices.Contains(undocumented, r) {
			t.Errorf("%s has no OpenAPI contract under schemas/", r)
		}
	}
	for _, r := range undocumented {
		if ops[r] {
			t.Errorf("%s is documented now: remove it from undocumented", r)
		}
		if !slices.Contains(routes, r) {
			t.Errorf("%s is no longer served: remove it from undocumented", r)
		}
	}
}
