// Package forms reads court form definitions and packets, lays each form out
// as SVG pages, and renders two things from one layout (ADR 0006):
//
//   - the fillable form: SVG pages with native HTML controls positioned over
//     them in foreignObject, for filling in the browser;
//   - the filed document: a standalone SVG with the submitted values drawn in
//     place, laid out and paginated here in Go.
//
// A packet is a set of forms filed together as one filing. Fields with the
// same shared key are filled once for the whole packet.
package forms

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Form is one court form edition (*.form.yaml).
type Form struct {
	FormSpec int    `yaml:"formSpec" json:"formSpec"`
	Code     string `yaml:"code" json:"code"`
	Edition  int    `yaml:"edition" json:"edition"`
	Revised  string `yaml:"revised" json:"revised"` // YYYY-MM-DD
	Title    string `yaml:"title" json:"title"`
	// Court is the court name printed at the top of the first page.
	Court    string    `yaml:"court" json:"court"`
	Caption  Caption   `yaml:"caption" json:"caption"`
	Intro    string    `yaml:"intro" json:"intro,omitempty"` // paragraph under the title
	Sections []Section `yaml:"sections" json:"sections"`
	// Notice is printed in every page's footer, such as "Fictional test form".
	Notice string `yaml:"notice" json:"notice"`
	// Issuer is "filer" (the default) for forms people file, or "court" for
	// documents the court generates, such as orders. A court form is never
	// part of a packet; the court issues it from a filing (see Packet.Issues).
	Issuer       string `yaml:"issuer" json:"issuer,omitempty"`
	Confidential bool   `yaml:"confidential,omitempty" json:"confidential,omitempty"`
	// Checks are rules across answers (formSpec 3), such as an accounting
	// that must balance. The server refuses a filing that breaks one.
	Checks            []Check `yaml:"checks,omitempty" json:"checks,omitempty"`
	requireCaseNumber bool    // packet requires the filer to identify an existing case
	filerKey          string  // the shared key of the name of the person filing the packet
}

// Check is a rule across a form's money answers: the sum of Add minus the
// sum of Subtract must equal Equals. An empty answer counts as zero.
type Check struct {
	ID       string   `yaml:"id" json:"id"`
	Message  string   `yaml:"message" json:"message"`
	Add      []string `yaml:"add" json:"add"`
	Subtract []string `yaml:"subtract,omitempty" json:"subtract,omitempty"`
	Equals   string   `yaml:"equals" json:"equals"`
}

// IssuedByCourt reports whether the court generates this form.
func (f *Form) IssuedByCourt() bool { return f.Issuer == "court" }

// Caption is the block naming the parties and the case number.
type Caption struct {
	// Style is "matter" (In the matter of: one subject) or "versus" (two sides).
	Style string `yaml:"style" json:"style"`
	// Matter introduces the subject in the matter style, such as
	// "In the matter of the guardianship or conservatorship of".
	Matter  string  `yaml:"matter" json:"matter,omitempty"`
	Parties []Field `yaml:"parties" json:"parties"`
	// CaseNumber is "filer" when the filer enters it, or "court" when the
	// clerk assigns it (drawn as a court-use box).
	CaseNumber string `yaml:"caseNumber" json:"caseNumber"`
}

// Section is a numbered part of the form: a heading, paragraphs, and fields.
type Section struct {
	Heading string   `yaml:"heading" json:"heading"`
	Text    []string `yaml:"text" json:"text,omitempty"`
	Fields  []Field  `yaml:"fields" json:"fields,omitempty"`
}

// Field is one input on the form.
type Field struct {
	ID    string `yaml:"id" json:"id"`
	Label string `yaml:"label" json:"label"`
	// Type is text, textarea, date, number, money, email, tel, choice (one
	// option), checks (any options), or check (a single yes box).
	Type     string   `yaml:"type" json:"type"`
	Required bool     `yaml:"required" json:"required,omitempty"`
	Width    string   `yaml:"width" json:"width,omitempty"` // full (default), half, or third
	Lines    int      `yaml:"lines" json:"lines,omitempty"` // textarea height in lines
	Options  []Option `yaml:"options" json:"options,omitempty"`
	// Shared fields with the same key hold one value across a packet.
	Shared string `yaml:"shared" json:"shared,omitempty"`
	// CourtUse fields are completed by the clerk, never by the filer.
	CourtUse bool   `yaml:"courtUse" json:"courtUse,omitempty"`
	Help     string `yaml:"help,omitempty" json:"help,omitempty"`
	Hint     string `yaml:"hint" json:"hint,omitempty"`
	Max      int    `yaml:"max" json:"max,omitempty"` // maximum characters
}

