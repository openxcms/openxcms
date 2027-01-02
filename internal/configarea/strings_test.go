package configarea

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestCronText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"a step of nothing never comes round", "*/0 * * * *", "field 1"},
		{"a step of nothing in a range", "0 1-5/0 * * *", "field 2"},
		{"a range that runs backwards", "0 5-1 * * *", "field 2"},
		{"a range of one", "0 5-5 * * *", ""},
		{"a step after a range", "0-30/10 * * * *", ""},
		{"both names of Sunday", "0 0 * * 0,7", ""},
		{"an eighth weekday", "0 0 * * 8", "field 5"},
		{"a thirteenth month", "0 0 1 13 *", "field 4"},
		{"a number too long to be one", "99999999999999999999 * * * *", "field 1"},
		{"a list that ends in a comma", "1, * * * *", "field 1"},
		{"a negative minute", "-1 * * * *", "field 1"},
		{"tabs and spaces between", "0\t2  *\t* *", ""},
		{"the second field of a list is wrong", "0 1,24 * * *", "field 2"},
		{"no schedule", "", "five fields"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkCron(tc.in)
			if (err == nil) != (tc.want == "") || (err != nil && !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("%q: %v", tc.in, err)
			}
		})
	}
}

func TestCatalogFileText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"a file in a folder", "ui/roles/clerk.roles.json", true},
		{"out of the folder and back", "ui/../ui/a.json", false},
		{"above the root", "../secrets.json", false},
		{"the folder above alone", "..", false},
		{"from the root of the disk", "/etc/passwd", false},
		{"a hidden folder", "ui/.git/config", false},
		{"a slash at the end", "ui/roles/", false},
		{"three points are a hidden name", ".../a", false},
		{"a doubled slash", "ui//a.json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkFile(tc.in); (err == nil) != tc.ok {
				t.Errorf("%q: %v", tc.in, err)
			}
		})
	}
	t.Run("a file's format comes from its ending", func(t *testing.T) {
		for file, want := range map[string]string{"a.JSON": "JSON", "a.yml": "YAML", "b.packet.yaml": "YAML", "json": "Text", "a.json.txt": "Text"} {
			if got := (&Item{File: file}).Format(); got != want {
				t.Errorf("%s: %s", file, got)
			}
		}
	})
}

func TestSettingText(t *testing.T) {
	low, high := -1.5, 10.0
	opts := []string{"off", "on"}
	for _, tc := range []struct {
		name string
		s    Setting
		in   any
		want any // nil when refused
	}{
		{"a number with spaces", Setting{Type: "number"}, " 12 ", 12.0},
		{"a number with an exponent", Setting{Type: "number"}, "1e3", 1000.0},
		{"not a number, by name", Setting{Type: "number"}, "NaN", nil},
		{"without end", Setting{Type: "number"}, "Inf", nil},
		{"without end, as a number", Setting{Type: "number"}, math.Inf(1), nil},
		{"a number from JSON", Setting{Type: "number"}, json.Number("7"), 7.0},
		{"broken JSON", Setting{Type: "number"}, json.Number("7x"), nil},
		{"a number from the catalog", Setting{Type: "number", Min: &low, Max: &high}, 10, 10.0},
		{"under a limit that is a fraction", Setting{Type: "number", Min: &low}, -2, nil},
		{"spaces around a choice", Setting{Type: "choice", Options: opts}, " on ", "on"},
		{"a choice in capitals", Setting{Type: "choice", Options: opts}, "ON", nil},
		{"one word for a list", Setting{Type: "choices", Options: opts}, "on", nil},
		{"a number in a list", Setting{Type: "choices", Options: opts}, []any{1}, nil},
		{"a schedule that is wrong", Setting{Type: "schedule"}, "* * *", nil},
		{"a schedule with spaces around", Setting{Type: "schedule"}, " 0 2 * * * ", "0 2 * * *"},
		{"an address with a line break", Setting{Type: "url"}, "https://x.invalid/\nHost: y", nil},
		{"a secret's name that climbs", Setting{Type: "secret_ref"}, "../root", nil},
		{"text that is a list", Setting{Type: "text"}, []any{"a"}, nil},
		{"500 letters of two bytes", Setting{Type: "text"}, strings.Repeat("ñ", 500), strings.Repeat("ñ", 500)},
		{"501 letters", Setting{Type: "text"}, strings.Repeat("ñ", 501), nil},
		{"a yes", Setting{Type: "boolean"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.s.Normalize(tc.in)
			if (err == nil) != (tc.want != nil) || got != tc.want {
				t.Errorf("%v, %v; want %v", got, err, tc.want)
			}
		})
	}
	t.Run("a list from the catalog in its order", func(t *testing.T) {
		got, err := (Setting{Type: "choices", Options: opts}).Normalize([]string{"on", "off", "on"})
		if err != nil || strings.Join(got.([]string), " ") != "off on" {
			t.Errorf("%v %v", got, err)
		}
	})
	t.Run("a limit is named as it was written", func(t *testing.T) {
		if _, err := (Setting{Type: "number", Min: &low}).Normalize(-2); err == nil || err.Error() != "must be at least -1.5" {
			t.Error(err)
		}
	})
}

func TestCatalogMistakesAreNamed(t *testing.T) {
	const good = `brand: { name: N, label: L }
kinds:
  integration: { sections: [ { label: S, settings: [ { key: host, label: Host, takes_effect: now, type: text, default: "" } ] } ] }
  database: { sections: [ { label: S, settings: [ { key: port, label: Port, takes_effect: now, type: number, default: 5, min: 1, max: 9 } ] } ] }
areas:
  - { id: main, label: Main, items: [ { id: one, title: One, kind: database }, { id: two, title: Two, kind: integration, directions: [incoming] } ] }
`
	if _, err := Parse([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, from, to, want string }{
		{"a brand without a name", "name: N", `name: ""`, "brand needs a name and a label"},
		{"a section without a label", "label: S, settings: [ { key: host", `label: "", settings: [ { key: host`, "a section needs a label and settings"},
		{"one setting twice", "default: \"\" } ]", "default: \"\" }, { key: host, label: H, takes_effect: now, type: text, default: \"\" } ]", "setting host twice"},
		{"a part for each of nothing", "type: text,", "type: text, per: city,", "per must be replica"},
		{"a least above the most", "min: 1", "min: 10", "min above max"},
		{"an area in capitals", "id: main", "id: Main", `area "Main" needs an id`},
		{"one item twice", "id: two", "id: one", "item one twice"},
		{"a database with directions", "kind: database }", "kind: database, directions: [incoming] }", "an integration, and nothing else, has directions"},
		{"a direction up", "[incoming]", "[upward]", "directions are incoming, outgoing, or both"},
		{"one direction twice", "[incoming]", "[incoming, incoming]", "directions are incoming, outgoing, or both"},
		{"a default out of its limits", "kind: database }", "kind: database, defaults: { port: 10 } }", "default port: must be at most 9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(good, tc.from) {
				t.Fatal("test setup")
			}
			if _, err := Parse([]byte(strings.Replace(good, tc.from, tc.to, 1))); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
	if _, err := Load("no/such.yaml"); err == nil {
		t.Error("loaded")
	}
	if nullJSON(nil) != nil || string(nullJSON([]byte("1")).([]byte)) != "1" {
		t.Error("nullJSON")
	}
}
