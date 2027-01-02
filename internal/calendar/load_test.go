package calendar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCalendarFilesThatAreRefused(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "año.yaml")); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v", err)
	}
	for body, want := range map[string]string{
		"calendar: c\nversiones: []\n": "versiones",
		"calendar: [":                  "yaml",
		"calendar: c\nversions: []\n":  "",
		"calendar: c\nversions:\n  - {version: 1, timeZone: America/Los_Ángeles, from: 2027-01-01}\n": "Ángeles",
	} {
		p := filepath.Join(dir, "señal.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Load(p)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "señal.yaml") {
			t.Errorf("%q: %v, want %q and the file's name", body, err, want)
		}
	}
}
