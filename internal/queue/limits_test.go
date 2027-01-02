package queue

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// What cannot be a command is refused before the queue is asked.
func TestEnqueueRefuses(t *testing.T) {
	good := Submission{Authority: "a", RequestID: "r", PartitionKey: "p", Body: Body{Type: "docket.addEntry"}}
	for name, change := range map[string]func(*Submission){
		"nobody":                 func(s *Submission) { s.Authority = "" },
		"no request":             func(s *Submission) { s.RequestID = "" },
		"a request of 65 bytes":  func(s *Submission) { s.RequestID = strings.Repeat("ñ", 32) + "x" },
		"no partition":           func(s *Submission) { s.PartitionKey = "" },
		"no type":                func(s *Submission) { s.Body.Type = "" },
		"a type with an accent":  func(s *Submission) { s.Body.Type = "docket.añadir" },
		"a type on two lines":    func(s *Submission) { s.Body.Type = "docket.addEntry\n" },
		"input that is not JSON": func(s *Submission) { s.Body.Input = json.RawMessage(`{"ñ":`) },
	} {
		s := good
		change(&s)
		if _, err := Enqueue(t.Context(), nil, s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLeaseAndOutcome(t *testing.T) {
	l := &Lease{}
	l.Release(t.Context()) // a second release is harmless
	if _, err := Next(t.Context(), l, "w"); err == nil {
		t.Error("claimed a command without a lease")
	}
	for _, state := range []string{"", "Committed", "rejected ", "dead", "commítted"} {
		if err := Finish(t.Context(), nil, Command{}, 1, Outcome{State: state}); err == nil {
			t.Errorf("recorded the outcome %q", state)
		}
	}
	for n, want := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 11: 1024 * time.Second, 12: 1024 * time.Second, 4000: 1024 * time.Second} {
		if got := DefaultRetry.Backoff(n); got != want {
			t.Errorf("attempt %d waits %s, want %s", n, got, want)
		}
	}
}
