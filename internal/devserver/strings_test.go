package devserver

import (
	"strings"
	"testing"
	"time"
)

// Search over cases opened this session.
func TestSessionSearchText(t *testing.T) {
	for _, tc := range []struct {
		name, q string
		text    []string
		want    bool
	}{
		{"words from two fields", "ruiz gc", []string{"GC-2027-7", "Estate of Ruiz"}, true},
		{"a number without its dashes", "gc20277", []string{"GC-2027-7"}, true},
		{"part of a number after a dash", "2027", []string{"GC-2027-7"}, true},
		{"capitals with accents", "JOSÉ", []string{"josé núñez"}, true},
		{"without its accent it is another word", "jose", []string{"José"}, false},
		{"the middle of a word", "uiz", []string{"Ruiz"}, false},
		{"marks alone", "--- !", []string{"a"}, false},
		{"one word missing", "ruiz zz", []string{"Ruiz"}, false},
		{"nothing to search", "a", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matches(tc.q, tc.text...); got != tc.want {
				t.Errorf("%q in %q: %v", tc.q, tc.text, got)
			}
		})
	}
}

func TestStandInText(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"a note of 81 letters of two bytes", preview(strings.Repeat("é", 81)), strings.Repeat("é", 80) + "…"},
		{"a note that fits", preview("é"), "é"},
		{"an account's address", rowPath("account", "a1"), "/api/v1/accounts/a1"},
		{"a hearing's address", rowPath("hearing", "h1"), "/api/v1/hearings/h1"},
		{"a row's key", rowKey("party", "p1"), "party/p1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, given, now, want string }{
		{"Sunday belongs to the week before", "", "2027-03-07T12:00:00-08:00", "2027-03-01T00:00:00-08:00"},
		{"Monday in UTC, Sunday in the court", "", "2027-03-08T05:00:00Z", "2027-03-01T00:00:00-08:00"},
		{"the week the clocks change", "", "2027-03-16T09:00:00-07:00", "2027-03-15T00:00:00-07:00"},
		{"a week that starts last year", "", "2027-01-01T09:00:00-08:00", "2026-12-28T00:00:00-08:00"},
		{"a day asked for is not moved", "2027-03-04", "2027-01-01T09:00:00Z", "2027-03-04T00:00:00-08:00"},
		{"a day that never was", "2027-02-29", "2027-01-01T09:00:00Z", ""},
	} {
		t.Run("week: "+tc.name, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			got, ok := weekStart(tc.given, now, loc)
			if ok != (tc.want != "") || (ok && got.Format(time.RFC3339) != tc.want) {
				t.Errorf("%s %v", got.Format(time.RFC3339), ok)
			}
		})
	}
}

// What the stand-in refuses, and the words it uses: exact limits counted in
// characters, and records named wrongly.
func TestStandInRefusals(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)
	expect(t, "filing", celia.run("filing.submit", "file", nil, packetInput(t, "GC-PETITION-PACKET", false)), "committed")
	c := testData.WithoutConfidential().Cases[0]
	enye := func(n int) string { return strings.Repeat("ñ", n) }
	many := make([]any, MaxRecipients+1)
	for i := range many {
		many[i] = map[string]any{"kind": "user", "id": danielID}
	}
	on := func(id string) map[string]string { return map[string]string{"list": id} }
	table := func(name string, more map[string]any) map[string]any {
		more["table"] = name
		return more
	}
	for i, tc := range []struct {
		name   string
		who    *session
		typ    string
		target map[string]string
		input  map[string]any
		want   string // "" commits
	}{
		{"a flag to text", rosa, "note.flag", on(c.ID), table("court_case", map[string]any{"text": "x", "recipients": "all"}), "Recipients must be a list."},
		{"a flag to 21 people", rosa, "note.flag", on(c.ID), table("court_case", map[string]any{"text": "x", "recipients": many}), "at most 20"},
		{"a note one character too long", rosa, "note.add", on(c.ID), table("court_case", map[string]any{"text": enye(MaxMessageRunes + 1)}), "limited to 4000 characters"},
		{"a note exactly at the limit", rosa, "note.add", on(c.ID), table("court_case", map[string]any{"text": enye(MaxMessageRunes)}), ""},
		{"a note on nothing known", rosa, "note.add", on("' OR 1=1"), table("court_case", map[string]any{"text": "x"}), "known"},
		{"an annotation of a case nobody knows", rosa, "annotation.set", on("c-ñ"), table("court_case", map[string]any{"changes": []any{map[string]any{"column": "judge", "value": "x"}}}), "known case or party"},
		{"an annotation of a hearing", rosa, "annotation.set", on("h-7"), table("hearing", map[string]any{"changes": []any{}}), "Only cases and parties"},
		{"a docket entry too long", rosa, "docket.addEntry", on(c.ID), map[string]any{"text": enye(20001)}, "limited to"},
		{"a docket entry of spaces", rosa, "docket.addEntry", on(c.ID), map[string]any{"text": "\u00a0 \t"}, "."},
		{"a task put aside that is not there", rosa, "task.pause", on("w-999"), map[string]any{"until": "2027-02-03"}, "Only a task you can see"},
		{"a task put aside until no day", rosa, "task.pause", on("w-1"), map[string]any{"until": "2027-02-30"}, "Choose the day"},
		{"a task put aside for years", rosa, "task.pause", on("w-1"), map[string]any{"until": "2099-01-01"}, "at most 90 days"},
		{"a judge who is not one", rosa, "case.assignJudge", on(c.ID), map[string]any{"judgeId": rosaID}, "active judicial officer"},
		{"a judge nobody knows", rosa, "filing.assignJudge", on("w-1"), map[string]any{"judgeId": ""}, "active judicial officer"},
		{"a review without findings", daniel, "review.recommend", on("w-1"), map[string]any{"text": " "}, "."},
		{"a review of nothing", daniel, "review.question", on("w-999"), map[string]any{"text": enye(9000)}, "."},
		{"a reminder in no case", rosa, "deadline.remind", on("c-none"), nil, "Choose a case"},
		{"a hearing in no case", rosa, "hearing.set", on("c-none"), nil, "Choose a case"},
		{"a filing accepted that is not there", rosa, "filing.accept", on("w-404"), nil, "Choose a filing"},
		{"a concern cleared on nothing", rosa, "concern.clear", on("w-404"), map[string]any{"code": "x"}, "Only a filing you can see"},
		{"a concern without a name", rosa, "concern.clear", on("w-1"), map[string]any{}, "Choose what to clear."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := tc.who.run(tc.typ, "refuse-"+string(rune('a'+i)), tc.target, tc.input)
			got, _ := ev["reason"].(string)
			if (ev["outcome"] == "committed") != (tc.want == "") || !strings.Contains(got, tc.want) {
				t.Errorf("%v %q, want %q", ev["outcome"], got, tc.want)
			}
		})
	}
}
