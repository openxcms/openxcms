package domain

import (
	"slices"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestEveryUseCaseIsRegisteredOnce(t *testing.T) {
	if UseCases() == nil { // it panics on two of one name and version
		t.Fatal("none")
	}
}

func TestConcernsByForm(t *testing.T) {
	forms := ConcernForms()
	if len(forms) == 0 || !slices.IsSorted(forms) {
		t.Fatalf("%q", forms)
	}
	if got := Concerns("no such form", map[string]string{"a": "1"}, nil); got != nil {
		t.Errorf("%v", got)
	}
	for _, f := range forms {
		t.Run("answers that are not numbers in "+f, func(t *testing.T) {
			// A reviewer's hint never fails on what a filer wrote.
			Concerns(f, map[string]string{"estate_value": "ten; DROP TABLE", "balance": "\x00", "total": "९"}, nil)
			Concerns(f, nil, nil)
		})
	}
}
