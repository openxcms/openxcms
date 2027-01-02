package demo

import (
	"strings"
	"testing"

	"openxcms/internal/forms"
)

// An example of an edition the court no longer has is named, not drawn.
func TestExampleOfAnotherEdition(t *testing.T) {
	s, users, roles, lib := load(t)
	var code string
	for c := range lib.Forms {
		code = c
		break
	}
	old := []Example{{Folder: "civil", Doc: forms.Completed{Name: code, Version: 999}}}
	files, err := Generate(s, users, roles, lib, Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/", Examples: old})
	if err == nil || files != nil || !strings.Contains(err.Error(), code) || !strings.Contains(err.Error(), "999") {
		t.Errorf("%d files, %v", len(files), err)
	}
}
