package history

import (
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// PostgreSQL writes the days a name was good as a range.
func TestRangeText(t *testing.T) {
	for _, tc := range []struct {
		name, in, from, to string
		ok                 bool
	}{
		{"two days", "[2027-01-01,2028-02-29)", "2027-01-01", "2028-02-29", true},
		{"no end", "[2027-01-01,)", "2027-01-01", "", true},
		{"no start", "[,2027-01-01)", "", "", false},
		{"an end that is included", "[2027-01-01,2027-02-01]", "", "", false},
		{"a start that is not", "(2027-01-01,)", "", "", false},
		{"the empty range", "empty", "", "", false},
		{"no comma", "[2027-01-01)", "", "", false},
		{"an end that never was", "[2027-01-01,2027-02-30)", "", "", false},
		{"a time", "[2027-01-01 00:00,)", "", "", false},
		{"three dates", "[2027-01-01,2027-01-02,2027-01-03)", "", "", false},
		{"nothing", "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, to, err := validBounds(tc.in)
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
			if !tc.ok {
				return
			}
			want := calendar.Date{}
			if tc.to != "" {
				want = calendar.MustDate(tc.to)
			}
			if from != calendar.MustDate(tc.from) || to != want {
				t.Errorf("%v %v", from, to)
			}
			if got := dateRange(from, to); got != tc.in {
				t.Errorf("written back as %q", got)
			}
		})
	}
	t.Run("a value that is not text", func(t *testing.T) {
		if _, _, err := validBounds(7); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("a copy does not share its changes", func(t *testing.T) {
		a := map[string]any{"name": "Ruiz"}
		b := clone(a)
		Source{Kind: "order"}.apply(b)
		if len(a) != 1 || b["source_kind"] != "order" || b["authority"] != nil || b["name"] != "Ruiz" {
			t.Errorf("%v %v", a, b)
		}
		Source{Authority: "Rule 5"}.apply(b)
		if b["authority"] != "Rule 5" {
			t.Errorf("%v", b)
		}
	})
}
