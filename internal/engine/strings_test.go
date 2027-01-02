package engine

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMoneyText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     int64
		ok       bool
	}{
		{"fifteen digits do not overflow", "999999999999999.99 USD", 99999999999999999, true},
		{"sixteen digits", "1000000000000000 USD", 0, false},
		{"less than nothing by a cent", "-0.01 USD", -1, true},
		{"nothing owed back", "-0 USD", 0, true},
		{"two spaces before the currency", "5  USD", 0, false},
		{"a line break after it", "5 USD\n", 0, false},
		{"a comma", "1,000 USD", 0, false},
		{"a plus sign", "+5 USD", 0, false},
		{"digits of another script", "５ USD", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := ParseMoney(tc.in)
			if (err == nil) != tc.ok || m.Minor != tc.want {
				t.Errorf("%q: %+v %v", tc.in, m, err)
			}
		})
	}
}

// What an event's fields accept, by the type the definition gives them.
func TestInputText(t *testing.T) {
	v := &Version{lists: map[string]map[string]bool{"relation": {"spouse": true}}}
	c := &Case{Participants: []Participant{{ID: "p1"}}}
	for _, tc := range []struct {
		name, typ string
		in        any
		want      string // as printed, empty when refused
	}{
		{"one line of 500 letters of two bytes", "string", strings.Repeat("ñ", 500), strings.Repeat("ñ", 500)},
		{"501 letters", "string", strings.Repeat("ñ", 501), ""},
		{"a line break in one line", "string", "a\rb", ""},
		{"a line break in a text", "text", "a\nb", "a\nb"},
		{"spaces that are not text", "text", "\u2003 \n", ""},
		{"a number for text", "text", int64(5), ""},
		{"text for a whole number", "integer", "5", ""},
		{"a whole number", "integer", int64(5), "5"},
		{"a word for a yes", "boolean", "true", ""},
		{"a no", "boolean", false, "false"},
		{"a leap day", "date", "2028-02-29", "2028-02-29"},
		{"a day with a time", "date", "2028-02-29T00:00:00Z", ""},
		{"a time without its offset", "instant", "2028-02-29T09:00:00", ""},
		{"a time with a half-hour offset", "instant", "2028-02-29T09:00:00+05:30", "2028-02-29T09:00:00+05:30"},
		{"money becomes cents", "money", "12.05 USD", "map[currency:USD minor:1205]"},
		{"money as a number", "money", int64(12), ""},
		{"a code on the list", "code", "spouse", "spouse"},
		{"a code in capitals", "code", "Spouse", ""},
		{"someone in the case", "participantRef", "p1", "p1"},
		{"someone who is not", "participantRef", "p2", ""},
		{"a type nobody defined", "color", "red", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.checkValue(&Field{CodeList: "relation"}, tc.typ, tc.in, c)
			if (err == nil) != (tc.want != "") || (err == nil && fmt.Sprint(got) != tc.want) {
				t.Errorf("%v, %v", got, err)
			}
		})
	}
	t.Run("every part of a list is checked", func(t *testing.T) {
		f := &Field{Items: "date"}
		if got, err := v.checkValue(f, "list", []any{"2027-01-01", "2027-02-29"}, nil); err == nil {
			t.Error(got)
		}
		if got, err := v.checkValue(f, "list", []any{"2027-01-01"}, nil); err != nil || fmt.Sprint(got) != "[2027-01-01]" {
			t.Error(got, err)
		}
		if _, err := v.checkValue(f, "list", "2027-01-01", nil); err == nil {
			t.Error("text taken for a list")
		}
	})
	t.Run("nobody is in a case that is not open", func(t *testing.T) {
		if _, err := v.checkValue(&Field{}, "participantRef", "p1", nil); err == nil {
			t.Error("accepted")
		}
	})
}

func TestWholeNumbersOnly(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"a large number keeps every digit", `{"a":9007199254740993}`, "map[a:9007199254740993]"},
		{"a decimal deep inside", `{"a":[{"b":1.5}]}`, ""},
		{"a whole number written as a decimal", `{"a":1.0}`, ""},
		{"an exponent", `{"a":1e3}`, ""},
		{"too large", `{"a":9223372036854775808}`, ""},
		{"digits in text are text", `{"a":["1.5",null,true]}`, "map[a:[1.5 <nil> true]]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in map[string]any
			dec := json.NewDecoder(strings.NewReader(tc.in))
			dec.UseNumber()
			if err := dec.Decode(&in); err != nil {
				t.Fatal(err)
			}
			got, err := normalize(in)
			if (err == nil) != (tc.want != "") || (err == nil && fmt.Sprint(got) != tc.want) {
				t.Errorf("%v, %v", got, err)
			}
		})
	}
	t.Run("what JSON cannot hold", func(t *testing.T) {
		if _, err := normalize(map[string]any{"a": func() {}}); err == nil {
			t.Error("accepted")
		}
	})
}

func TestDocumentsAndSeenText(t *testing.T) {
	item := func(kind, review, doc string, lead bool) any {
		return map[string]any{"kind": kind, "review": review, "document": doc, "lead": lead}
	}
	in := map[string]any{"filing": map[string]any{"items": []any{item("petition", "accepted", "d1", true), item("oath", "accepted", "d2", false), item("bond", "rejected", "d3", true), item("list", "accepted", "", true), "junk"}},
		"order": map[string]any{"document": "o1"}, "documents": []any{map[string]any{"kind": "letters"}}}
	for which, want := range map[string][]string{"lead": {"d1"}, "all": {"d1", "d2"}, "order": {"o1"}, "none": nil} {
		t.Run("documents: "+which, func(t *testing.T) {
			if got := documents(which, in); !slices.Equal(got, want) {
				t.Errorf("%q", got)
			}
		})
	}
	for kind, want := range map[string]bool{"petition": true, "bond": false, "letters": true, "Petition": false} {
		t.Run("a document of kind "+kind, func(t *testing.T) {
			if got := hasDocument(in, kind); got != want {
				t.Errorf("%v", got)
			}
		})
	}
	t.Run("an expression shows only what it names", func(t *testing.T) {
		got := seen(`input.casework == "today's" && actor.id != ""`, map[string]any{"case": 1, "input": 2, "actor": 3, "today": 4})
		if len(got) != 3 || got["input"] != 2 || got["actor"] != 3 || got["today"] != 4 { // "today" is named inside the text; "casework" is not "case"
			t.Errorf("%v", got)
		}
	})
	t.Run("a state is read by its name", func(t *testing.T) {
		v := &Version{states: map[string]*State{"under_supervision": {Name: "Under Supervision"}}}
		if v.stateName("under_supervision") != "under supervision" || v.stateName("lost") != "lost" {
			t.Error("stateName")
		}
	})
}
