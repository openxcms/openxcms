package queue

import (
	"encoding/json"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A key always lands in the same partition, and keys spread over all.
func TestPartition(t *testing.T) {
	seen := map[int]bool{}
	for i := range 5000 {
		k := string(rune('a'+i%26)) + string(rune(i))
		p := Partition(k)
		if p < 0 || p >= Partitions || p != Partition(k) {
			t.Fatalf("%q → %d", k, p)
		}
		seen[p] = true
	}
	if len(seen) != Partitions {
		t.Errorf("%d of %d partitions used", len(seen), Partitions)
	}
}

// The same content in another key order or spacing is the same command;
// any change in content is not.
func TestCanonicalBody(t *testing.T) {
	a := Body{Type: "filing.submit", Input: json.RawMessage(`{"b": 1, "a": [1, 2.50]}`)}
	b := Body{Type: "filing.submit", Input: json.RawMessage(`{"a":[1,2.50],"b":1}`)}
	c := Body{Type: "filing.submit", Input: json.RawMessage(`{"a":[1,2.5],"b":1}`)}
	ca, _ := a.Canonical()
	cb, _ := b.Canonical()
	cc, _ := c.Canonical()
	if string(ca) != string(cb) {
		t.Errorf("%s != %s", ca, cb)
	}
	if string(ca) == string(cc) {
		t.Error("2.50 and 2.5 are different content as submitted")
	}
}

// Canonical decides whether a retry is the same command, so for any body it
// accepts, its output must be valid JSON and a fixed point: the canonical
// form of the canonical form is itself.
func FuzzCanonicalBody(f *testing.F) {
	f.Add("filing.submit", `{"b": 1, "a": [1, 2.50]}`, `{"list": "filing-1"}`)
	f.Add("case.event", `{"event":"appoint","x":{"z":null,"y":"é<&>"}}`, ``)
	f.Add("docket.addEntry", `{"text":"a\ud800b","n":1e400}`, `"x"`)
	f.Fuzz(func(t *testing.T, typ, input, target string) {
		b := Body{Type: typ}
		if input != "" {
			b.Input = json.RawMessage(input)
		}
		if target != "" {
			b.Target = json.RawMessage(target)
		}
		c1, err := b.Canonical()
		if err != nil {
			return // not JSON: Enqueue refuses it as ErrInvalid
		}
		if !json.Valid(c1) {
			t.Fatalf("canonical form is not JSON: %q", c1)
		}
		var again Body
		if err := json.Unmarshal(c1, &again); err != nil {
			t.Fatalf("canonical form does not decode as a body: %v", err)
		}
		c2, err := again.Canonical()
		if err != nil {
			t.Fatal(err)
		}
		if string(c1) != string(c2) {
			t.Fatalf("not a fixed point:\n%s\n%s", c1, c2)
		}
	})
}
