// Package engine is the case engine: it loads case type definitions,
// validates them, and applies events to cases (docs/case-type-definitions.md).
// It has no database access. Apply takes a case's current state and a
// command, and returns what the command does: the new state and fields, the
// docket entries, tasks, deadlines, notices, disclosure restrictions, and
// use case results. The processor commits that in one primary
// transaction; the simulator (cmd/defsim) runs it with no database at all.
package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"

	"openxcms/schemas"
)

// Definition is one case type version, as its YAML file states it.
type Definition struct {
	SchemaVersion  int        `yaml:"schemaVersion" json:"schemaVersion"`
	CELEnvironment int        `yaml:"celEnvironment" json:"celEnvironment"`
	CaseType       CaseType   `yaml:"caseType" json:"caseType"`
	Version        VersionDef `yaml:"version" json:"version"`
	Roles          []Role     `yaml:"roles" json:"roles"`
	CodeLists      []CodeList `yaml:"codeLists,omitempty" json:"codeLists,omitempty"`
	Fields         []Field    `yaml:"fields,omitempty" json:"fields,omitempty"`
	States         []State    `yaml:"states" json:"states"`
	Events         []Event    `yaml:"events" json:"events"`
	Rules          []Rule     `yaml:"rules,omitempty" json:"rules,omitempty"`
	Forms          []Form     `yaml:"forms,omitempty" json:"forms,omitempty"`
}

type CaseType struct {
	Code         string `yaml:"code" json:"code"`
	PracticeArea string `yaml:"practiceArea" json:"practiceArea"`
	Title        string `yaml:"title" json:"title"`
}

type VersionDef struct {
	Number       int       `yaml:"number" json:"number"`
	Effective    Effective `yaml:"effective" json:"effective"`
	InitialState string    `yaml:"initialState" json:"initialState"`
	BasedOn      *BasedOn  `yaml:"basedOn,omitempty" json:"basedOn,omitempty"`
	ChangeNote   string    `yaml:"changeNote,omitempty" json:"changeNote,omitempty"`
}

type Effective struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to,omitempty" json:"to,omitempty"`
}

type BasedOn struct {
	CaseType string `yaml:"caseType" json:"caseType"`
	Version  int    `yaml:"version" json:"version"`
}

type Role struct {
	Code string `yaml:"code" json:"code"`
	Kind string `yaml:"kind" json:"kind"`
}

type CodeList struct {
	Code   string      `yaml:"code" json:"code"`
	Values []CodeValue `yaml:"values" json:"values"`
}

type CodeValue struct {
	Code          string `yaml:"code" json:"code"`
	Label         string `yaml:"label" json:"label"`
	ReportingCode string `yaml:"reportingCode,omitempty" json:"reportingCode,omitempty"`
}

type Field struct {
	Code       string `yaml:"code" json:"code"`
	Type       string `yaml:"type" json:"type"`
	CodeList   string `yaml:"codeList,omitempty" json:"codeList,omitempty"`
	Items      string `yaml:"items,omitempty" json:"items,omitempty"`
	Label      string `yaml:"label" json:"label"`
	Validation string `yaml:"validation,omitempty" json:"validation,omitempty"`
	// PublicSearch lets the public find a public case by this value, such as
	// a citation number. The value itself is not published.
	PublicSearch bool `yaml:"publicSearch,omitempty" json:"publicSearch,omitempty"`
}

type State struct {
	Code     string `yaml:"code" json:"code"`
	Name     string `yaml:"name" json:"name"`
	Meaning  string `yaml:"meaning" json:"meaning"`
	Terminal bool   `yaml:"terminal,omitempty" json:"terminal,omitempty"`
}

type Event struct {
	Code          string         `yaml:"code" json:"code"`
	Name          string         `yaml:"name" json:"name"`
	From          []string       `yaml:"from" json:"from"`
	To            string         `yaml:"to" json:"to"`
	Actors        []string       `yaml:"actors" json:"actors"`
	Form          *FormRef       `yaml:"form,omitempty" json:"form,omitempty"`
	FieldBindings []FieldBinding `yaml:"fieldBindings,omitempty" json:"fieldBindings,omitempty"`
	Guard         string         `yaml:"guard,omitempty" json:"guard,omitempty"`
	Effects       []Effect       `yaml:"effects" json:"effects"`
}

// Creates reports whether the event opens a new case.
func (e *Event) Creates() bool { return len(e.From) == 0 }

type FormRef struct {
	Code    string `yaml:"code" json:"code"`
	Edition int    `yaml:"edition" json:"edition"`
}

type FieldBinding struct {
	Field  string   `yaml:"field" json:"field"`
	Access string   `yaml:"access" json:"access"` // read, write, or required
	Roles  []string `yaml:"roles" json:"roles"`
}

