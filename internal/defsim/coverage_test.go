package defsim

import (
	"os"
	"regexp"
	"testing"
)

// Every pilot, civil, criminal and traffic requirement has a row in the coverage
// table, and the table names no requirement that was retired.
func TestCoverageListsEveryRequirement(t *testing.T) {
	id := regexp.MustCompile(`(?m)^\| ((?:GC|CV|CR|TR)-\d+) \|`)
	ids := func(path string) map[string]bool {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, m := range id.FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = true
		}
		return out
	}
	want := ids("../../docs/requirements/civil.md")
	for k := range ids("../../docs/requirements/criminal.md") {
		want[k] = true
	}
	for k := range ids("../../docs/requirements/guardianship.md") {
		want[k] = true
	}
	got := ids("../../docs/requirements/coverage.md")
	if len(want) < 120 {
		t.Fatalf("read only %d requirements", len(want))
	}
	for k := range want {
		if !got[k] {
			t.Errorf("%s has no row in coverage.md", k)
		}
	}
	for k := range got {
		if !want[k] {
			t.Errorf("coverage.md lists %s, which no requirements file has", k)
		}
	}
}
