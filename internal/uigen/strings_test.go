package uigen

import "testing"

func TestPatternText(t *testing.T) {
	for _, tc := range []struct {
		name, pattern, id string
		want              bool
	}{
		{"everything", "*", "case.seal", true},
		{"a family", "case.*", "case.seal", true},
		{"a family is not its name", "case.*", "case", false},
		{"a family whose name starts the same", "case.*", "caselist.open", false},
		{"a deeper family", "a.b.*", "a.b.c.d", true},
		{"one command", "case.seal", "case.sealed", false},
		{"capitals matter", "Case.*", "case.seal", false},
	} {
		t.Run("command: "+tc.name, func(t *testing.T) {
			if got := matchCommand(tc.pattern, tc.id); got != tc.want {
				t.Errorf("%v", got)
			}
		})
	}
	for _, tc := range []struct {
		name, source, path string
		want               bool
	}{
		{"a record", "/api/v1/cases/{id}", "/api/v1/cases/c-1", true},
		{"a record's own part", "/api/v1/cases/{id}", "/api/v1/cases/c-1/notes", false},
		{"no record", "/api/v1/cases/{id}", "/api/v1/cases/", false},
		{"a point in the address is a point", "/v1.0/{id}", "/v1x0/a", false},
		{"two records", "/a/{x}/b/{y}", "/a/1/b/2", true},
		{"something in front", "/a/{x}", "/z/a/1", false},
	} {
		t.Run("address: "+tc.name, func(t *testing.T) {
			if got := sourcePattern(tc.source).MatchString(tc.path); got != tc.want {
				t.Errorf("%v", got)
			}
		})
	}
	t.Run("a question is not part of an address", func(t *testing.T) {
		if sourcePath("/a?b=/c?d") != "/a" || sourcePath("/a") != "/a" {
			t.Error(sourcePath("/a?b=/c?d"))
		}
	})
}
