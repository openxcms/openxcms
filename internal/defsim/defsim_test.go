package defsim

import (
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Every scenario beside the definitions passes (CI runs this for every
// definition change).
func TestScenarios(t *testing.T) {
	files, err := Find("../../definitions")
	if err != nil || len(files) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}
	for _, f := range files {
		t.Run(f, func(t *testing.T) {
			out := &strings.Builder{}
			res, err := RunFile(f, out)
			if err != nil {
				t.Fatal(err)
			}
			if !res.OK() {
				t.Errorf("%s", out)
			}
		})
	}
}