// Option is one choice of a choice or checks field.
type Option struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
}

// Packet is a set of forms filed together (*.packet.yaml).
type Packet struct {
	PacketSpec  int          `yaml:"packetSpec" json:"packetSpec"`
	Code        string       `yaml:"code" json:"code"`
	Title       string       `yaml:"title" json:"title"`
	Description string       `yaml:"description" json:"description"`
	Forms       []PacketForm `yaml:"forms" json:"forms"`
	// Caption names the filing in work queues, from shared keys, such as
	// "Guardianship of {respondent.name}".
	Caption string `yaml:"caption" json:"caption"`
	// Filer is the shared key that holds the filer's name.
	Filer string `yaml:"filer" json:"filer"`
	// Queue is the work queue a submitted packet goes to, such as intake.
	Queue string `yaml:"queue" json:"queue"`
	// CaseNumberPrefix starts the case number assigned when the court first
	// issues a document for the filing, such as GC.
	CaseNumberPrefix     string `yaml:"caseNumberPrefix,omitempty" json:"caseNumberPrefix,omitempty"`
	RequireAssignedJudge bool   `yaml:"requireAssignedJudge,omitempty" json:"requireAssignedJudge,omitempty"`
	ExistingCase         bool   `yaml:"existingCase,omitempty" json:"existingCase,omitempty"`
	// Issues are the documents the court generates from a filed packet: a
	// summons or citation with the court's part completed, or an order.
	Issues []Issue `yaml:"issues" json:"issues,omitempty"`
	// CaseType and Practice describe the case that accepting the filing
	// opens (packetSpec 3), such as "Guardianship and conservatorship" in
	// guardianship_conservatorship. Parties are its participants.
	CaseType string        `yaml:"caseType,omitempty" json:"caseType,omitempty"`
	Practice string        `yaml:"practice,omitempty" json:"practice,omitempty"`
	Parties  []PacketParty `yaml:"parties,omitempty" json:"parties,omitempty"`
	// ReviewBeforeAccept routes the filing to an examiner: the clerk can
	// accept it only after an examiner recommends approval (packetSpec 3).
	ReviewBeforeAccept bool `yaml:"reviewBeforeAccept,omitempty" json:"reviewBeforeAccept,omitempty"`
	// Opens says how accepting the filing opens its case on the write path
	// (packetSpec 4): the case type definition and its opening event, and
	// the event's input from the packet's shared answers.
	Opens *Opens `yaml:"opens,omitempty" json:"opens,omitempty"`
	// Files says how accepting a filing into an open case (existingCase)
	// records it there (packetSpec 4): the case type's event and its input.
	Files *Files `yaml:"files,omitempty" json:"files,omitempty"`
	// Order makes this a court order packet (packetSpec 5, ADR 0032): a
	// judicial officer completes and signs its one court form for an open
	// case in the workspace, and the clerk then enters it, which runs this
	// case type event with the order and the mapped answers as input.
	Order *OrderEntry `yaml:"order,omitempty" json:"order,omitempty"`
}

// WaiverFields names the signed answers and the participant whose
// existing fees this packet can waive.
type WaiverFields struct {
	Decision  string `yaml:"decision" json:"decision"`
	Applicant string `yaml:"applicant" json:"applicant"`
	PayerKey  string `yaml:"payerKey" json:"payerKey"`
	Limit     string `yaml:"limit" json:"limit"`
}

// OrderEntry maps a signed order to a case type event. Without an event,
// entry records a practice-neutral court event and docket entry.
type OrderEntry struct {
	Waiver *WaiverFields `yaml:"waiver,omitempty" json:"waiver,omitempty"`
	Event  string        `yaml:"event" json:"event"`
	// Stamps are the rulings the judicial officer may stamp on the order when
	// signing it, where the court's rules allow a stamp (packetSpec 9).
	Stamps []string     `yaml:"stamps,omitempty" json:"stamps,omitempty"`
	Fields []OrderField `yaml:"fields,omitempty" json:"fields,omitempty"`
}

// OrderField is one input field of the entering event: an answer on the
// order form, with its options mapped to the case type's codes (an option
// mapped to "" is left out), or a fixed list of the case's participant keys.
type OrderField struct {
	Field        string            `yaml:"field" json:"field"`
	Answer       string            `yaml:"answer,omitempty" json:"answer,omitempty"`
	Map          map[string]string `yaml:"map,omitempty" json:"map,omitempty"`
	Participants []string          `yaml:"participants,omitempty" json:"participants,omitempty"`
}

