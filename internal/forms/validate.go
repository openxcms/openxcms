package forms

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	reCode   = regexp.MustCompile(`^[A-Z][A-Z0-9-]*$`)
	reID     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	reShared = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	reSlot   = regexp.MustCompile(`\{([^{}]*)\}`)
)

// FieldTypes are the field types a form may use.
var FieldTypes = map[string]bool{
	"text": true, "textarea": true, "date": true, "number": true, "money": true,
	"email": true, "tel": true, "choice": true, "checks": true, "check": true,
}

type checker struct{ errs []string }

func (c *checker) fail(path, format string, args ...any) {
	c.errs = append(c.errs, path+": "+fmt.Sprintf(format, args...))
}

// Validate checks every form and packet and the references between them.
func (l *Library) Validate() error {
	c := &checker{}
	for code, f := range l.Forms {
		c.form(code, f)
	}
	seen := map[string]bool{}
	for _, p := range l.Packets {
		if seen[p.Code] {
			c.fail("packet "+p.Code, "is defined twice")
		}
		seen[p.Code] = true
		c.packet(l, p)
	}
	if len(c.errs) > 0 {
		return errors.New(strings.Join(c.errs, "\n"))
	}
	return nil
}

func (c *checker) form(path string, f *Form) {
	if f.FormSpec < 1 || f.FormSpec > 4 {
		c.fail(path, "unsupported formSpec")
	}
	if len(f.Checks) > 0 && f.FormSpec < 3 {
		c.fail(path, "checks require formSpec 3")
	}
	checkIDs := map[string]bool{}
	for i, ck := range f.Checks {
		cp := fmt.Sprintf("%s.checks[%d]", path, i)
		if !reID.MatchString(ck.ID) || checkIDs[ck.ID] {
			c.fail(cp+".id", "must be a unique lower-case id, got %q", ck.ID)
		}
		checkIDs[ck.ID] = true
		if strings.TrimSpace(ck.Message) == "" {
			c.fail(cp+".message", "is required")
		}
		if len(ck.Add) == 0 || ck.Equals == "" {
			c.fail(cp, "needs add and equals")
		}
		for _, id := range append(append(append([]string{}, ck.Add...), ck.Subtract...), ck.Equals) {
			if fd, ok := f.Field(id); !ok || fd.Type != "money" {
				c.fail(cp, "%q is not a money field of the form", id)
			}
		}
	}
	if f.Confidential && f.FormSpec < 2 {
		c.fail(path, "confidential requires formSpec 2")
	}
	if !reCode.MatchString(f.Code) {
		c.fail(path+".code", "must be upper case letters, digits, and hyphens, got %q", f.Code)
	}
	if f.Edition < 1 {
		c.fail(path+".edition", "must be 1 or more")
	}
	if _, err := time.Parse(time.DateOnly, f.Revised); err != nil {
		c.fail(path+".revised", "must be a date (YYYY-MM-DD), got %q", f.Revised)
	}
	if f.Issuer != "" && f.Issuer != "filer" && f.Issuer != "court" {
		c.fail(path+".issuer", "must be filer or court, got %q", f.Issuer)
	}
	for k, v := range map[string]string{"title": f.Title, "court": f.Court, "notice": f.Notice} {
		if strings.TrimSpace(v) == "" {
			c.fail(path+"."+k, "is required")
		}
	}
	switch f.Caption.Style {
	case "matter":
		if f.Caption.Matter == "" || len(f.Caption.Parties) != 1 {
			c.fail(path+".caption", "the matter style needs matter text and exactly one party")
		}
	case "versus":
		if len(f.Caption.Parties) != 2 {
			c.fail(path+".caption", "the versus style needs exactly two parties")
		}
	default:
		c.fail(path+".caption.style", "must be matter or versus, got %q", f.Caption.Style)
	}
	if f.Caption.CaseNumber != "filer" && f.Caption.CaseNumber != "court" {
		c.fail(path+".caption.caseNumber", "must be filer or court, got %q", f.Caption.CaseNumber)
	}
	for i, p := range f.Caption.Parties {
		if p.Type != "text" {
			c.fail(fmt.Sprintf("%s.caption.parties[%d]", path, i), "caption parties must be text fields")
		}
	}
	if len(f.Sections) == 0 {
		c.fail(path+".sections", "a form needs at least one section")
	}
	ids := map[string]bool{}
	for _, fd := range f.AllFields() {
		fp := path + ".field " + fd.ID
		if !reID.MatchString(fd.ID) {
			c.fail(fp, "id must be snake_case")
		}
		if ids[fd.ID] {
			c.fail(fp, "id is used twice in the form")
		}
		ids[fd.ID] = true
		if fd.ID != "case_number" {
			if f.FormSpec == 4 && strings.TrimSpace(fd.Help) == "" {
				c.fail(fp+".help", "is required in formSpec 4")
			}
			if f.FormSpec < 4 && fd.Help != "" {
				c.fail(fp+".help", "requires formSpec 4")
			}
		}
		c.field(fp, fd)
	}
	for i, s := range f.Sections {
		if strings.TrimSpace(s.Heading) == "" {
			c.fail(fmt.Sprintf("%s.sections[%d].heading", path, i), "is required")
		}
		if len(s.Text) == 0 && len(s.Fields) == 0 {
			c.fail(fmt.Sprintf("%s.sections[%d]", path, i), "needs text or fields")
		}
	}
}

