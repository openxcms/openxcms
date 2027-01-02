package splash

import (
	"os"
	"strings"
	"testing"

	"openxcms/ui/brand"
)

func TestPageNeedsItsSpecAndLogo(t *testing.T) {
	if _, err := Load("no/hay/portada.yaml"); !os.IsNotExist(err) {
		t.Errorf("a missing spec: %v", err)
	}
	s, logo := load(t), brand.Logo
	defer func() { brand.Logo = logo }()
	for _, bad := range []string{"", "<svg></svg>", `<svg><path id="M0 0"/></svg>`} {
		brand.Logo = bad
		if _, err := Generate(s, Options{TryHref: "/try/", DocsHref: "/docs/"}); err == nil || !strings.Contains(err.Error(), "logo has no path") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
