// Package configarea is the configuration area (ADR 0041): a binder-like
// page at /config/ where the System Admin views and changes the
// deployment's databases and integrations. It also shows the court's
// configuration files, such as role and packet definitions, read-only.
//
// The catalog (ui/config/catalog.yaml) says what may be configured: areas,
// their items, and each kind of item's settings with type, default, and
// help. The configuration database holds each setting's current value and
// every change, append-only. Nothing here is the court record, and the
// service never connects to the primary.
package configarea

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Catalog is the parsed catalog.
type Catalog struct {
	Brand  Brand  `yaml:"brand" json:"brand"`
	Notice string `yaml:"notice" json:"notice"`
	// Root is the folder that file items name their files from, relative to
	// the catalog file, such as "../.." for the repository.
	Root  string          `yaml:"root" json:"-"`
	Kinds map[string]Kind `yaml:"kinds" json:"-"`
	Areas []Area          `yaml:"areas" json:"areas"`

	items map[string]*Item
}

// Brand is the page's heading.
type Brand struct {
	Name  string `yaml:"name" json:"name"`
	Label string `yaml:"label" json:"label"`
}

// Kind is a kind of item and its settings, in sections.
type Kind struct {
	Sections []Section `yaml:"sections"`
}

// Section is a titled group of settings.
type Section struct {
	Label    string    `yaml:"label" json:"label"`
	Settings []Setting `yaml:"settings" json:"settings"`
}

// Setting is one configurable value.
type Setting struct {
	Key         string   `yaml:"key" json:"key"`
	Per         string   `yaml:"per" json:"-"` // "replica": one setting for each replica
	Label       string   `yaml:"label" json:"label"`
	Type        string   `yaml:"type" json:"type"`
	Unit        string   `yaml:"unit" json:"unit,omitempty"`
	Min         *float64 `yaml:"min" json:"min,omitempty"`
	Max         *float64 `yaml:"max" json:"max,omitempty"`
	Options     []string `yaml:"options" json:"options,omitempty"`
	Default     any      `yaml:"default" json:"default"`
	Help        string   `yaml:"help" json:"help,omitempty"`
	TakesEffect string   `yaml:"takes_effect" json:"takesEffect"`
}

// Area is a group of tiles.
type Area struct {
	ID     string  `yaml:"id" json:"id"`
	Label  string  `yaml:"label" json:"label"`
	Footer string  `yaml:"footer" json:"footer"`
	Items  []*Item `yaml:"items" json:"items"`
}

// Item is one tile: a database or an integration, with settings, or a
// configuration file, shown read-only.
type Item struct {
	ID       string         `yaml:"id" json:"id"`
	Kind     string         `yaml:"kind" json:"kind"`
	File     string         `yaml:"file" json:"-"` // a file item: its path under the catalog's root`
	Title    string         `yaml:"title" json:"title"`
	Icon     string         `yaml:"icon" json:"icon"`
	Summary  string         `yaml:"summary" json:"summary"`
	Tags     []string       `yaml:"tags" json:"tags"`
	Facts    [][]string     `yaml:"facts" json:"facts"`
	Defaults map[string]any `yaml:"defaults" json:"-"`
	// Directions says whether an integration sends (outgoing), receives
	// (incoming), or both: each has its page in the data binder.
	Directions []string `yaml:"directions" json:"-"`

	area     string
	sections []Section // the kind's sections, with per-replica settings expanded and defaults applied
	text     string    // a file item's contents, read by Load
}

// FileKind is the kind of an item that shows a configuration file. Such an
// item names a file instead of a kind, and has no settings: the file is
// changed by review where it is kept, never on the page.
const FileKind = "file"

// MaxFile limits the size of a file item's file.
const MaxFile = 1 << 20

// The setting types.
var types = []string{"text", "number", "boolean", "choice", "choices", "schedule", "url", "secret_ref"}

// The kinds a per-replica setting expands over.
var replicaKinds = []string{"streaming_replica", "logical_replica"}

