package binder

import (
	"bytes"
	"testing"
)

func TestStylesAreSelfContained(t *testing.T) {
	b := Styles()
	if len(b) == 0 || bytes.Contains(b, []byte("@import")) || bytes.Contains(b, []byte("//fonts.")) || bytes.Count(b, []byte("{")) != bytes.Count(b, []byte("}")) {
		t.Error("the styles are empty, unbalanced, or load something else")
	}
}
