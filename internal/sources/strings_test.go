package sources

import (
	"slices"
	"testing"
)

func TestTableText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"a row", "| SH-1 | Text |  | ND |", []string{"SH-1", "Text", "", "ND"}},
		{"spaces around the row", "  |a|b|  ", []string{"a", "b"}},
		{"an empty last cell is lost with its bars", "| a | b ||", []string{"a", "b"}},
		{"no bars", "text", []string{"text"}},
	} {
		t.Run("cells: "+tc.name, func(t *testing.T) {
			if got := cells(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("%q", got)
			}
		})
	}
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"commas alone", ", ,", nil},
		{"brackets inside brackets", "A (b (c, d), e), F", []string{"A (b (c, d), e)", "F"}},
		{"a comma in a quotation inside brackets", `A ("x, y"), B`, []string{`A ("x, y")`, "B"}},
		{"letters of several bytes", "Señal–1, 日本", []string{"Señal–1", "日本"}},
		{"a bracket that never closes keeps the rest", "A (b, c", []string{"A (b, c"}},
	} {
		t.Run("split: "+tc.name, func(t *testing.T) {
			if got := split(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("%q", got)
			}
		})
	}
}