// OrderInput builds the entering event's input from a signed order's
// answers: the order itself (signed, its entry date, its document) and
// each mapped field.
func (o *OrderEntry) OrderInput(values map[string]Value, entryDate, document string) map[string]any {
	in := map[string]any{"order": map[string]any{"signed": true, "entryDate": entryDate, "document": document}}
	for _, f := range o.Fields {
		if f.Participants != nil {
			list := make([]any, len(f.Participants))
			for i, p := range f.Participants {
				list[i] = p
			}
			in[f.Field] = list
			continue
		}
		v := values[f.Answer]
		if v.List != nil || f.Map != nil {
			src := v.List
			if src == nil && strings.TrimSpace(v.Text) != "" {
				src = []string{strings.TrimSpace(v.Text)}
			}
			list := []any{}
			for _, x := range src {
				if f.Map != nil {
					m, ok := f.Map[x]
					if !ok || m == "" {
						continue
					}
					x = m
				}
				list = append(list, x)
			}
			in[f.Field] = list
			continue
		}
		if t := strings.TrimSpace(v.Text); t != "" {
			in[f.Field] = t
		}
	}
	return in
}

// Files maps a packet filed in an open case to an event of its case type.
type Files struct {
	Event  string       `yaml:"event" json:"event"`
	Fields []OpensField `yaml:"fields,omitempty" json:"fields,omitempty"`
	// Packet version 7 selects an alternate event on the locked case and
	// can require text answers to match the original opening documents.
	EventsByState map[string]string `yaml:"eventsByState,omitempty" json:"eventsByState,omitempty"`
	MatchOpening  []string          `yaml:"matchOpening,omitempty" json:"matchOpening,omitempty"`
}

func (f *Files) EventFor(state string) string {
	if event := f.EventsByState[state]; event != "" {
		return event
	}
	return f.Event
}

// OpeningChoice selects a case type and any participant role overrides.
type OpeningChoice struct {
	Values   []string          `yaml:"values" json:"values"`
	CaseType string            `yaml:"caseType" json:"caseType"`
	Title    string            `yaml:"title" json:"title"`
	Roles    map[string]string `yaml:"roles" json:"roles"`
}
type OpeningSelection struct {
	Shared  string          `yaml:"shared" json:"shared"`
	Choices []OpeningChoice `yaml:"choices" json:"choices"`
}

// Opens maps a packet to the opening event of a case type definition.
type Opens struct {
	Select   *OpeningSelection `yaml:"select,omitempty" json:"select,omitempty"`
	CaseType string            `yaml:"caseType" json:"caseType"` // the definition's case type code, such as GC-CONS-ESTATE
	Event    string            `yaml:"event" json:"event"`       // its creating event
	// Fields are event input fields from shared answers.
	Fields []OpensField `yaml:"fields,omitempty" json:"fields,omitempty"`
	// Participants are the case's participants: the case's own key for
	// each, a participant role of the case type, and the shared key that
	// holds the name. One whose answer is empty is left out.
	Participants []OpensParticipant `yaml:"participants" json:"participants"`
}

// Opening resolves an exact set of checked answers from the filed documents.
func (l *Library) Opening(p *Packet, sub Submission) (*Opens, string, error) {
	o := p.Opens
	if o == nil || o.Select == nil {
		return o, p.CaseType, nil
	}
	for _, fv := range sub.Forms {
		form, ok := l.Forms[fv.Code]
		if !ok {
			return nil, "", fmt.Errorf("Form %s is unavailable.", fv.Code)
		}
		for _, f := range form.AllFields() {
			if f.Shared != o.Select.Shared {
				continue
			}
			values := fv.Values[f.ID].List
			for _, c := range o.Select.Choices {
				if len(values) != len(c.Values) || !allSelected(values, c.Values) {
					continue
				}
				chosen := *o
				chosen.CaseType = c.CaseType
				chosen.Participants = slices.Clone(o.Participants)
				for i, pp := range chosen.Participants {
					if role := c.Roles[pp.ID]; role != "" {
						chosen.Participants[i].Role = role
					}
				}
				return &chosen, c.Title, nil
			}
		}
	}
	return nil, "", fmt.Errorf("No case opening matches the filed answer for %s.", o.Select.Shared)
}

func allSelected(values, required []string) bool {
	for _, v := range required {
		if !slices.Contains(values, v) {
			return false
		}
	}
	return true
}

// OpensField is one input field: a shared answer, and for a money answer
// its currency (the engine takes money as "<amount> <currency>").
type OpensField struct {
	Field    string `yaml:"field" json:"field"`
	Shared   string `yaml:"shared" json:"shared"`
	Currency string `yaml:"currency,omitempty" json:"currency,omitempty"`
}

