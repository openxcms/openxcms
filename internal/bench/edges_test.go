package bench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"openxcms/internal/calendar"
	"testing"
)

func TestBenchPageEscapesItsLink(t *testing.T) {
	files, err := Page(`/try/?a="b"&c=<d>`)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if len(b) == 0 || bytes.Contains(b, []byte(`c=<d>`)) {
			t.Errorf("%s is empty or holds an unescaped link", name)
		}
	}
}

func TestChangesToARecord(t *testing.T) {
	yes, no := true, false
	s := &Server{}
	owner, helper := &request{own: true, today: calendar.MustDate("2027-03-16"), judge: Person{ID: "j"}}, &request{judge: Person{ID: "j"}}
	folder, work := kindOf("folder"), kindOf("work")
	for _, tc := range []struct {
		name string
		q    *request
		k    *Kind
		in   change
		old  record
		want string
	}{
		{"a new folder is private", owner, folder, change{Values: map[string]any{"name": "Año"}}, nil, `{"name":"Año","place":0,"private":true}`},
		{"unless the judge shares it", owner, folder, change{Private: &no, Values: map[string]any{"name": "A"}}, nil, `{"name":"A","place":0,"private":false}`},
		{"a helper's is always shared", helper, folder, change{Values: map[string]any{"name": "A"}}, nil, `{"name":"A","place":0,"private":false}`},
		{"a helper may not hide one", helper, folder, change{Private: &yes, Values: map[string]any{"name": "A"}}, nil, errJudge.Error()},
		{"no name", owner, folder, change{}, nil, bad("required", "name").Error()},
		{"a name of no letters", owner, folder, change{Values: map[string]any{"name": ""}}, nil, bad("required", "name").Error()},
		{"a field it does not have", owner, folder, change{Values: map[string]any{"name": "A", "judge_id": "x"}}, nil, bad("invalid", "judge_id").Error()},
		{"a place that is a word", owner, folder, change{Values: map[string]any{"name": "A", "place": "uno"}}, nil, bad("invalid", "place").Error()},
		{"only what changed", owner, folder, change{Values: map[string]any{"name": "B"}}, record{"name": "A"}, `{"name":"B"}`},
		{"a fixed field", owner, work, change{Values: map[string]any{"document": "d"}}, record{"title": "A"}, bad("fixed", "document").Error()},
		{"finished today", owner, work, change{Values: map[string]any{"status": "done"}}, record{"status": "open"}, `{"done_on":"2027-03-16","status":"done"}`},
		{"finished before", owner, work, change{Values: map[string]any{"title": "ñ"}}, record{"status": "done"}, `{"title":"ñ"}`},
		{"opened again", owner, work, change{Values: map[string]any{"status": "open"}}, record{"status": "done"}, `{"done_on":null,"status":"open"}`},
	} {
		got, err := s.columns(tc.q, tc.k, tc.in, tc.old)
		b, _ := json.Marshal(got)
		if err != nil && err.Error() != tc.want || err == nil && string(b) != tc.want {
			t.Errorf("%s: %s, %v; want %s", tc.name, b, err, tc.want)
		}
	}
}

// A kind only the judge keeps does not exist for anyone else.
func TestKindsOnlyTheJudgeHas(t *testing.T) {
	hidden := 0
	for _, k := range Kinds {
		r, _ := http.NewRequest("GET", "/", nil)
		r.SetPathValue("kind", k.Name)
		if got, err := (&request{r: r, own: true}).kind(); err != nil || got != k {
			t.Errorf("%s: %v", k.Name, err)
		}
		_, err := (&request{r: r}).kind()
		if k.Share == never {
			hidden++
		}
		if (err != nil) != (k.Share == never) {
			t.Errorf("%s for a helper: %v", k.Name, err)
		}
	}
	r, _ := http.NewRequest("GET", "/", nil)
	r.SetPathValue("kind", "Note")
	if _, err := (&request{r: r, own: true}).kind(); err == nil || hidden == 0 {
		t.Errorf("%v, %d hidden kinds", err, hidden)
	}
}