func (c *checker) field(fp string, fd *Field) {
	if !FieldTypes[fd.Type] {
		c.fail(fp, "unknown type %q", fd.Type)
		return
	}
	if strings.TrimSpace(fd.Label) == "" {
		c.fail(fp, "label is required")
	}
	switch fd.Width {
	case "", "full":
	case "half", "third":
		if fd.Type == "textarea" || fd.Type == "choice" || fd.Type == "checks" {
			c.fail(fp, "a %s field must be full width", fd.Type)
		}
	default:
		c.fail(fp, "width must be full, half, or third, got %q", fd.Width)
	}
	if fd.Lines != 0 && (fd.Type != "textarea" || fd.Lines < 2 || fd.Lines > 20) {
		c.fail(fp, "lines is for textarea fields, from 2 to 20")
	}
	hasOptions := fd.Type == "choice" || fd.Type == "checks"
	if hasOptions != (len(fd.Options) > 0) {
		c.fail(fp, "options are required for choice and checks fields, and only for them")
	}
	if fd.Type == "choice" && len(fd.Options) < 2 {
		c.fail(fp, "a choice needs at least two options")
	}
	vals := map[string]bool{}
	for _, o := range fd.Options {
		if !reID.MatchString(o.Value) || vals[o.Value] || strings.TrimSpace(o.Label) == "" {
			c.fail(fp, "option %q needs a unique snake_case value and a label", o.Value)
		}
		vals[o.Value] = true
	}
	if fd.Shared != "" && !reShared.MatchString(fd.Shared) {
		c.fail(fp, "shared key must be dotted snake_case, got %q", fd.Shared)
	}
	if fd.CourtUse && fd.Required {
		c.fail(fp, "a court-use field cannot be required of the filer; the court completes it")
	}
	if fd.Max < 0 || fd.Max > 4000 {
		c.fail(fp, "max must be between 1 and 4000")
	}
}

