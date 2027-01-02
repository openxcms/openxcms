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
func Main(m *testing.M) { MainThen(m, nil) }

// MainThen is Main with a last check after the tests: it returns how many
// problems it found, and any fails the run.
func MainThen(m *testing.M, check func() int) {
	if !Enabled() {
		fmt.Printf("skipping tests: %s=%q, tests run only when it is DEV\n", Var, os.Getenv(Var))
		os.Exit(0)
	}
	code := m.Run()
	if check != nil && check() > 0 && code == 0 {
		code = 1
	}
	os.Exit(code)
}
