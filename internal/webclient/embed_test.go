package webclient

import (
	"bytes"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestSharedClientIsAddedOnce(t *testing.T) {
	page := []byte("// ends in a comment")
	js := WithCommands(page)
	// Each part starts on its own line, so a comment at the end of one does
	// not swallow the next.
	for _, part := range [][]byte{commands, Session, page} {
		if i := bytes.Index(js, part); i < 0 || bytes.Count(js, part) != 1 || (i > 0 && js[i-1] != '\n') {
			t.Errorf("part at %d", i)
		}
	}
	css := WithSessionStyles([]byte("a{}\n"))
	if !bytes.HasPrefix(css, []byte("a{}\n")) || !bytes.HasSuffix(css, SessionStyles) {
		t.Error("styles")
	}
}