func (c *checker) packet(l *Library, p *Packet) {
	path := "packet " + p.Code
	if p.PacketSpec < 1 || p.PacketSpec > 9 {
		c.fail(path, "unsupported packetSpec")
	}
	if p.RequireAssignedJudge && (p.PacketSpec < 6 || len(p.Issues) == 0 || p.Order != nil) {
		c.fail(path+".requireAssignedJudge", "needs packetSpec 6 and documents to issue")
	}
	if p.Order != nil {
		c.orderPacket(l, p, path)
		return
	}
	if p.PacketSpec < 3 && (p.CaseType != "" || p.Practice != "" || len(p.Parties) > 0 || p.ReviewBeforeAccept) {
		c.fail(path, "caseType, practice, parties, and reviewBeforeAccept need packetSpec 3")
	}
	if !reCode.MatchString(p.Code) {
		c.fail(path+".code", "must be upper case letters, digits, and hyphens")
	}
	if strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Description) == "" {
		c.fail(path, "title and description are required")
	}
	if !reID.MatchString(p.Queue) {
		c.fail(path+".queue", "must name a work queue, got %q", p.Queue)
	}
	if len(p.Forms) == 0 {
		c.fail(path+".forms", "a packet needs at least one form")
		return
	}
	if p.ExistingCase {
		if p.PacketSpec < 2 || p.CaseNumberPrefix != "" {
			c.fail(path, "existingCase requires packetSpec 2 and no caseNumberPrefix")
		}
		if !slices.ContainsFunc(p.Forms, func(pf PacketForm) bool {
			f := l.Forms[pf.Form]
			return !pf.Optional && f != nil && f.Caption.CaseNumber == "filer"
		}) {
			c.fail(path, "existingCase needs a required form with a filer-entered case number")
		}
	} else if !reCode.MatchString(p.CaseNumberPrefix) {
		c.fail(path+".caseNumberPrefix", "must be upper case letters, such as GC, got %q", p.CaseNumberPrefix)
	}
	used, required := map[string]bool{}, 0
	for _, pf := range p.Forms {
		if f, ok := l.Forms[pf.Form]; !ok {
			c.fail(path+".forms", "unknown form %q", pf.Form)
		} else if f.IssuedByCourt() {
			c.fail(path+".forms", "%s is issued by the court; list it under issues, not forms", pf.Form)
		}
		if used[pf.Form] {
			c.fail(path+".forms", "form %s is listed twice", pf.Form)
		}
		used[pf.Form] = true
		if !pf.Optional {
			required++
		}
	}
	if required == 0 {
		c.fail(path+".forms", "at least one form must be required")
	}
	for i, is := range p.Issues {
		ip := fmt.Sprintf("%s.issues[%d]", path, i)
		f, ok := l.Forms[is.Form]
		if !ok {
			c.fail(ip, "unknown form %q", is.Form)
			continue
		}
		if !f.IssuedByCourt() && !slices.ContainsFunc(f.AllFields(), func(fd *Field) bool { return fd.CourtUse }) {
			c.fail(ip, "%s has nothing for the court to complete; issue court forms or forms with court-use fields", is.Form)
		}
		if is.When != "" && !used[is.When] {
			c.fail(ip+".when", "%q is not a form of the packet", is.When)
		}
	}
	shared := p.sharedFields(l)
	for key, list := range shared {
		first := list[0]
		for _, fd := range list[1:] {
			if fd.Type != first.Type || optionKey(fd) != optionKey(first) {
				c.fail(path, "shared key %q has different types or options on different forms", key)
				break
			}
		}
	}
	for _, m := range reSlot.FindAllStringSubmatch(p.Caption, -1) {
		if _, ok := shared[m[1]]; !ok {
			c.fail(path+".caption", "{%s} is not a shared key of the packet's forms", m[1])
		}
	}
	if strings.TrimSpace(p.Caption) == "" {
		c.fail(path+".caption", "is required")
	}
	if _, ok := shared[p.Filer]; !ok {
		c.fail(path+".filer", "%q is not a shared key of the packet's forms", p.Filer)
	}
	if p.PacketSpec >= 3 && !p.ExistingCase {
		if strings.TrimSpace(p.CaseType) == "" || !slices.Contains(Practices, p.Practice) {
			c.fail(path, "a packet that opens a case needs a caseType and a practice (one of %s)", strings.Join(Practices, ", "))
		}
		if len(p.Parties) == 0 {
			c.fail(path+".parties", "a packet that opens a case needs at least one party")
		}
	}
	if p.ExistingCase && (p.CaseType != "" || p.Practice != "" || len(p.Parties) > 0) {
		c.fail(path, "existingCase files into a case that already has its type and parties")
	}
	if p.Opens != nil {
		c.opens(p, path+".opens", shared)
	}
	if p.Files != nil {
		if p.PacketSpec < 4 || !p.ExistingCase || p.Opens != nil {
			c.fail(path+".files", "needs packetSpec 4 and an existingCase packet")
		}
		if !reEngineCode.MatchString(p.Files.Event) {
			c.fail(path+".files.event", "must be an event code")
		}
		c.inputFields(path+".files", p.Files.Fields, shared)
		if p.PacketSpec < 7 && (p.Files.EventsByState != nil || p.Files.MatchOpening != nil) {
			c.fail(path+".files", "eventsByState and matchOpening need packetSpec 7")
		}
		for state, event := range p.Files.EventsByState {
			if !reEngineCode.MatchString(state) || !reEngineCode.MatchString(event) {
				c.fail(path+".files.eventsByState", "expected state and event codes")
			}
		}
		seen := map[string]bool{}
		for _, key := range p.Files.MatchOpening {
			fs := shared[key]
			if seen[key] || len(fs) == 0 || fs[0].Type != "text" || !fs[0].Required || fs[0].CourtUse {
				c.fail(path+".files.matchOpening", "expected distinct required shared text answers")
			}
			seen[key] = true
		}
	}
	roles := map[string]bool{}
	for i, pp := range p.Parties {
		ip := fmt.Sprintf("%s.parties[%d]", path, i)
		if strings.TrimSpace(pp.Role) == "" {
			c.fail(ip+".role", "is required")
		}
		if roles[pp.Role+"/"+pp.Name] {
			c.fail(ip, "is listed twice")
		}
		roles[pp.Role+"/"+pp.Name] = true
		if list, ok := shared[pp.Name]; !ok {
			c.fail(ip+".name", "%q is not a shared key of the packet's forms", pp.Name)
		} else if list[0].Type != "text" {
			c.fail(ip+".name", "%q must be a text answer", pp.Name)
		}
	}
}