// Effect is one effect; which fields apply depends on Type.
type Effect struct {
	Type        string `yaml:"type" json:"type"`
	Text        string `yaml:"text,omitempty" json:"text,omitempty"`
	Documents   string `yaml:"documents,omitempty" json:"documents,omitempty"`
	Queue       string `yaml:"queue,omitempty" json:"queue,omitempty"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Rule        string `yaml:"rule,omitempty" json:"rule,omitempty"`
	Responsible string `yaml:"responsible,omitempty" json:"responsible,omitempty"`
	// Participant is a CEL expression naming the participant a deadline
	// binds, or whose deadline satisfyDeadline closes. Without it the
	// deadline binds the responsible role as a whole.
	Participant    string   `yaml:"participant,omitempty" json:"participant,omitempty"`
	Purpose        string   `yaml:"purpose,omitempty" json:"purpose,omitempty"`
	Audience       []string `yaml:"audience,omitempty" json:"audience,omitempty"`
	UseCase        string   `yaml:"useCase,omitempty" json:"useCase,omitempty"`
	UseCaseVersion int      `yaml:"useCaseVersion,omitempty" json:"useCaseVersion,omitempty"`
}

type Rule struct {
	Code      string     `yaml:"code" json:"code"`
	Authority string     `yaml:"authority" json:"authority"`
	Condition string     `yaml:"condition,omitempty" json:"condition,omitempty"`
	Result    RuleResult `yaml:"result" json:"result"`
}

type RuleResult struct {
	Type     string         `yaml:"type" json:"type"`
	From     string         `yaml:"from,omitempty" json:"from,omitempty"`
	Add      map[string]int `yaml:"add,omitempty" json:"add,omitempty"`
	Calendar string         `yaml:"calendar,omitempty" json:"calendar,omitempty"`
	Roll     string         `yaml:"roll,omitempty" json:"roll,omitempty"`
	Target   string         `yaml:"target,omitempty" json:"target,omitempty"`
	Audience []string       `yaml:"audience,omitempty" json:"audience,omitempty"`
	Document string         `yaml:"document,omitempty" json:"document,omitempty"`
	Queue    string         `yaml:"queue,omitempty" json:"queue,omitempty"`
}

type Form struct {
	Code     string   `yaml:"code" json:"code"`
	Edition  int      `yaml:"edition" json:"edition"`
	Title    string   `yaml:"title" json:"title"`
	Template string   `yaml:"template" json:"template"`
	Fields   []string `yaml:"fields" json:"fields"`
}

var definitionSchema = func() *jsonschema.Schema {
	c := jsonschema.NewCompiler()
	c.Draft = jsonschema.Draft2020
	c.AssertFormat = true
	if err := c.AddResource(schemas.CaseTypeDefinitionV1URL, bytes.NewReader(schemas.CaseTypeDefinitionV1)); err != nil {
		panic(err)
	}
	return c.MustCompile(schemas.CaseTypeDefinitionV1URL)
}()

// Problems lists everything wrong with a definition.
type Problems []string

func (p Problems) Error() string { return "definition: " + strings.Join(p, "; ") }

// Parse reads a definition and checks it against the JSON schema
// (validation check 1). Semantic checks are Validate's.
func Parse(data []byte) (*Definition, error) {
	var generic any
	if err := yaml.Unmarshal(data, &generic); err != nil {
		return nil, fmt.Errorf("definition: %w", err)
	}
	// Round-trip through JSON so the schema sees JSON types.
	j, err := json.Marshal(generic)
	if err != nil {
		return nil, fmt.Errorf("definition: %w", err)
	}
	var doc any
	if err := json.Unmarshal(j, &doc); err != nil {
		return nil, err
	}
	if err := definitionSchema.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			var ps Problems
			for _, leaf := range leaves(ve) {
				ps = append(ps, fmt.Sprintf("structure: %s: %s", leaf.InstanceLocation, leaf.Message))
			}
			return nil, ps
		}
		return nil, err
	}
	var d Definition
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("definition: %w", err)
	}
	return &d, nil
}

func leaves(ve *jsonschema.ValidationError) []*jsonschema.ValidationError {
	if len(ve.Causes) == 0 {
		return []*jsonschema.ValidationError{ve}
	}
	var out []*jsonschema.ValidationError
	for _, c := range ve.Causes {
		out = append(out, leaves(c)...)
	}
	return out
}

// Load reads and parses a definition file.
func Load(path string) (*Definition, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

// Digest is the SHA-256 of the definition's resolved content, in canonical
// JSON. It identifies the version a case pins.
func (d *Definition) Digest() string {
	j, _ := json.Marshal(d)
	var v any
	_ = json.Unmarshal(j, &v)
	canon, _ := json.Marshal(v)
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:])
}

// ID names the version: its case type code and number.
func (d *Definition) ID() string { return fmt.Sprintf("%s v%d", d.CaseType.Code, d.Version.Number) }
