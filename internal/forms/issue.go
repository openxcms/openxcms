package forms

import (
	"fmt"
	"slices"
	"strings"
)

// Court context keys: values the court supplies when it issues a document.
// Form fields take them through their shared key, such as
// `shared: court.hearing_date`.
const (
	KeyCaseNumber  = "case.number"
	KeyToday       = "court.today"
	KeyClerk       = "court.clerk"
	KeyJudge       = "court.judge"
	KeyHearingDate = "court.hearing_date"
	KeyHearingTime = "court.hearing_time"
	KeyHearingRoom = "court.hearing_room"
	KeyReportDue   = "court.report_due"
)

// Issued is a document the court generated.
type Issued struct {
	Confidential bool
	Form         *Form
	Values       map[string]Value // by field id, as drawn
	SVG          string
	Pages        int
}

// Issue generates a document for the court. Each field takes, in order: the
// value filed on the same form (when the form was part of the filing), or
// the value of its shared key from the filing or the court context. Court-
// use fields are completed here. A required field left empty is an error,
// since the document would be incomplete.
func (l *Library) Issue(code string, filed map[string]Value, shared map[string]Value, msgs map[string]string) (*Issued, error) {
	f, ok := l.Forms[code]
	if !ok {
		return nil, fmt.Errorf("no form %q", code)
	}
	values := map[string]Value{}
	var missing []string
	for _, fd := range f.AllFields() {
		v, ok := filed[fd.ID]
		if !ok || v.empty() {
			v = shared[fd.Shared]
		}
		if !v.empty() {
			if msg := checkValue(&Field{ID: fd.ID, Label: fd.Label, Type: fd.Type, Options: fd.Options, Max: fd.Max}, v); msg != "" {
				return nil, fmt.Errorf("%s: %s", code, msg)
			}
			values[fd.ID] = v
		} else if fd.Required {
			missing = append(missing, fd.Label)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s cannot be issued without: %s", f.Title, strings.Join(missing, "; "))
	}
	svg, pages := RenderDocument(f, values, msgs)
	return &Issued{Confidential: f.Confidential, Form: f, Values: values, SVG: svg, Pages: pages}, nil
}

// Applies reports whether a packet includes the source form for this issue.
func (is Issue) Applies(s Submission) bool {
	return is.When == "" || slices.ContainsFunc(s.Forms, func(f FormValues) bool { return f.Code == is.When })
}

// IssueNeeds reports whether an applicable document uses this court value.
// A conditional order left out of a packet must not trigger a deadline.
func (l *Library) IssueNeeds(s Submission, key string) bool {
	p, ok := l.Packet(s.Packet)
	if !ok {
		return false
	}
	for _, is := range p.Issues {
		if f := l.Forms[is.Form]; f != nil && is.Applies(s) &&
			slices.ContainsFunc(f.AllFields(), func(fd *Field) bool { return fd.Shared == key }) {
			return true
		}
	}
	return false
}

// IssueAll generates every document a filed packet calls for. context holds
// the court's values (case number, dates, clerk, judge) by shared key.
func (l *Library) IssueAll(s Submission, context map[string]Value, msgs map[string]string) ([]*Issued, error) {
	p, ok := l.Packet(s.Packet)
	if !ok {
		return nil, fmt.Errorf("unknown packet %q", s.Packet)
	}
	shared := map[string]Value{}
	private := map[string]bool{} // keys supplied exclusively by confidential forms
	filed := map[string]map[string]Value{}
	for _, fv := range s.Forms {
		filed[fv.Code] = fv.Values
		f, ok := l.Forms[fv.Code]
		if !ok {
			continue
		}
		for _, fd := range f.AllFields() {
			if v := fv.Values[fd.ID]; fd.Shared != "" && !v.empty() {
				if _, seen := shared[fd.Shared]; !seen || !f.Confidential {
					private[fd.Shared] = f.Confidential
				}
				shared[fd.Shared] = v
			}
		}
	}
	for k, v := range context {
		shared[k] = v
		delete(private, k)
	}
	var out []*Issued
	for _, is := range p.Issues {
		if !is.Applies(s) {
			continue
		}
		doc, err := l.Issue(is.Form, filed[is.Form], shared, msgs)
		if err != nil {
			return nil, err
		}
		if is.When != "" && l.Forms[is.When].Confidential {
			doc.Confidential = true
		}
		for _, fd := range doc.Form.AllFields() {
			if private[fd.Shared] && !doc.Values[fd.ID].empty() {
				doc.Confidential = true
			}
		}
		out = append(out, doc)
	}
	return out, nil
}
