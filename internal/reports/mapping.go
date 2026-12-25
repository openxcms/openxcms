package reports

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"openxcms/definitions/reporting"
)

// Mapping translates pinned local definitions to reporting classifications.
// Keep the court's vocabulary and the two statistical vocabularies separate.
type Mapping struct {
	version         string
	courts          []string
	states          map[string]map[string]string
	types           map[typeKey]classification
	demo            map[string]classification
	duties, packets map[string]duty
}

type typeKey struct {
	Practice, Code string
	Version        int
}

type classification struct {
	typeKey
	States, Category, Element, Type, CSP, Decision string
}

type duty struct {
	Practice, Rule, Type, Due, Filed, Packet string
}

var statuses = map[string]string{
	"pending": "Open/pending", "inactive": "Inactive",
	"review": "Disposed & set for review", "closed": "Disposed/closed",
	"problem": "Problem-solving court",
}

// Only write items supported by the case and monitoring extractors.
// A mistyped mapping must never overwrite another item such as 1.1.
var categories = map[string]string{
	"1.5": "civil", "1.6": "civil", "1.7": "probate", "1.8": "dependency",
	"1.9": "criminal", "1.9a": "criminal", "1.10": "domestic", "1.11": "traffic",
}

var filingItems = map[string]string{"15.1": "15.2", "15.9": "15.11", "15.16": "15.17"}

var example = func() *Mapping {
	m, err := ParseMapping(reporting.Example)
	if err != nil {
		panic(err)
	}
	return m
}()

// ParseMapping rejects ambiguous assignments at startup. Labels are only
// accepted as lookup keys for explicitly marked stand-in cases.
func ParseMapping(b []byte) (*Mapping, error) {
	var cfg struct {
		Version string
		Courts  []string
		States  map[string]map[string]string
		Types   []classification
		Demo    map[string]string
		Duties  []duty
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return nil, err
	}
	if d.Decode(new(any)) != io.EOF || cfg.Version == "" || len(cfg.Courts) == 0 || slices.Contains(cfg.Courts, "") || len(cfg.Types) == 0 {
		return nil, fmt.Errorf("invalid reporting mapping header or trailing data")
	}
	m := &Mapping{version: cfg.Version, courts: cfg.Courts, states: cfg.States, types: map[typeKey]classification{}, demo: map[string]classification{}, duties: map[string]duty{}, packets: map[string]duty{}}
	for group, states := range cfg.States {
		for state, code := range states {
			if state == "" || statuses[code] == "" {
				return nil, fmt.Errorf("unknown reporting status in %s: %q", group, code)
			}
		}
	}
	for _, c := range cfg.Types {
		if c.Code == "" || c.Version < 1 || PracticeLabels[c.Practice] == "" || len(cfg.States[c.States]) == 0 ||
			c.Category == "" || categories[c.Element] != c.Category || c.Type == "" || c.CSP == "" || m.types[c.typeKey].Code != "" {
			return nil, fmt.Errorf("invalid or duplicate mapping for %s version %d", c.Code, c.Version)
		}
		m.types[c.typeKey] = c
	}
	for label, code := range cfg.Demo {
		for _, c := range cfg.Types {
			if c.Code == code && c.Version > m.demo[label].Version {
				m.demo[label] = c
			}
		}
		if label == "" || m.demo[label].Code == "" || len(cfg.States["generated"]) == 0 {
			return nil, fmt.Errorf("invalid demo mapping for %q", label)
		}
	}
	for _, v := range cfg.Duties {
		if PracticeLabels[v.Practice] == "" || v.Rule == "" || v.Type == "" || v.Filed == "" ||
			filingItems[v.Due] != v.Filed || m.duties[v.Rule].Rule != "" || m.packets[v.Packet].Rule != "" {
			return nil, fmt.Errorf("invalid or duplicate reporting duty %q", v.Rule)
		}
		m.duties[v.Rule] = v
		if v.Packet != "" {
			m.packets[v.Packet] = v
		}
	}
	return m, nil
}

func (m *Mapping) classify(c Case) (classification, string) {
	if c.Demo {
		t := m.demo[c.Type]
		if t.Practice == c.Practice && t.Code != "" {
			return t, m.states["generated"][c.Status]
		}
	} else if slices.Contains(m.courts, c.Court) {
		t := m.types[typeKey{c.Practice, c.TypeCode, c.Version}]
		return t, m.states[t.States][c.StateCode]
	}
	return classification{}, ""
}
