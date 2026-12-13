package forms

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Submission is a packet as the filer sends it: the forms they included and
// each form's values, keyed by field id.
type Submission struct {
	Packet string       `json:"packet"`
	Lang   string       `json:"lang,omitempty"` // language version the filer used
	Forms  []FormValues `json:"forms"`
	// Attachments are files uploaded before the filing (ADR 0020). Check
	// checks their shape; the server checks each upload itself at commit.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// FormValues are one form's values.
type FormValues struct {
	Code    string           `json:"code"`
	Edition int              `json:"edition"`
	Values  map[string]Value `json:"values"`
}

// Value is a field's value: text for most fields, a list for checks.
type Value struct {
	Text string
	List []string
}

// UnmarshalJSON accepts a string or a list of strings.
func (v *Value) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, &v.List)
	}
	return json.Unmarshal(b, &v.Text)
}

// MarshalJSON writes a list for checks values and a string otherwise.
func (v Value) MarshalJSON() ([]byte, error) {
	if v.List != nil {
		return json.Marshal(v.List)
	}
	return json.Marshal(v.Text)
}

func (v Value) empty() bool { return strings.TrimSpace(v.Text) == "" && len(v.List) == 0 }

// FieldError is a problem with one submitted value.
type FieldError struct {
	Form    string `json:"form"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e FieldError) Error() string { return e.Form + ": " + e.Message }

var (
	reNumber = regexp.MustCompile(`^-?\d{1,9}$`)
	reMoney  = regexp.MustCompile(`^\$?(\d{1,3}(,\d{3}){0,3}|\d{1,12})(\.\d{2})?$`)
	reTel    = regexp.MustCompile(`^[0-9()+\-. ]{7,20}$`)
)

// Check validates a submission against the library. It returns the packet and
// the field errors; a submission with no errors can be filed.
func (l *Library) Check(s Submission) (*Packet, []FieldError) {
	p, ok := l.Packet(s.Packet)
	if !ok {
		return nil, []FieldError{{Message: "Unknown packet."}}
	}
	var errs []FieldError
	add := func(form, field, format string, args ...any) {
		errs = append(errs, FieldError{Form: form, Field: field, Message: fmt.Sprintf(format, args...)})
	}
	included := map[string]FormValues{}
	for _, fv := range s.Forms {
		if _, dup := included[fv.Code]; dup {
			add(fv.Code, "", "The form is included twice.")
			continue
		}
		in := slices.IndexFunc(p.Forms, func(pf PacketForm) bool { return pf.Form == fv.Code })
		if in < 0 {
			add(fv.Code, "", "The form is not part of this packet.")
			continue
		}
		if f := l.Forms[fv.Code]; fv.Edition != f.Edition {
			add(fv.Code, "", "Edition %d of this form is no longer accepted; use edition %d.", fv.Edition, f.Edition)
			continue
		}
		included[fv.Code] = fv
	}
	errs = append(errs, checkAttachments(s.Attachments)...)
	for _, pf := range p.Forms {
		if _, ok := included[pf.Form]; !ok && !pf.Optional {
			add(pf.Form, "", "%s is required in this packet.", l.Forms[pf.Form].Title)
		}
	}
	shared := map[string]string{}
	for _, pf := range p.Forms {
		fv, ok := included[pf.Form]
		if !ok {
			continue
		}
		f := p.filingForm(l.Forms[pf.Form])
		for id := range fv.Values {
			if _, ok := f.Field(id); !ok {
				add(f.Code, id, "Unknown field %q.", id)
			}
		}
		bad := map[string]bool{}
		for _, fd := range f.AllFields() {
			v := fv.Values[fd.ID]
			if msg := checkValue(fd, v); msg != "" {
				add(f.Code, fd.ID, "%s", msg)
				bad[fd.ID] = true
				continue
			}
			if fd.Shared != "" && !fd.CourtUse {
				norm := v.Text + "\x00" + strings.Join(v.List, "\x00")
				if prev, seen := shared[fd.Shared]; seen && prev != norm {
					add(f.Code, fd.ID, "%s must match the same answer on the other forms.", fd.Label)
				}
				shared[fd.Shared] = norm
			}
		}
		for _, ck := range f.Checks {
			if ok, checked := ck.holds(fv.Values, bad); checked && !ok {
				add(f.Code, ck.Equals, "%s", ck.Message)
			}
		}
	}
	return p, errs
}

// holds evaluates a check in cents. It is not checked when one of its
// answers is itself invalid; that answer has its own error.
func (ck Check) holds(values map[string]Value, bad map[string]bool) (ok, checked bool) {
	var sum int64
	for _, list := range []struct {
		ids  []string
		sign int64
	}{{ck.Add, 1}, {ck.Subtract, -1}, {[]string{ck.Equals}, -1}} {
		for _, id := range list.ids {
			if bad[id] {
				return false, false
			}
			cents, valid := Cents(values[id].Text)
			if !valid {
				return false, false
			}
			sum += list.sign * cents
		}
	}
	return sum == 0, true
}

// Cents parses a money answer, such as "$1,250.00", as whole cents. An
// empty answer is zero.
func Cents(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	if !reMoney.MatchString(s) {
		return 0, false
	}
	s = strings.ReplaceAll(strings.TrimPrefix(s, "$"), ",", "")
	whole, frac, _ := strings.Cut(s, ".")
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}
	c := int64(0)
	if frac != "" {
		c, _ = strconv.ParseInt(frac, 10, 64)
	}
	return w*100 + c, true
}

// checkValue returns what is wrong with a value, or "".
func checkValue(fd *Field, v Value) string {
	if fd.CourtUse {
		if !v.empty() {
			return fd.Label + " is for court use only."
		}
		return ""
	}
	if v.empty() {
		if fd.Required {
			return fd.Label + " is required."
		}
		return ""
	}
	if fd.Type == "checks" {
		if v.Text != "" {
			return fd.Label + " must be a list of options."
		}
		seen := map[string]bool{}
		for _, item := range v.List {
			if !hasOption(fd, item) || seen[item] {
				return fd.Label + " has an option that is not on the form."
			}
			seen[item] = true
		}
		return ""
	}
	if v.List != nil {
		return fd.Label + " must be a single answer."
	}
	t := v.Text
	if utf8.RuneCountInString(t) > fd.MaxLen() {
		return fmt.Sprintf("%s is limited to %d characters.", fd.Label, fd.MaxLen())
	}
	for _, r := range t {
		if unicode.IsControl(r) && !(fd.Type == "textarea" && (r == '\n' || r == '\t')) {
			return fd.Label + " contains characters that cannot be printed."
		}
	}
	t = strings.TrimSpace(t)
	switch fd.Type {
	case "date":
		if _, err := time.Parse(time.DateOnly, t); err != nil {
			return fd.Label + " must be a date."
		}
	case "number":
		if !reNumber.MatchString(t) {
			return fd.Label + " must be a whole number."
		}
	case "money":
		if !reMoney.MatchString(t) {
			return fd.Label + " must be an amount in dollars, such as 1250.00."
		}
	case "email":
		if a, err := mail.ParseAddress(t); err != nil || a.Address != t {
			return fd.Label + " must be an email address."
		}
	case "tel":
		if !reTel.MatchString(t) {
			return fd.Label + " must be a phone number."
		}
	case "choice":
		if !hasOption(fd, t) {
			return fd.Label + " has an answer that is not on the form."
		}
	case "check":
		if t != "yes" {
			return fd.Label + " must be checked or left empty."
		}
	}
	return ""
}

func hasOption(fd *Field, v string) bool {
	return slices.ContainsFunc(fd.Options, func(o Option) bool { return o.Value == v })
}

// SharedValues returns the scalar answers used in captions and party names.
func (l *Library) SharedValues(s Submission) map[string]string {
	values, _ := l.SharedAnswers(s)
	return values
}

// SharedAnswers keeps check box groups as lists for event field mappings.
// Repeated keys in a checked submission already agree across forms.
func (l *Library) SharedAnswers(s Submission) (map[string]string, map[string][]string) {
	out := map[string]string{}
	checks := map[string][]string{}
	for _, fv := range s.Forms {
		f, ok := l.Forms[fv.Code]
		if !ok {
			continue
		}
		for _, fd := range f.AllFields() {
			if fd.Shared == "" {
				continue
			}
			v := fv.Values[fd.ID]
			if len(v.List) > 0 {
				checks[fd.Shared] = v.List
			} else if text := strings.TrimSpace(v.Text); text != "" {
				out[fd.Shared] = text
			}
		}
	}
	return out, checks
}

// FillTemplate replaces {key} slots with shared values.
func FillTemplate(tmpl string, values map[string]string) string {
	return reSlot.ReplaceAllStringFunc(tmpl, func(m string) string { return values[m[1:len(m)-1]] })
}

// Matches compares required shared answers without changing the filed text.
func (f *Files) Matches(original, current map[string]string) bool {
	normalize := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for _, key := range f.MatchOpening {
		a, b := normalize(original[key]), normalize(current[key])
		if a == "" || !strings.EqualFold(a, b) {
			return false
		}
	}
	return true
}
