package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseLSN(t *testing.T) {
	for _, c := range []struct {
		in   string
		want uint64
		ok   bool
	}{
		{"0/0", 0, true},
		{"0/16B3748", 0x16B3748, true},
		{"16/B374D848", 0x16_B374D848, true},
		{"FFFFFFFF/FFFFFFFF", ^uint64(0), true},
		{"", 0, false},
		{"16", 0, false},
		{"/1", 0, false},
		{"1/", 0, false},
		{"G/1", 0, false},
		{"1/123456789", 0, false},
		{"-1/1", 0, false},
	} {
		got, ok := ParseLSN(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseLSN(%q) = %x, %v; want %x, %v", c.in, got, ok, c.want, c.ok)
		}
	}
	// The number orders as the LSNs do: the high half counts first.
	a, _ := ParseLSN("1/FFFFFFFF")
	b, _ := ParseLSN("2/0")
	if a >= b {
		t.Error("1/FFFFFFFF should come before 2/0")
	}
}

func TestRaiseKeepsTheHighest(t *testing.T) {
	r := &Replica{}
	for _, lsn := range []string{"0/200", "0/100", "1/0", "0/FFFFFFFF"} {
		v, _ := ParseLSN(lsn)
		r.raise(v)
	}
	if want, _ := ParseLSN("1/0"); r.reached.Load() != want {
		t.Errorf("reached %x, want 1/0", r.reached.Load())
	}
}

// Neither an empty token nor a malformed one reaches the database: an empty
// one needs no wait, and a malformed one is never written into WAIT FOR LSN.
func TestWaitForWithoutAQuery(t *testing.T) {
	r := &Replica{} // no pool: a query would panic
	if err := r.WaitFor(context.Background(), "", time.Second); err != nil {
		t.Errorf("empty token: %v", err)
	}
	for _, bad := range []string{"0/1' WITH (NO_THROW); SELECT '1", "x", "1/2/3"} {
		if err := r.WaitFor(context.Background(), bad, time.Second); !errors.Is(err, ErrBadLSN) {
			t.Errorf("WaitFor(%q) = %v, want ErrBadLSN", bad, err)
		}
	}
}
