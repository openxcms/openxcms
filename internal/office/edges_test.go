package office

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The sample agency is made of records the office itself would accept: each
// field is checked as one typed by a user, and each reference names a record
// made before it. Reading them needs no database.
func TestSampleAgencyRecordsAreValid(t *testing.T) {
	q := &request{Context: t.Context(), me: Member{Type: Supervision, Role: "admin"}}
	made := map[string]string{} // record ID to kind
	for _, p := range DevPeople {
		made[p.ID] = "member"
	}
	total := map[string]int{}
	add := func(kind, matter, values string) string {
		k := q.kindOf(kind)
		if k == nil {
			t.Fatalf("no kind %s", kind)
		}
		if k.Matter != (matter != "") {
			t.Errorf("%s: a matter's record outside a matter, or the reverse", kind)
		}
		var in map[string]any
		d := json.NewDecoder(strings.NewReader(values))
		d.UseNumber()
		if err := d.Decode(&in); err != nil {
			t.Fatalf("%s: %v\n%s", kind, err, values)
		}
		for name, v := range in {
			f := k.field(name)
			if f == nil || f.Fixed {
				t.Errorf("%s has no field %s to fill in", kind, name)
				continue
			}
			switch f.Type {
			case "line", "text", "choice", "boolean", "date", "instant", "integer", "money", "number", "answers":
				if _, err := q.check(f, v, matter); err != nil {
					t.Errorf("%s.%s = %v: %v", kind, name, v, err)
				}
			default:
				id, _ := v.(string)
				if of := made[id]; of == "" || (of != f.Type && f.Type != "account") {
					t.Errorf("%s.%s names a %q, not a %s", kind, name, of, f.Type)
				}
			}
		}
		for _, f := range k.Fields {
			if f.Required && !f.Fixed && f.Default == nil && in[f.Name] == nil && f.Name != "fromOn" && f.Name != "openedOn" { // those two start today
				t.Errorf("%s lacks %s", kind, f.Name)
			}
		}
		id := uuid.NewString()
		made[id] = kind
		total[kind]++
		return id
	}
	now := time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC) // a leap day, so dates near it are odd ones
	seedAgency(add, func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) },
		func(n, hour int) string {
			return time.Date(now.Year(), now.Month(), now.Day()+n, hour, 0, 0, 0, time.UTC).Format(time.RFC3339)
		})
	if total["matter"] != 3 || total["assignment"] < 3 || total["instrument"] != 1 {
		t.Errorf("%v", total)
	}
}

