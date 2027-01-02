package forms

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Whoever writes a form or packet is told exactly what is wrong, one mistake
// at a time.
func TestEveryDefinitionMistakeIsNamed(t *testing.T) {
	form := func(code string, e func(*Form)) func(*Library) { return func(l *Library) { e(l.Forms[code]) } }
	petition := func(e func(*Form)) func(*Library) { return form("GC-PETITION", e) }
	field := func(e func(*Field)) func(*Library) {
		return petition(func(f *Form) { e(&f.Sections[0].Fields[0]) })
	}
	packet := func(code string, e func(*Packet)) func(*Library) {
		return func(l *Library) {
			p, ok := l.Packet(code)
			if !ok {
				panic(code)
			}
			e(p)
		}
	}
	open := func(e func(*Packet)) func(*Library) { return packet("GC-PETITION-PACKET", e) }
	choice := func(e func(*OpeningChoice)) func(*Library) {
		return open(func(p *Packet) { e(&p.Opens.Select.Choices[0]) })
	}
	files := func(has func(*Files) bool, e func(*Packet)) func(*Library) {
		return func(l *Library) {
			for _, p := range l.Packets {
				if p.Files != nil && has(p.Files) {
					e(p)
					return
				}
			}
			panic("no such packet")
		}
	}
	order := func(e func(*Packet)) func(*Library) { return packet("GC-ORDER-PACKET", e) }

	for _, tc := range []struct {
		name string
		edit func(*Library)
		want string
	}{
		{"a format from the future", petition(func(f *Form) { f.FormSpec = 5 }), "unsupported formSpec"},
		{"a code in small letters", petition(func(f *Form) { f.Code = "gc-petition" }), `got "gc-petition"`},
		{"edition zero", petition(func(f *Form) { f.Edition = 0 }), "edition: must be 1 or more"},
		{"an issuer in capitals", petition(func(f *Form) { f.Issuer = "Court" }), `issuer: must be filer or court, got "Court"`},
		{"a notice of spaces", petition(func(f *Form) { f.Notice = "\u00a0" }), "notice: is required"},
		{"a matter with two parties", petition(func(f *Form) { f.Caption.Parties = append(f.Caption.Parties, f.Caption.Parties[0]) }), "matter text and exactly one party"},
		{"a dispute with one party", petition(func(f *Form) { f.Caption.Style = "versus" }), "exactly two parties"},
		{"a caption in another style", petition(func(f *Form) { f.Caption.Style = "ex parte" }), `caption.style: must be matter or versus, got "ex parte"`},
		{"a case number from nowhere", petition(func(f *Form) { f.Caption.CaseNumber = "" }), "caption.caseNumber: must be filer or court"},
		{"a party that is a date", petition(func(f *Form) { f.Caption.Parties[0].Type = "date" }), "caption parties must be text fields"},
		{"a form without sections", petition(func(f *Form) { f.Sections = nil }), "at least one section"},
		{"a section without a heading", petition(func(f *Form) { f.Sections[0].Heading = "" }), "sections[0].heading: is required"},
		{"a section of nothing", petition(func(f *Form) { f.Sections = append(f.Sections, Section{Heading: "x"}) }), "needs text or fields"},
		{"a secret form too old to be one", petition(func(f *Form) { f.Confidential, f.FormSpec = true, 1 }), "confidential requires formSpec 2"},
		{"two sums of one ID", form("GC-ACCOUNT", func(f *Form) { f.Checks = append(f.Checks, f.Checks[0]) }), "must be a unique lower-case id"},
		{"a sum of nothing", form("GC-ACCOUNT", func(f *Form) { f.Checks[0].Add = nil }), "needs add and equals"},

		{"a field's ID with a dash", field(func(fd *Field) { fd.ID = "first-name" }), "id must be snake_case"},
		{"a field without words", field(func(fd *Field) { fd.Label = " " }), "label is required"},
		{"a field without help", petition(func(f *Form) { f.FormSpec, f.Sections[0].Fields[0].Help = 4, "" }), "help: is required in formSpec 4"},
		{"a field of a quarter", field(func(fd *Field) { fd.Width = "quarter" }), `width must be full, half, or third, got "quarter"`},
		{"lines on a name", field(func(fd *Field) { fd.Lines = 3 }), "lines is for textarea fields"},
		{"a shared key in capitals", field(func(fd *Field) { fd.Shared = "Filer.Name" }), `dotted snake_case, got "Filer.Name"`},
		{"room for more than is kept", field(func(fd *Field) { fd.Max = 4001 }), "max must be between 1 and 4000"},
		{"one option twice", petition(func(f *Form) { o := &f.Sections[1].Fields[3].Options; *o = append(*o, (*o)[0]) }), "needs a unique snake_case value"},

		{"a packet format from the future", open(func(p *Packet) { p.PacketSpec = 10 }), "unsupported packetSpec"},
		{"a packet twice", func(l *Library) { l.Packets = append(l.Packets, l.Packets[0]) }, "is defined twice"},
		{"a packet's code in small letters", open(func(p *Packet) { p.Code = "gc" }), "upper case letters, digits, and hyphens"},
		{"a packet nobody described", open(func(p *Packet) { p.Description = "" }), "title and description are required"},
		{"a queue with a space", open(func(p *Packet) { p.Queue = "in take" }), `must name a work queue, got "in take"`},
		{"a packet without forms", open(func(p *Packet) { p.Forms = nil }), "a packet needs at least one form"},
		{"a number that starts in small letters", open(func(p *Packet) { p.CaseNumberPrefix = "gc" }), `such as GC, got "gc"`},
		{"one form twice", open(func(p *Packet) { p.Forms = append(p.Forms, p.Forms[0]) }), "is listed twice"},
		{"every form optional", open(func(p *Packet) {
			for i := range p.Forms {
				p.Forms[i].Optional = true
			}
		}), "at least one form must be required"},
		{"a judge for no document", open(func(p *Packet) { p.RequireAssignedJudge, p.Issues = true, nil }), "needs packetSpec 6 and documents to issue"},
		{"an order nobody wrote", open(func(p *Packet) { p.Issues[0].Form = "NO-SUCH" }), `issues[0]: unknown form "NO-SUCH"`},
		{"a packet without a caption", open(func(p *Packet) { p.Caption = "  " }), "caption: is required"},
		{"a filer nobody names", open(func(p *Packet) { p.Filer = "nobody.name" }), `filer: "nobody.name" is not a shared key`},
		{"an old case with a new number", files(func(*Files) bool { return true }, func(p *Packet) { p.CaseNumberPrefix = "GC" }), "existingCase requires packetSpec 2 and no caseNumberPrefix"},
		{"an old case nobody can name", files(func(*Files) bool { return true }, func(p *Packet) {
			for i := range p.Forms {
				p.Forms[i].Optional = true
			}
		}), "needs a required form with a filer-entered case number"},

		{"a case type in small letters", open(func(p *Packet) { p.Opens.CaseType = "gc" }), "caseType must be a case type code"},
		{"a case without people", open(func(p *Packet) { p.Opens.Participants = nil }), "participants: is required"},
		{"a person in two words", open(func(p *Packet) { p.Opens.Participants[0].ID = "the respondent" }), "needs an id and a role code, once each"},
		{"a choice made twice", choice(func(c *OpeningChoice) { c.Values = []string{"conservator_estate"} }), `invalid or duplicate opening choice "conservator_estate"`},
		{"a choice not on the form", choice(func(c *OpeningChoice) { c.Values = []string{"guardian_pet"} }), `unknown choice value "guardian_pet"`},
		{"a role for a stranger", choice(func(c *OpeningChoice) { c.Roles = map[string]string{"stranger": "x"} }), `invalid role mapping for "stranger"`},
		{"an answer that opens nothing", open(func(p *Packet) { p.Opens.Select.Choices = p.Opens.Select.Choices[:2] }), "cover every nonempty combination"},
		{"a field the engine keeps for itself", open(func(p *Packet) { p.Opens.Fields[0].Field = "participants" }), "not participants or filing"},
		{"money without its currency", open(func(p *Packet) { p.Opens.Fields[0].Currency = "$" }), "needs its currency, such as USD"},
		{"a name in dollars", open(func(p *Packet) { p.Opens.Fields[0].Shared = "filer.name" }), "only a money answer has a currency"},

		{"papers for a case not yet open", files(func(*Files) bool { return true }, func(p *Packet) { p.PacketSpec = 3 }), "files: needs packetSpec 4"},
		{"an event in capitals", files(func(*Files) bool { return true }, func(p *Packet) { p.Files.Event = "File" }), "files.event: must be an event code"},
		{"a state in capitals", files(func(f *Files) bool { return f.EventsByState != nil }, func(p *Packet) { p.Files.EventsByState = map[string]string{"Open": "x"} }), "expected state and event codes"},
		{"one answer matched twice", files(func(f *Files) bool { return len(f.MatchOpening) > 0 }, func(p *Packet) { p.Files.MatchOpening = append(p.Files.MatchOpening, p.Files.MatchOpening[0]) }), "expected distinct required shared text answers"},

		{"an order packet nobody described", order(func(p *Packet) { p.Title = "" }), "code, title, description, and caption are required"},
		{"an order for no queue", order(func(p *Packet) { p.Queue = "" }), "must name the work queue of the clerks"},
		{"an order nobody wrote down", order(func(p *Packet) { p.Forms[0].Form = "NO-SUCH" }), `unknown form "NO-SUCH"`},
		{"an order's event in capitals", order(func(p *Packet) { p.Order.Event = "Enter" }), "order.event: must be an event code"},
		{"an order for a person in two words", order(func(p *Packet) { p.Order.Fields[0].Participants = []string{"the appointee"} }), `"the appointee" is not a participant key`},
		{"people that are mapped", order(func(p *Packet) { p.Order.Fields[0].Map = map[string]string{} }), "only an answer is mapped"},
		{"an option mapped to words", order(func(p *Packet) { p.Order.Fields[1].Map["medical"] = "Medical care" }), `"medical" must be an option of`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lib := loadLib(t)
			tc.edit(lib)
			if err := lib.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
	t.Run("a waiver that cannot be denied", func(t *testing.T) {
		lib := loadLib(t)
		for _, p := range lib.Packets {
			if p.Order == nil || p.Order.Waiver == nil {
				continue
			}
			for _, fd := range lib.Forms[p.Forms[0].Form].AllFields() {
				if fd.ID == p.Order.Waiver.Decision {
					fd.Options[len(fd.Options)-1].Value = "refused"
				}
			}
			if err := lib.Validate(); err == nil || !strings.Contains(err.Error(), "missing decision ") {
				t.Errorf("%v", err)
			}
			return
		}
		t.Fatal("no waiver order")
	})
}

// Which case an accepted petition opens.
func TestOpeningByAnswer(t *testing.T) {
	lib := loadLib(t)
	p, _ := lib.Packet("GC-PETITION-PACKET")
	sub := func(values ...string) Submission {
		s := submission(lib, "GC-PETITION-PACKET", false)
		for _, fv := range s.Forms {
			for _, fd := range lib.Forms[fv.Code].AllFields() {
				if fd.Shared == "appointment.type" {
					fv.Values[fd.ID] = Value{List: values}
				}
			}
		}
		return s
	}
	for _, tc := range []struct {
		name   string
		values []string
		want   string
	}{
		{"the person", []string{"guardian_person"}, "GC-GUARD-PERSON proposed_guardian"},
		{"the estate keeps the packet's role", []string{"conservator_estate"}, "GC-CONS-ESTATE proposed_conservator"},
		{"both, in the other order", []string{"conservator_estate", "guardian_person"}, "GC-PERSON-ESTATE proposed_guardian_conservator"},
		{"one of them twice", []string{"guardian_person", "guardian_person"}, ""},
		{"neither", nil, ""},
		{"an answer in capitals", []string{"GUARDIAN_PERSON"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, title, err := lib.Opening(p, sub(tc.values...))
			got := ""
			if err == nil {
				got = o.CaseType + " " + o.Participants[2].Role
			}
			if got != tc.want || (err == nil) != (title != "") {
				t.Errorf("%q %q %v", got, title, err)
			}
			if p.Opens.Participants[2].Role != "proposed_conservator" {
				t.Fatal("the packet itself was changed")
			}
		})
	}
	t.Run("a form that was withdrawn", func(t *testing.T) {
		if _, _, err := lib.Opening(p, Submission{Forms: []FormValues{{Code: "GC-OLD"}}}); err == nil || !strings.Contains(err.Error(), "GC-OLD") {
			t.Error(err)
		}
	})
	t.Run("a packet with one opening", func(t *testing.T) {
		o := &Opens{CaseType: "CV"}
		if got, title, err := lib.Opening(&Packet{Opens: o, CaseType: "Civil"}, Submission{}); got != o || title != "Civil" || err != nil {
			t.Error(got, title, err)
		}
	})
}

func TestOrderInputText(t *testing.T) {
	o := &OrderEntry{Fields: []OrderField{{Field: "reason", Answer: "why"}, {Field: "blank", Answer: "none"}, {Field: "powers", Answer: "power", Map: map[string]string{"a": "sell", "b": ""}}, {Field: "days", Answer: "days"}}}
	got := o.OrderInput(map[string]Value{"why": {Text: " Año \n"}, "none": {Text: " "}, "power": {Text: " a "}, "days": {List: []string{"2", "1"}}}, "2027-03-15", "d")
	if fmt.Sprint(got) != "map[days:[2 1] order:map[document:d entryDate:2027-03-15 signed:true] powers:[sell] reason:Año]" {
		t.Errorf("%v", got)
	}
}

func TestDocumentsThatCannotBeMade(t *testing.T) {
	lib := loadLib(t)
	if _, err := lib.Issue("NO-SUCH", nil, nil, nil); err == nil {
		t.Error("a document of no form")
	}
	if _, err := lib.IssueAll(Submission{Packet: "NO-SUCH"}, nil, nil); err == nil || lib.IssueNeeds(Submission{Packet: "NO-SUCH"}, "judge.name") {
		t.Error("documents of no packet")
	}
	s := submission(lib, "GC-PETITION-PACKET", false)
	s.Forms = append(s.Forms, s.Forms[0])
	found := false
	_, problems := lib.Check(s)
	for _, p := range problems {
		found = found || strings.Contains(fmt.Sprint(p), "included twice")
	}
	if !found {
		t.Error("a form sent twice")
	}
}

func TestDefinitionFiles(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("../../definitions/forms", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var some string
	names, _ := filepath.Glob("../../definitions/forms/*.form.yaml")
	some = read(filepath.Base(names[0]))
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a file of neither kind":        {map[string]string{"notes.yaml": "a: 1"}, "name must end in .form.yaml or .packet.yaml"},
		"one form in two files":         {map[string]string{"a.form.yaml": some, "b.form.yaml": some}, "b.form.yaml: form "},
		"a packet with a word too many": {map[string]string{"a.packet.yaml": "packetSpec: 1\ncolor: red"}, "a.packet.yaml: "},
		"a packet without its forms":    {map[string]string{"a.packet.yaml": read("1-guardianship.packet.yaml")}, "unknown form"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for f, body := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v", err)
			}
		})
	}
	t.Run("a folder whose name is a broken pattern", func(t *testing.T) {
		if _, err := Load("[a"); err == nil {
			t.Error("loaded")
		}
	})
}
