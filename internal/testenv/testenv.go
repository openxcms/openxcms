// Package testenv gates every test suite on the OPENXCMS_ENV environment variable.
// Tests run only when OPENXCMS_ENV=DEV; otherwise the package's tests are skipped.
//
// Each test package calls it from TestMain:
//
//	func TestMain(m *testing.M) { testenv.Main(m) }
package testenv

import (
	"fmt"
	"os"
	"testing"
)

// Var is the environment variable that enables tests.
const Var = "OPENXCMS_ENV"

// Enabled reports whether tests should run.
func Enabled() bool { return os.Getenv(Var) == "DEV" }

// Main runs the package's tests when OPENXCMS_ENV=DEV and skips them otherwise.
func Main(m *testing.M) {
	if !Enabled() {
		fmt.Printf("skipping tests: %s=%q, tests run only when it is DEV\n", Var, os.Getenv(Var))
		os.Exit(0)
	}
	os.Exit(m.Run())
}
