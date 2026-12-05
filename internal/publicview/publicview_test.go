package publicview

import (
	"os"
	"path/filepath"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestPolicy(t *testing.T) {
	p, err := Load("../../definitions/public-policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if p.Digest() != DefaultPolicy.Digest() {
		t.Errorf("the example policy %v is not the default %v", p, DefaultPolicy)
	}
	// The digest ignores order, and changes with what is published.
	a := Policy{Practices: []string{"civil", "probate"}}
	b := Policy{Practices: []string{"probate", "civil"}}
	c := Policy{Practices: []string{"probate"}}
	if a.Digest() != b.Digest() || a.Digest() == c.Digest() {
		t.Error("digest")
	}
	if (Policy{Practices: []string{"juvenile"}}).Validate() == nil {
		t.Error("an unknown practice area passed")
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "p.yaml")
	_ = os.WriteFile(bad, []byte("practices: [civil]\npublishEverything: true\n"), 0o600)
	if _, err := Load(bad); err == nil {
		t.Error("an unknown key passed")
	}
}
