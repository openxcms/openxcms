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
