package calendar

import (
	"bytes"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// File is a calendar file in a configuration pack: one calendar and its
// versions.
type File struct {
	Calendar string    `yaml:"calendar"`
	Versions []Version `yaml:"versions"`
}

// Load reads a calendar file.
func Load(path string) (*Calendar, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i := range f.Versions {
		if f.Versions[i].Calendar == "" {
			f.Versions[i].Calendar = f.Calendar
		}
	}
	c, err := New(f.Versions...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}
