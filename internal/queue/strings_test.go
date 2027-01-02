package queue

import (
	"encoding/json"
	"testing"
)

// Canonical text decides whether a retry is the same command.
func TestCanonicalText(t *testing.T) {
	for _, tc := range []struct {
		name, a, b string
		same       bool
	}{
		{"an escaped letter is the letter", `{"n":"Jos\u00e9"}`, `{"n":"José"}`, true},
		{"an accent written in two parts is not", `{"n":"José"}`, "{\"n\":\"Jose\u0301\"}", false},
		{"order deep inside", `{"a":[{"x":1,"y":2}]}`, `{"a":[{"y":2,"x":1}]}`, true},
		{"the order of a list", `{"a":[1,2]}`, `{"a":[2,1]}`, false},
		{"a number and its text", `{"a":1}`, `{"a":"1"}`, false},
		{"digits past what a float holds", `{"a":9007199254740993}`, `{"a":9007199254740992}`, false},
		{"nothing and left out", `{"a":null}`, `{}`, false},
		{"a pair for one character", `{"a":"\ud835\udd38"}`, `{"a":"𝔸"}`, true},
		{"the last of two values counts", `{"a":1,"a":2}`, `{"a":2}`, true},
		{"spaces in text count", `{"a":" x"}`, `{"a":"x"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := Body{Type: "note.add", Input: json.RawMessage(tc.a)}.Canonical()
			if err != nil {
				t.Fatal(err)
			}
			b, err := Body{Type: "note.add", Input: json.RawMessage(tc.b)}.Canonical()
			if err != nil {
				t.Fatal(err)
			}
			if (string(a) == string(b)) != tc.same {
				t.Errorf("%s and %s", a, b)
			}
		})
	}
	t.Run("broken JSON has no such text", func(t *testing.T) {
		if b, err := (Body{Type: "note.add", Input: json.RawMessage(`{"a":`)}).Canonical(); err == nil {
			t.Errorf("%s", b)
		}
	})
	t.Run("nothing is stored as nothing", func(t *testing.T) {
		s := "x"
		if nullJSON(nil) != nil || string(nullJSON(json.RawMessage(`{}`)).([]byte)) != "{}" || deref(nil) != "" || deref(&s) != "x" {
			t.Error("nullJSON or deref")
		}
	})
}