// sharedFields maps each shared key to its fields across the packet's forms.
func (p *Packet) sharedFields(l *Library) map[string][]*Field {
	out := map[string][]*Field{}
	for _, pf := range p.Forms {
		f, ok := l.Forms[pf.Form]
		if !ok {
			continue
		}
		for _, fd := range f.AllFields() {
			if fd.Shared != "" {
				out[fd.Shared] = append(out[fd.Shared], fd)
			}
		}
	}
	// Documents the court issues take their answers from the same keys, so
	// their types must agree too.
	for _, is := range p.Issues {
		f, ok := l.Forms[is.Form]
		if !ok {
			continue
		}
		for _, fd := range f.AllFields() {
			if fd.Shared != "" && !strings.HasPrefix(fd.Shared, "court.") && len(out[fd.Shared]) > 0 && !slices.Contains(out[fd.Shared], fd) {
				out[fd.Shared] = append(out[fd.Shared], fd)
			}
		}
	}
	return out
}

func optionKey(fd *Field) string {
	var b strings.Builder
	for _, o := range fd.Options {
		b.WriteString(o.Value + "|")
	}
	return b.String()
}

var (
	reCaseTypeCode = regexp.MustCompile(`^[A-Z][A-Z0-9-]*$`)
	reEngineCode   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	reInputField   = regexp.MustCompile(`^[a-z][A-Za-z0-9_]*$`)
	reParticipant  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

// opens checks a packet's mapping to its case type's opening event. The
// case type itself is checked when the court publishes it; acceptance
// refuses a packet whose case type the court has not published.
func (c *checker) opens(p *Packet, path string, shared map[string][]*Field) {
	o := p.Opens
	if p.PacketSpec < 4 || p.ExistingCase {
		c.fail(path, "needs packetSpec 4 and a packet that opens a case")
	}
	if !reCaseTypeCode.MatchString(o.CaseType) || !reEngineCode.MatchString(o.Event) {
		c.fail(path, "caseType must be a case type code and event an event code")
	}
	seen := map[string]bool{}
	c.inputFields(path, o.Fields, shared)
	if len(o.Participants) == 0 {
		c.fail(path+".participants", "is required")
	}
	for i, pp := range o.Participants {
		ip := fmt.Sprintf("%s.participants[%d]", path, i)
		if !reParticipant.MatchString(pp.ID) || !reEngineCode.MatchString(pp.Role) || seen["participant "+pp.ID+"/"+pp.Role] {
			c.fail(ip, "needs an id and a role code, once each")
		}
		seen["participant "+pp.ID+"/"+pp.Role] = true
		if list, ok := shared[pp.Name]; !ok {
			c.fail(ip+".name", "%q is not a shared key of the packet's forms", pp.Name)
		} else if list[0].Type != "text" {
			c.fail(ip+".name", "%q must be a text answer", pp.Name)
		}
		if pp.Address != "" {
			if p.PacketSpec < 5 {
				c.fail(ip+".address", "needs packetSpec 5")
			} else if list, ok := shared[pp.Address]; !ok || (list[0].Type != "text" && list[0].Type != "textarea") {
				c.fail(ip+".address", "%q is not a text answer shared by the packet's forms", pp.Address)
			}
		}
	}
	if sel := o.Select; sel != nil {
		fs := shared[sel.Shared]
		if p.PacketSpec < 6 || len(fs) == 0 || fs[0].Type != "checks" || !fs[0].Required || len(sel.Choices) == 0 {
			c.fail(path+".select", "needs packetSpec 6, a required shared checks field, and choices")
			return
		}
		keys := map[string]bool{}
		for _, ch := range sel.Choices {
			vals := slices.Clone(ch.Values)
			slices.Sort(vals)
			key := strings.Join(vals, "|")
			distinct := slices.Compact(vals)
			if len(vals) == 0 || keys[key] || len(distinct) != len(vals) || !reCaseTypeCode.MatchString(ch.CaseType) || strings.TrimSpace(ch.Title) == "" {
				c.fail(path+".select", "invalid or duplicate opening choice %q", key)
			}
			keys[key] = true
			for _, v := range vals {
				if !slices.ContainsFunc(fs[0].Options, func(opt Option) bool { return opt.Value == v }) {
					c.fail(path+".select", "unknown choice value %q", v)
				}
			}
			for id, role := range ch.Roles {
				if !reEngineCode.MatchString(role) || !slices.ContainsFunc(o.Participants, func(pp OpensParticipant) bool { return pp.ID == id }) {
					c.fail(path+".select", "invalid role mapping for %q", id)
				}
			}
		}
		// Every nonempty subset of the options must have an opening.
		if len(fs[0].Options) >= 63 || uint64(len(keys)) != (uint64(1)<<len(fs[0].Options))-1 {
			c.fail(path+".select", "cover every nonempty combination of options")
		}
	}
}

// orderPacket checks a court order packet (packetSpec 5): one form the
// court issues, signed for an open case, and its mapping to the event the
// clerk's entry runs. The case type itself is checked when it is published.
func (c *checker) orderPacket(l *Library, p *Packet, path string) {
	o := p.Order
	if p.PacketSpec < 5 {
		c.fail(path+".order", "needs packetSpec 5")
	}
	if p.ExistingCase || p.CaseNumberPrefix != "" || p.Opens != nil || p.Files != nil || len(p.Issues) > 0 || p.CaseType != "" || len(p.Parties) > 0 || p.ReviewBeforeAccept {
		c.fail(path, "an order packet is signed in an open case; it has no existingCase, caseNumberPrefix, opens, files, issues, caseType, parties, or review")
	}
	if !reCode.MatchString(p.Code) || strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Description) == "" || strings.TrimSpace(p.Caption) == "" {
		c.fail(path, "code, title, description, and caption are required")
	}
	if !reID.MatchString(p.Queue) {
		c.fail(path+".queue", "must name the work queue of the clerks who enter orders, got %q", p.Queue)
	}
	if len(p.Forms) != 1 || p.Forms[0].Optional {
		c.fail(path+".forms", "an order packet has exactly one form, required")
		return
	}
	f, ok := l.Forms[p.Forms[0].Form]
	if !ok {
		c.fail(path+".forms", "unknown form %q", p.Forms[0].Form)
		return
	}
	if !f.IssuedByCourt() {
		c.fail(path+".forms", "%s is not a form the court issues", f.Code)
	}
	if p.Filer != KeyJudge || !slices.ContainsFunc(f.AllFields(), func(fd *Field) bool { return fd.Shared == KeyJudge }) {
		c.fail(path+".filer", "an order's filer is the signing judicial officer, %s, a shared key of its form", KeyJudge)
	}
	if len(o.Stamps) > 0 && (p.PacketSpec < 9 || o.Waiver != nil) {
		c.fail(path+".order.stamps", "needs packetSpec 9, and a fee waiver has its own decision")
	}
	for i, s := range o.Stamps {
		if StampLabels[s] == "" || slices.Contains(o.Stamps[:i], s) {
			c.fail(path+".order.stamps", "must be granted, granted_in_part, or denied, each once, got %q", s)
		}
	}
	if w := o.Waiver; w != nil {
		d, ok := f.Field(w.Decision)
		a, aok := f.Field(w.Applicant)
		limit, lok := f.Field(w.Limit)
		if p.PacketSpec < 8 || !reID.MatchString(w.PayerKey) || !ok || d.Type != "choice" || !aok || a.Type != "text" || !lok || limit.Type != "money" {
			c.fail(path+".order.waiver", "needs packetSpec 8, a payer key, decision choice, applicant text and money limit")
		} else {
			for _, v := range []string{"granted", "granted_partly", "denied"} {
				if !slices.ContainsFunc(d.Options, func(opt Option) bool { return opt.Value == v }) {
					c.fail(path+".order.waiver", "missing decision %s", v)
				}
			}
		}
	}
	if o.Event != "" && !reEngineCode.MatchString(o.Event) {
		c.fail(path+".order.event", "must be an event code")
	}
	if o.Event == "" && len(o.Fields) > 0 {
		c.fail(path+".order.fields", "only an order with an event has input fields")
	}
	seen := map[string]bool{}
	for i, of := range o.Fields {
		ip := fmt.Sprintf("%s.order.fields[%d]", path, i)
		if !reInputField.MatchString(of.Field) || seen[of.Field] || of.Field == "order" || of.Field == "participants" || of.Field == "filing" {
			c.fail(ip+".field", "must be a field code, once, and not order, participants, or filing")
		}
		seen[of.Field] = true
		if (of.Answer == "") == (of.Participants == nil) {
			c.fail(ip, "needs an answer or participants, not both")
			continue
		}
		for _, pk := range of.Participants {
			if !reParticipant.MatchString(pk) {
				c.fail(ip+".participants", "%q is not a participant key", pk)
			}
		}
		if of.Answer == "" {
			if of.Map != nil {
				c.fail(ip+".map", "only an answer is mapped")
			}
			continue
		}
		fd, ok := f.Field(of.Answer)
		if !ok {
			c.fail(ip+".answer", "%q is not a field of %s", of.Answer, f.Code)
			continue
		}
		if of.Map != nil {
			if fd.Type != "choice" && fd.Type != "checks" {
				c.fail(ip+".map", "only a choice or checks answer is mapped")
			}
			for k, v := range of.Map {
				if !hasOption(fd, k) || (v != "" && !reEngineCode.MatchString(v)) {
					c.fail(ip+".map", "%q must be an option of %s mapped to a code", k, fd.ID)
				}
			}
			for _, opt := range fd.Options {
				if _, ok := of.Map[opt.Value]; !ok {
					c.fail(ip+".map", "option %q of %s is not mapped; map it to \"\" to leave it out", opt.Value, fd.ID)
				}
			}
		}
	}
}

// inputFields checks an event's input fields from shared answers.
func (c *checker) inputFields(path string, fields []OpensField, shared map[string][]*Field) {
	seen := map[string]bool{}
	for i, f := range fields {
		ip := fmt.Sprintf("%s.fields[%d]", path, i)
		if !reInputField.MatchString(f.Field) || seen[f.Field] || f.Field == "participants" || f.Field == "filing" {
			c.fail(ip+".field", "must be a field code, once, and not participants or filing")
		}
		seen[f.Field] = true
		list, ok := shared[f.Shared]
		switch {
		case !ok:
			c.fail(ip+".shared", "%q is not a shared key of the packet's forms", f.Shared)
		case list[0].Type == "money" && !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(f.Currency):
			c.fail(ip+".currency", "a money answer needs its currency, such as USD")
		case list[0].Type != "money" && f.Currency != "":
			c.fail(ip+".currency", "only a money answer has a currency")
		}
	}
}
