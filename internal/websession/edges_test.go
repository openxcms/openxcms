package websession

import "testing"

func TestDefaultClient(t *testing.T) {
	a, b := &Manager{}, &Manager{Client: "reader"}
	a.defaults()
	b.defaults()
	if a.Client != "workspace" || b.Client != "reader" || a.Max <= 0 || a.StepUp <= 0 || a.Log == nil {
		t.Errorf("%q %q", a.Client, b.Client)
	}
}
