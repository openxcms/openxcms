package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A bad address is refused by every kind of connection, and the message
// never repeats the address, which holds a password.
func TestBadAddresses(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	const secret = "s3cretó-Ñ"
	open := map[string]func(string) (any, error){
		"primary":    func(u string) (any, error) { return OpenPrimary(ctx, u, Options{}) },
		"replica":    func(u string) (any, error) { return OpenReplica(ctx, u, Options{}) },
		"public":     func(u string) (any, error) { return OpenPublic(ctx, u, Options{}) },
		"external":   func(u string) (any, error) { return OpenExternal(ctx, u, Options{}) },
		"config":     func(u string) (any, error) { return OpenConfig(ctx, u, Options{}) },
		"queue":      func(u string) (any, error) { return OpenQueue(ctx, u, Options{}) },
		"annotation": func(u string) (any, error) { return OpenAnnotation(ctx, "ñ", u, Options{}) },
	}
	for name, f := range open {
		for _, u := range []string{
			"postgres://court:" + secret + "@127.0.0.1:puerto/ñ",
			"postgres://court:" + secret + "@127.0.0.1:1/ñ?sslmode=quizás",
			"postgres://court:" + secret + "@127.0.0.1:1/ñ?connect_timeout=2", // nothing listens there
			"host='127.0.0.1 password=" + secret,
			"postgres://court:" + secret + "@[::1/%zz",
		} {
			_, err := f(u)
			if err == nil {
				t.Errorf("%s opened %q", name, u)
			} else if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("%s repeats the password", name)
			}
		}
	}
}

// Waiting for a write ends when the reader gives up, before a slot is free
// and while waiting for one.
func TestWaitForGivesUp(t *testing.T) {
	r := &Replica{}
	if err := r.WaitFor(t.Context(), "", time.Second); err != nil {
		t.Errorf("no token: %v", err)
	}
	for _, s := range []string{"0", "/", "１/2", "0/G", "0/123456789", " 0/1", "0/1\n"} {
		if err := r.WaitFor(t.Context(), s, time.Second); err != ErrBadLSN {
			t.Errorf("%q: %v", s, err)
		}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := r.WaitFor(gone, "0/1", time.Second); err != context.Canceled {
		t.Errorf("already gone: %v", err)
	}
	for range cap(r.slots()) {
		r.slots() <- struct{}{}
	}
	if err := r.WaitFor(t.Context(), "0/1", 5*time.Millisecond); err != ErrReplicaBehind {
		t.Errorf("no slot in time: %v", err)
	}
	soon, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	if err := r.WaitFor(soon, "0/1", time.Minute); err != context.DeadlineExceeded {
		t.Errorf("left while waiting: %v", err)
	}
}
