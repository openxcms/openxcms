package publicview

import (
	"strings"
	"testing"
)

func TestCountyLength(t *testing.T) {
	if err := (Policy{County: strings.Repeat("x", 100)}).Validate(); err != nil {
		t.Error(err)
	}
	if err := (Policy{County: strings.Repeat("x", 101)}).Validate(); err == nil {
		t.Error("101 characters accepted")
	}
	if err := (Policy{County: strings.Repeat("ñ", 100)}).Validate(); err != nil {
		t.Errorf("100 accented letters are 100 characters: %v", err)
	}
}