// The sample instrument's levels cover every score its questions can give.
func TestSampleInstrumentAddsUp(t *testing.T) {
	var q, l string
	seedAgency(func(kind, _, values string) string {
		if kind == "instrument" {
			var in map[string]any
			if err := json.Unmarshal([]byte(values), &in); err != nil {
				t.Fatal(err)
			}
			q, l = in["questions"].(string), in["levels"].(string)
		}
		return "x"
	}, func(int) string { return "2028-02-29" }, func(int, int) string { return "2028-02-29T09:00:00Z" })
	qs, err := questions(q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bands(l, qs); err != nil {
		t.Error(err)
	}
}

func TestQuestionsWithoutAnswers(t *testing.T) {
	for _, s := range []string{"Work?: none", "Work?: =1, b=2", "Work?: a=1, b", "Work?: a=1, ,b=2", "Work?: a=1, b=２"} {
		if _, err := questions(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

// Something with an end clashes up to that end and not after it.
func TestClashesUseTheRealEnd(t *testing.T) {
	at := func(h, m int) *time.Time {
		x := time.Date(2027, 3, 16, h, m, 0, 0, time.UTC)
		return &x
	}
	list := []entry{{ID: "long", Who: "a", Starts: at(9, 0), Ends: at(12, 0)}, {ID: "inside", Who: "a", Starts: at(11, 59)},
		{ID: "after", Who: "b", Starts: at(12, 0)}, {ID: "other", Who: "b", Starts: at(9, 0), Ends: at(12, 0)}}
	clashes(list)
	b, _ := json.Marshal(list)
	var got []map[string]any
	_ = json.Unmarshal(b, &got)
	said := 0
	for i, e := range got {
		plain, _ := json.Marshal(entry{ID: list[i].ID, Who: list[i].Who, Starts: list[i].Starts, Ends: list[i].Ends})
		one, _ := json.Marshal(e)
		var p map[string]any
		_ = json.Unmarshal(plain, &p)
		plain, _ = json.Marshal(p)
		if string(one) != string(plain) {
			said++
			if i > 1 {
				t.Errorf("%s clashes with nothing", list[i].ID)
			}
		}
	}
	if said != 2 {
		t.Errorf("%d marked, want 2", said)
	}
}

func TestRightsAndProblems(t *testing.T) {
	k := &Kind{Read: []string{"clerk", "admin"}, Write: []string{"admin"}}
	if m := (Member{Role: "clerk"}); !m.may(reads(k)) || m.may(writes(k)) || (Member{Role: "Admin"}).may(writes(k)) || (Member{}).may(reads(k)) {
		t.Error("the wrong rights")
	}
	if got := bad("tooLong", "títuloÑ").Error(); got != "tooLong títuloÑ" {
		t.Error(got)
	}
	if len(Styles()) == 0 {
		t.Error("no styles")
	}
}

// A law office's pages do not exist for a supervision agency.
func TestLawOnly(t *testing.T) {
	ran := 0
	h := law(func(*request) (any, error) { ran++; return "ok", nil })
	if _, err := h(&request{me: Member{Type: Supervision}}); !errors.Is(err, errMissing) || ran != 0 {
		t.Errorf("%v, ran %d", err, ran)
	}
	if v, err := h(&request{me: Member{Type: Law}}); v != "ok" || err != nil || ran != 1 {
		t.Errorf("%v, %v", v, err)
	}
	if fmt.Sprint(errMissing) == "" || http.StatusText(errMissing.status) != "Not Found" {
		t.Error("a missing page is not a 404")
	}
}

func TestValuesOfARecord(t *testing.T) {
	q := &request{Context: t.Context(), me: Member{Type: Law, Role: "admin"}}
	k := &Kind{Name: "thing", Fields: []Field{line("title").must(), pick("tone", "low high").or("low"), line("number").fixed(), line("source").once(), text("note"), yes("done"), money("cost")}}
	for _, tc := range []struct {
		name  string
		in    map[string]any
		isNew bool
		want  string // the error, or the record
	}{
		{"defaults filled in", map[string]any{"title": " Año "}, true, `{"done":false,"title":"Año","tone":"low"}`},
		{"a title of only spaces", map[string]any{"title": " \t"}, true, "required title"},
		{"no title", map[string]any{"tone": "high"}, true, "required title"},
		{"a field nobody defined", map[string]any{"title": "a", "Title": "b"}, true, "invalid Title"},
		{"the office's own number", map[string]any{"title": "a", "number": "7"}, true, "invalid number"},
		{"a source set once", map[string]any{"title": "a", "source": "ñ"}, true, `{"done":false,"source":"ñ","title":"a","tone":"low"}`},
		{"a source changed later", map[string]any{"source": "x"}, false, "invalid source"},
		{"a cleared choice goes back", map[string]any{"tone": ""}, false, `{"tone":"low"}`},
		{"a cleared note stays empty", map[string]any{"note": nil}, false, `{"note":null}`},
		{"a cleared title", map[string]any{"title": ""}, false, "required title"},
		{"a cost with a point", map[string]any{"cost": json.Number("12.50")}, false, "invalid cost"},
		{"a cost below nothing", map[string]any{"cost": json.Number("-1")}, false, "invalid cost"},
		{"a cost in full-width digits", map[string]any{"cost": "１２"}, false, "invalid cost"},
		{"nothing changed", map[string]any{}, false, `{}`},
	} {
		got, err := q.values(k, tc.in, "", tc.isNew)
		b, _ := json.Marshal(got)
		if text := string(b); err != nil && err.Error() != tc.want || err == nil && text != tc.want {
			t.Errorf("%s: %s, %v; want %s", tc.name, text, err, tc.want)
		}
	}
}

// What a role may not see leaves with no trace, whatever the record says.
func TestWhatEachRoleIsShown(t *testing.T) {
	contact := func() record {
		return record{"recordId": "1", "revision": 3, "kind": "person", "name": "Renée Real", "pseudonym": "J. Doe ñ", "protected": true, "phone": "555-0100", "credibility": "c", "doNotRepresentReason": "r"}
	}
	conflict := func() record {
		return record{"decisionReason": "why", "names": []any{"Renée Real", "Other"}, "found": []any{map[string]any{"protected": true, "name": "Renée Real", "matched": "J. Doe ñ"}, map[string]any{"name": "Other", "matched": "O"}, "odd"}}
	}
	see := func(role string, name string, rec record) string {
		b, _ := json.Marshal((&request{me: Member{Role: role}}).shown(&Kind{Name: name}, rec))
		return string(b)
	}
	for _, tc := range []struct {
		role         string
		hides, shows string
	}{
		{"clerk", "Renée|555-0100|credibility|doNotRepresent", "J. Doe ñ|masked"},
		{"advocate", "credibility|doNotRepresent|masked", "Renée|555-0100"},
		{"paralegal", "doNotRepresent", "Renée|credibility"},
		{"attorney", "masked", "credibility|doNotRepresent"},
		{"", "Renée|555-0100", "J. Doe ñ"},
	} {
		got := see(tc.role, "contact", contact())
		for _, s := range strings.Split(tc.hides, "|") {
			if strings.Contains(got, s) {
				t.Errorf("%q sees %s: %s", tc.role, s, got)
			}
		}
		for _, s := range strings.Split(tc.shows, "|") {
			if !strings.Contains(got, s) {
				t.Errorf("%q does not see %s: %s", tc.role, s, got)
			}
		}
	}
	if got := see("clerk", "conflict", conflict()); strings.Contains(got, "Renée") || strings.Contains(got, "why") || !strings.Contains(got, `"names":["J. Doe ñ","Other"]`) {
		t.Error(got)
	}
	if got := see("attorney", "conflict", conflict()); !strings.Contains(got, "Renée") || !strings.Contains(got, "why") {
		t.Error(got)
	}
}

func TestRecordsNamedInAPath(t *testing.T) {
	at := func(role, kind, id string) *request {
		r, _ := http.NewRequest("POST", "/api/v1/x?a=%C3%B1", nil)
		r.SetPathValue("kind", kind)
		r.SetPathValue("id", id)
		return &request{r: r, me: Member{Type: Law, Role: role}}
	}
	if k, err := at("attorney", "matter", "").kind(writes); err != nil || k.Name != "matter" {
		t.Errorf("%v %v", k, err)
	}
	if _, err := at("attorney", "Matter", "").kind(reads); !errors.Is(err, errMissing) {
		t.Error(err)
	}
	if _, err := at("nobody", "matter", "").kind(writes); !errors.Is(err, errRole) {
		t.Error(err)
	}
	id := "0B1C2D3E-0000-4000-8000-00000000000A"
	if got, err := at("", "", id).id("id"); err != nil || got != strings.ToLower(id) {
		t.Errorf("%q %v", got, err)
	}
	for _, s := range []string{"", "1", "../" + id, id + "'--", strings.Replace(id, "0", "０", 1)} {
		if got, err := at("", "", s).id("id"); !errors.Is(err, errMissing) || got != "" {
			t.Errorf("%q became %q", s, got)
		}
	}
	// A repeat is the same request only with the same method, address, and body.
	a, b := at("", "", ""), at("", "", "")
	b.r.Method = "PUT"
	c := at("", "", "")
	c.r.URL.RawQuery = "a=n"
	if hash(a, []byte("ñ")) != hash(at("", "", ""), []byte("ñ")) || hash(a, []byte("ñ")) == hash(a, []byte("n\u0303")) || hash(a, nil) == hash(b, nil) || hash(a, nil) == hash(c, nil) {
		t.Error("two requests are taken for one")
	}
}