var (
	idPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	secretRef  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:-]{0,199}$`)
	cronField  = regexp.MustCompile(`^(\*|\d+(-\d+)?)(/\d+)?(,(\*|\d+(-\d+)?)(/\d+)?)*$`)
)

// Load reads and checks a catalog file, and reads its file items' files
// from the catalog's root.
func Load(file string) (*Catalog, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(filepath.Dir(file), filepath.FromSlash(c.Root))
	for _, it := range c.Items() {
		if it.Kind != FileKind {
			continue
		}
		name := filepath.Join(root, filepath.FromSlash(it.File))
		info, err := os.Stat(name)
		if err != nil {
			return nil, fmt.Errorf("config catalog: item %s: %w", it.ID, err)
		}
		if !info.Mode().IsRegular() || info.Size() > MaxFile {
			return nil, fmt.Errorf("config catalog: item %s: %s is not a file of at most %d bytes", it.ID, it.File, MaxFile)
		}
		body, err := os.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("config catalog: item %s: %w", it.ID, err)
		}
		it.text = string(body)
	}
	return c, nil
}

// Parse reads and checks a catalog.
func Parse(b []byte) (*Catalog, error) {
	var c Catalog
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config catalog: %w", err)
	}
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("config catalog: %w", err)
	}
	return &c, nil
}

func (c *Catalog) check() error {
	if c.Brand.Name == "" || c.Brand.Label == "" {
		return fmt.Errorf("brand needs a name and a label")
	}
	if c.Root != "" && (path.IsAbs(c.Root) || path.Clean(c.Root) != c.Root) {
		return fmt.Errorf("root %q must be a clean relative path", c.Root)
	}
	if _, ok := c.Kinds[FileKind]; ok {
		return fmt.Errorf("kind %s is reserved for file items", FileKind)
	}
	for name, k := range c.Kinds {
		keys := map[string]bool{}
		for _, sec := range k.Sections {
			if sec.Label == "" || len(sec.Settings) == 0 {
				return fmt.Errorf("kind %s: a section needs a label and settings", name)
			}
			for _, s := range sec.Settings {
				if err := s.check(); err != nil {
					return fmt.Errorf("kind %s: %w", name, err)
				}
				if keys[s.Key] {
					return fmt.Errorf("kind %s: setting %s twice", name, s.Key)
				}
				keys[s.Key] = true
			}
		}
	}
	c.items = map[string]*Item{}
	var replicas []*Item
	for _, a := range c.Areas {
		if !idPattern.MatchString(a.ID) || a.Label == "" || len(a.Items) == 0 {
			return fmt.Errorf("area %q needs an id, a label, and items", a.ID)
		}
		for _, it := range a.Items {
			if !idPattern.MatchString(it.ID) || it.Title == "" {
				return fmt.Errorf("area %s: item %q needs an id and a title", a.ID, it.ID)
			}
			if c.items[it.ID] != nil {
				return fmt.Errorf("item %s twice", it.ID)
			}
			if it.File != "" {
				if it.Kind != "" || len(it.Defaults) > 0 {
					return fmt.Errorf("item %s: a file item has no kind and no defaults", it.ID)
				}
				if err := checkFile(it.File); err != nil {
					return fmt.Errorf("item %s: %w", it.ID, err)
				}
				it.Kind = FileKind
			} else if _, ok := c.Kinds[it.Kind]; !ok {
				return fmt.Errorf("item %s: unknown kind %q", it.ID, it.Kind)
			}
			if (it.Kind == "integration") != (len(it.Directions) > 0) {
				return fmt.Errorf("item %s: an integration, and nothing else, has directions", it.ID)
			}
			for i, d := range it.Directions {
				if d != "incoming" && d != "outgoing" || slices.Contains(it.Directions[:i], d) {
					return fmt.Errorf("item %s: directions are incoming, outgoing, or both", it.ID)
				}
			}
			for _, f := range it.Facts {
				if len(f) != 2 || f[0] == "" || f[1] == "" {
					return fmt.Errorf("item %s: a fact is a label and a value", it.ID)
				}
			}
			it.area = a.ID
			c.items[it.ID] = it
			if slices.Contains(replicaKinds, it.Kind) {
				replicas = append(replicas, it)
			}
		}
	}
	for _, a := range c.Areas {
		for _, it := range a.Items {
			if it.Kind == FileKind {
				continue
			}
			if err := it.expand(c.Kinds[it.Kind], replicas); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkFile checks a file item's path: relative, inside the root, and not a
// hidden file.
func checkFile(name string) error {
	c := path.Clean(name)
	if path.IsAbs(name) || c != name || c == ".." || strings.HasPrefix(c, "../") {
		return fmt.Errorf("file %q must be a clean path relative to the catalog's root", name)
	}
	for _, part := range strings.Split(c, "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("file %q names a hidden file", name)
		}
	}
	return nil
}

func (s Setting) check() error {
	if !keyPattern.MatchString(s.Key) || s.Label == "" || s.TakesEffect == "" {
		return fmt.Errorf("setting %q needs a key, a label, and how it takes effect", s.Key)
	}
	if !slices.Contains(types, s.Type) {
		return fmt.Errorf("setting %s: unknown type %q", s.Key, s.Type)
	}
	if s.Per != "" && s.Per != "replica" {
		return fmt.Errorf("setting %s: per must be replica", s.Key)
	}
	if (s.Type == "choice" || s.Type == "choices") != (len(s.Options) > 0) {
		return fmt.Errorf("setting %s: options go with choice and choices only", s.Key)
	}
	if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
		return fmt.Errorf("setting %s: min above max", s.Key)
	}
	if _, err := s.Normalize(s.Default); err != nil {
		return fmt.Errorf("setting %s: default: %w", s.Key, err)
	}
	return nil
}

// expand gives an item its kind's settings: a per-replica setting becomes
// one setting for each replica, keyed "key.replica-id"; an item's defaults
// replace the kind's.
func (it *Item) expand(k Kind, replicas []*Item) error {
	used := map[string]bool{}
	for _, sec := range k.Sections {
		out := Section{Label: sec.Label}
		for _, s := range sec.Settings {
			if s.Per == "" {
				if d, ok := it.Defaults[s.Key]; ok {
					s.Default = d
					used[s.Key] = true
					if _, err := s.Normalize(d); err != nil {
						return fmt.Errorf("item %s: default %s: %w", it.ID, s.Key, err)
					}
				}
				out.Settings = append(out.Settings, s)
				continue
			}
			for _, r := range replicas {
				e := s
				e.Key = s.Key + "." + r.ID
				e.Label = s.Label + ": " + r.Title
				out.Settings = append(out.Settings, e)
			}
		}
		if len(out.Settings) > 0 {
			it.sections = append(it.sections, out)
		}
	}
	for k := range it.Defaults {
		if !used[k] {
			return fmt.Errorf("item %s: default for unknown setting %s", it.ID, k)
		}
	}
	return nil
}

// Item finds an item by ID.
func (c *Catalog) Item(id string) *Item { return c.items[id] }

// Items lists every item, in catalog order.
func (c *Catalog) Items() []*Item {
	var out []*Item
	for _, a := range c.Areas {
		out = append(out, a.Items...)
	}
	return out
}

// Area is the item's area ID.
func (it *Item) Area() string { return it.area }

// IsFile says whether the item shows a configuration file.
func (it *Item) IsFile() bool { return it.Kind == FileKind }

// Text is a file item's contents, as Load read them.
func (it *Item) Text() string { return it.text }

// Format names a file item's format for the page: JSON, YAML, or Text.
func (it *Item) Format() string {
	switch strings.ToLower(path.Ext(it.File)) {
	case ".json":
		return "JSON"
	case ".yaml", ".yml":
		return "YAML"
	}
	return "Text"
}

// Sections are the item's settings, in sections.
func (it *Item) Sections() []Section { return it.sections }

// Setting finds one of the item's settings.
func (it *Item) Setting(key string) (Setting, bool) {
	for _, sec := range it.sections {
		for _, s := range sec.Settings {
			if s.Key == key {
				return s, true
			}
		}
	}
	return Setting{}, false
}

// Normalize checks a value against the setting and returns it in its
// stored form: a string, a float64 for a number, a bool, or a []string.
func (s Setting) Normalize(v any) (any, error) {
	switch s.Type {
	case "number":
		var f float64
		switch n := v.(type) {
		case float64:
			f = n
		case int:
			f = float64(n)
		case json.Number:
			var err error
			if f, err = n.Float64(); err != nil {
				return nil, fmt.Errorf("not a number")
			}
		case string:
			var err error
			if f, err = strconv.ParseFloat(strings.TrimSpace(n), 64); err != nil {
				return nil, fmt.Errorf("not a number")
			}
		default:
			return nil, fmt.Errorf("not a number")
		}
		if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
			return nil, fmt.Errorf("must be a whole number")
		}
		if s.Min != nil && f < *s.Min {
			return nil, fmt.Errorf("must be at least %s", strconv.FormatFloat(*s.Min, 'f', -1, 64))
		}
		if s.Max != nil && f > *s.Max {
			return nil, fmt.Errorf("must be at most %s", strconv.FormatFloat(*s.Max, 'f', -1, 64))
		}
		return f, nil
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("must be true or false")
		}
		return b, nil
	case "choices":
		raw, ok := v.([]any)
		if !ok {
			if ss, ok2 := v.([]string); ok2 {
				for _, x := range ss {
					raw = append(raw, x)
				}
			} else {
				return nil, fmt.Errorf("must be a list of options")
			}
		}
		out := []string{}
		for _, x := range raw {
			str, ok := x.(string)
			if !ok || !slices.Contains(s.Options, str) {
				return nil, fmt.Errorf("%v is not one of the options", x)
			}
			if !slices.Contains(out, str) {
				out = append(out, str)
			}
		}
		// In the catalog's order, so the same choice is stored the same way.
		slices.SortFunc(out, func(a, b string) int { return slices.Index(s.Options, a) - slices.Index(s.Options, b) })
		return out, nil
	}
	str, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("must be text")
	}
	str = strings.TrimSpace(str)
	if utf8.RuneCountInString(str) > 500 {
		return nil, fmt.Errorf("is limited to 500 characters")
	}
	switch s.Type {
	case "choice":
		if !slices.Contains(s.Options, str) {
			return nil, fmt.Errorf("%q is not one of the options", str)
		}
	case "schedule":
		if err := checkCron(str); err != nil {
			return nil, err
		}
	case "url":
		if str != "" {
			u, err := url.Parse(str)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
				return nil, fmt.Errorf("must be an https address without a user name or password")
			}
		}
	case "secret_ref":
		if str != "" && !secretRef.MatchString(str) {
			return nil, fmt.Errorf("must be the name of a secret, such as kv/efile/client")
		}
	}
	return str, nil
}

// checkCron checks a five-field cron schedule: minute, hour, day of month,
// month, day of week.
func checkCron(s string) error {
	f := strings.Fields(s)
	limits := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	if len(f) != 5 {
		return fmt.Errorf("must be a cron schedule of five fields: minute hour day month weekday")
	}
	for i, field := range f {
		if !cronField.MatchString(field) {
			return fmt.Errorf("field %d (%s) is not a cron field", i+1, field)
		}
		from := 0
		for _, n := range regexp.MustCompile(`\d+`).FindAllStringIndex(field, -1) {
			v, _ := strconv.Atoi(field[n[0]:n[1]])
			if n[0] > 0 && field[n[0]-1] == '/' {
				if v == 0 {
					return fmt.Errorf("field %d (%s) has a step of zero", i+1, field)
				}
				continue
			}
			if n[0] > 0 && field[n[0]-1] == '-' && v < from {
				return fmt.Errorf("field %d (%s) has a range that runs backwards", i+1, field)
			}
			from = v
			if v < limits[i][0] || v > limits[i][1] {
				return fmt.Errorf("field %d (%s) is out of range", i+1, field)
			}
		}
	}
	return nil
}