// OpensParticipant is one participant of the opened case.
type OpensParticipant struct {
	ID   string `yaml:"id" json:"id"`
	Role string `yaml:"role" json:"role"`
	Name string `yaml:"name" json:"name"`
	// Address is the shared key of the participant's mailing address,
	// recorded as their address of record for notices (packetSpec 5).
	Address string `yaml:"address,omitempty" json:"address,omitempty"`
}

// PacketParty is a participant in the case a packet opens: a role, and the
// shared key that holds the participant's name. A party whose answer is
// empty (an optional form left out) is not recorded.
type PacketParty struct {
	Role string `yaml:"role" json:"role"`
	Name string `yaml:"name" json:"name"`
}

// Practices are the practice areas a packet's case can belong to.
var Practices = []string{"guardianship_conservatorship", "probate", "family", "civil", "criminal"}

// filingForm applies packet-specific requirements to a copy of the form.
func (p *Packet) filingForm(source *Form) *Form {
	f := *source
	f.requireCaseNumber = p.ExistingCase
	if p.Order == nil {
		f.filerKey = p.Filer
	}
	return &f
}

// Issue is one document the court generates from a filed packet.
type Issue struct {
	Form string `yaml:"form" json:"form"`
	// When names a form of the packet; the document is issued only when the
	// filer included that form (such as an order on a fee waiver request).
	When string `yaml:"when" json:"when,omitempty"`
}

// PacketForm is one form in a packet. Optional forms can be left out.
type PacketForm struct {
	Form     string `yaml:"form" json:"form"`
	Optional bool   `yaml:"optional" json:"optional,omitempty"`
}

// Library is every form and packet in a definitions directory.
type Library struct {
	Forms   map[string]*Form // by code
	Packets []*Packet        // in file-name order
}

// Packet returns the packet with the given code.
func (l *Library) Packet(code string) (*Packet, bool) {
	for _, p := range l.Packets {
		if p.Code == code {
			return p, true
		}
	}
	return nil, false
}

// Load reads every *.form.yaml and *.packet.yaml in dir and validates them.
func Load(dir string) (*Library, error) {
	lib := &Library{Forms: map[string]*Form{}}
	names, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(name)
		switch {
		case strings.HasSuffix(base, ".form.yaml"):
			var f Form
			if err := decodeStrict(data, &f); err != nil {
				return nil, fmt.Errorf("%s: %w", base, err)
			}
			if _, dup := lib.Forms[f.Code]; dup {
				return nil, fmt.Errorf("%s: form %s is defined twice", base, f.Code)
			}
			lib.Forms[f.Code] = &f
		case strings.HasSuffix(base, ".packet.yaml"):
			var p Packet
			if err := decodeStrict(data, &p); err != nil {
				return nil, fmt.Errorf("%s: %w", base, err)
			}
			lib.Packets = append(lib.Packets, &p)
		default:
			return nil, fmt.Errorf("%s: name must end in .form.yaml or .packet.yaml", base)
		}
	}
	if err := lib.Validate(); err != nil {
		return nil, err
	}
	return lib, nil
}

func decodeStrict(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	return dec.Decode(v)
}

// AllFields returns the form's caption parties followed by its section fields.
func (f *Form) AllFields() []*Field {
	var out []*Field
	for i := range f.Caption.Parties {
		out = append(out, &f.Caption.Parties[i])
	}
	if f.Caption.CaseNumber != "" {
		out = append(out, f.caseNumberField())
	}
	for si := range f.Sections {
		for fi := range f.Sections[si].Fields {
			out = append(out, &f.Sections[si].Fields[fi])
		}
	}
	return out
}

// caseNumberField is the caption's case number as a field.
func (f *Form) caseNumberField() *Field {
	return &Field{ID: "case_number", Label: "Case number", Type: "text", Shared: "case.number", CourtUse: f.Caption.CaseNumber == "court", Required: f.requireCaseNumber && f.Caption.CaseNumber == "filer", Max: 40}
}

// Field returns the form's field with the given id.
func (f *Form) Field(id string) (*Field, bool) {
	for _, fd := range f.AllFields() {
		if fd.ID == id {
			return fd, true
		}
	}
	return nil, false
}

// MaxLen is the field's maximum length in characters.
func (fd *Field) MaxLen() int {
	if fd.Max > 0 {
		return fd.Max
	}
	if fd.Type == "textarea" {
		return 4000
	}
	return 200
}
