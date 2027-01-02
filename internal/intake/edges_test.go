package intake

import (
	"testing"

	"openxcms/internal/forms"
)

func TestHandlersCoverEveryFilingCommand(t *testing.T) {
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	h := Handlers(lib)
	for _, name := range []string{"filing.submit", "task.assign", "filing.return", "review.recommend", "review.question"} {
		if h[name] == nil {
			t.Errorf("no handler for %s", name)
		}
		delete(h, name)
	}
	if len(h) != 0 {
		t.Errorf("untested handlers: %v", h)
	}
}
