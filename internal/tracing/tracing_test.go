package tracing

import (
	"context"
	"net/http/httptest"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A trace's name is kept as text in the queue: only a well-formed one is
// carried on.
func TestTraceparentText(t *testing.T) {
	const good = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	for _, tc := range []struct{ name, in, want string }{
		{"a trace", good, good},
		{"nothing", "", ""},
		{"capitals", "00-4BF92F3577B34DA6A3CE929D0E0E4736-00F067AA0BA902B7-01", ""},
		{"a trace of zeros", "00-00000000000000000000000000000000-00f067aa0ba902b7-01", ""},
		{"a part too many", good + "-x", ""},
		{"a trace cut short", good[:40], ""},
		{"a line break", good + "\r\nX: y", ""},
		{"a name in the ID", "00-Ana Ruiz-00f067aa0ba902b7-01", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parent(WithParent(context.Background(), tc.in)); got != tc.want {
				t.Errorf("stored: %q", got)
			}
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Traceparent", tc.in)
			if got := Parent(FromRequest(r)); got != tc.want {
				t.Errorf("request: %q", got)
			}
		})
	}
	t.Run("a stored blank keeps the trace it has", func(t *testing.T) {
		if got := Parent(WithParent(WithParent(context.Background(), good), "")); got != good {
			t.Errorf("%q", got)
		}
	})
	if Tracer() == nil {
		t.Error("no tracer")
	}
}
