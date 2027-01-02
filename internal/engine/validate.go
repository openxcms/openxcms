package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"openxcms/internal/calendar"
)

// Version is a validated definition, ready to run.
type Version struct {
	Def    *Definition
	Digest string
	cel    *compiled

	states   map[string]*State
	events   map[string]*Event
	rules    map[string]*Rule
	fields   map[string]*Field
	roles    map[string]*Role
	lists    map[string]map[string]bool
	from, to calendar.Date
}

// Options adjust validation.
type Options struct {
	// Dir is the definition file's directory, against which form templates
	// are resolved. Empty skips the template check (for definitions built
	// in memory).
	Dir string
	// UseCases, when set, must hold every use case the definition invokes.
	UseCases *Registry
}

// Validate runs validation checks 2 to 5 and 7 (check 1 is Parse's; check
// 6 compares versions, see CheckOverlaps) and returns the runnable version.
func Validate(d *Definition, o Options) (*Version, error) {
	v := &Version{Def: d, Digest: d.Digest(), states: map[string]*State{}, events: map[string]*Event{}, rules: map[string]*Rule{},
		fields: map[string]*Field{}, roles: map[string]*Role{}, lists: map[string]map[string]bool{}}
	var ps Problems
	bad := func(format string, args ...any) { ps = append(ps, fmt.Sprintf(format, args...)) }

	if d.CELEnvironment != CELEnvironment {
		bad("celEnvironment %d is not supported (this engine has %d)", d.CELEnvironment, CELEnvironment)
	}
	var err error
	if v.from, err = calendar.ParseDate(d.Version.Effective.From); err != nil {
		bad("version.effective.from: %v", err)
	}
	if d.Version.Effective.To != "" {
		if v.to, err = calendar.ParseDate(d.Version.Effective.To); err != nil || !v.from.Before(v.to) {
			bad("version.effective.to must be a date after from")
		}
	}
	if d.Version.BasedOn != nil {
		bad("version.basedOn: resolve the variation before running it (publication resolves it into one complete version)")
	}
	unique := func(kind, code string, seen map[string]bool) {
		if seen[code] {
			bad("%s %s is defined twice", kind, code)
		}
		seen[code] = true
	}
	seen := map[string]map[string]bool{"role": {}, "state": {}, "event": {}, "rule": {}, "field": {}, "code list": {}, "form": {}}
	for i := range d.Roles {
		unique("role", d.Roles[i].Code, seen["role"])
		v.roles[d.Roles[i].Code] = &d.Roles[i]
	}
	for i := range d.States {
		s := &d.States[i]
		unique("state", s.Code, seen["state"])
		if s.Code == "keep" {
			bad("keep is reserved and cannot be a state")
		}
		v.states[s.Code] = s
	}
	for i := range d.CodeLists {
		cl := &d.CodeLists[i]
		unique("code list", cl.Code, seen["code list"])
		v.lists[cl.Code] = map[string]bool{}
		for _, val := range cl.Values {
			if v.lists[cl.Code][val.Code] {
				bad("code list %s has %s twice", cl.Code, val.Code)
			}
			v.lists[cl.Code][val.Code] = true
		}
	}
	for i := range d.Fields {
		f := &d.Fields[i]
		unique("field", f.Code, seen["field"])
		v.fields[f.Code] = f
		if (f.Type == "code" || f.Items == "code") && v.lists[f.CodeList] == nil {
			bad("field %s needs an existing codeList", f.Code)
		}
		if (f.Type == "list") != (f.Items != "") {
			bad("field %s: items is for list fields, and a list field needs it", f.Code)
		}
	}
	for i := range d.Rules {
		unique("rule", d.Rules[i].Code, seen["rule"])
		v.rules[d.Rules[i].Code] = &d.Rules[i]
	}
	forms := map[string]*Form{}
	for i := range d.Forms {
		f := &d.Forms[i]
		key := fmt.Sprintf("%s e%d", f.Code, f.Edition)
		unique("form", key, seen["form"])
		forms[key] = f
		for _, fc := range f.Fields {
			if v.fields[fc] == nil {
				bad("form %s maps field %s, which the definition does not have", key, fc)
			}
		}
		if o.Dir != "" {
			if _, err := os.Stat(filepath.Join(o.Dir, filepath.FromSlash(f.Template))); err != nil {
				bad("form %s: template %s does not exist", key, f.Template)
			}
		}
	}
	if v.states[d.Version.InitialState] == nil {
		bad("version.initialState %s is not a state", d.Version.InitialState)
	}
	role := func(where, r string) {
		if v.roles[r] == nil {
			bad("%s: role %s is not defined", where, r)
		}
	}
	state := func(where, s string) {
		if v.states[s] == nil {
			bad("%s: state %s is not defined", where, s)
		}
	}
	ruleOf := func(where, r string, types ...string) *Rule {
		rr := v.rules[r]
		if rr == nil {
			bad("%s: rule %s is not defined", where, r)
		} else if len(types) > 0 && !slices.Contains(types, rr.Result.Type) {
			bad("%s: rule %s gives %s, not %v", where, r, rr.Result.Type, types)
		}
		return rr
	}
	for _, f := range d.Fields {
		if f.PublicSearch && f.Type != "string" {
			bad("field %s: only a string field may be searched by the public", f.Code)
		}
	}
	for i := range d.Events {
		e := &d.Events[i]
		where := "event " + e.Code
		unique("event", e.Code, seen["event"])
		v.events[e.Code] = e
		for _, s := range e.From {
			state(where+" from", s)
		}
		if e.To != "keep" {
			state(where+" to", e.To)
		} else if e.Creates() {
			bad("%s creates a case, so it cannot keep a state", where)
		}
		for _, a := range e.Actors {
			role(where+" actors", a)
		}
		if e.Form != nil && len(d.Forms) > 0 && forms[fmt.Sprintf("%s e%d", e.Form.Code, e.Form.Edition)] == nil {
			bad("%s: form %s edition %d is not defined", where, e.Form.Code, e.Form.Edition)
		}
		for _, b := range e.FieldBindings {
			if v.fields[b.Field] == nil {
				bad("%s: field %s is not defined", where, b.Field)
			}
			for _, r := range b.Roles {
				role(where+" binding "+b.Field, r)
			}
			// Check 5: a required field must be writable by a role that may
			// submit the event.
			if b.Access == "required" && !slices.ContainsFunc(b.Roles, func(r string) bool { return slices.Contains(e.Actors, r) }) {
				bad("%s: required field %s is writable by no role that may submit the event", where, b.Field)
			}
		}
		for j, ef := range e.Effects {
			w := fmt.Sprintf("%s effect %d (%s)", where, j+1, ef.Type)
			switch ef.Type {
			case "deadline":
				ruleOf(w, ef.Rule, "dueDate")
				role(w+" responsible", ef.Responsible)
			case "satisfyDeadline":
				ruleOf(w, ef.Rule, "dueDate")
			case "applyRule":
				ruleOf(w, ef.Rule)
			case "notice":
				for _, r := range ef.Audience {
					role(w+" audience", r)
				}
			case "invoke":
				if o.UseCases != nil && o.UseCases.get(ef.UseCase, ef.UseCaseVersion) == nil {
					bad("%s: use case %s version %d does not exist", w, ef.UseCase, ef.UseCaseVersion)
				}
			}
		}
	}
	for _, r := range d.Rules {
		w := "rule " + r.Code
		switch r.Result.Type {
		case "restrictDisclosure":
			if v.fields[r.Result.Target] == nil {
				bad("%s: target field %s is not defined", w, r.Result.Target)
			}
			for _, a := range r.Result.Audience {
				role(w+" audience", a)
			}
		case "dueDate":
			for k := range r.Result.Add {
				if !slices.Contains([]string{"days", "courtDays", "months", "years"}, k) {
					bad("%s: add.%s", w, k)
				}
			}
			if r.Result.Calendar == "calendar_days" && (r.Result.Add["courtDays"] != 0 || r.Result.Roll != "none") {
				bad("%s: calendar_days counts no court days and rolls nowhere", w)
			}
		}
	}
	// Check 4: reachability, and a way out of every non-terminal state.
	reached := map[string]bool{d.Version.InitialState: true}
	for _, e := range d.Events {
		if e.Creates() && e.To != "keep" {
			reached[e.To] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, e := range d.Events {
			if e.To == "keep" || reached[e.To] {
				continue
			}
			if slices.ContainsFunc(e.From, func(s string) bool { return reached[s] }) {
				reached[e.To], changed = true, true
			}
		}
	}
	for _, s := range d.States {
		if !reached[s.Code] {
			bad("state %s cannot be reached from the initial state", s.Code)
		}
		if !s.Terminal && !slices.ContainsFunc(d.Events, func(e Event) bool { return slices.Contains(e.From, s.Code) }) {
			bad("state %s is not terminal and has no event out of it", s.Code)
		}
	}
	// Check 3: every expression compiles and type-checks.
	c, cps := compile(d)
	ps = append(ps, cps...)
	v.cel = c
	if len(ps) > 0 {
		return nil, ps
	}
	return v, nil
}

// LoadVersion parses and validates a definition file.
func LoadVersion(path string, reg *Registry) (*Version, error) {
	d, err := Load(path)
	if err != nil {
		return nil, err
	}
	v, err := Validate(d, Options{Dir: filepath.Dir(path), UseCases: reg})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}

// CheckOverlaps is check 6: no two adopted versions of one case type, for
// one court and jurisdiction, are effective on the same day. An open-ended
// version may have a successor (ADR 0054).
func CheckOverlaps(versions []*Version) error {
	var ps Problems
	for i, a := range versions {
		for _, b := range versions[i+1:] {
			if a.Def.CaseType.Code != b.Def.CaseType.Code {
				continue
			}
			aEnd, bEnd := a.to, b.to
			overlap := (aEnd.IsZero() || b.from.Before(aEnd)) && (bEnd.IsZero() || a.from.Before(bEnd))
			// An open-ended version stays in effect until its successor starts.
			older, newer := a, b
			if b.Def.Version.Number < a.Def.Version.Number {
				older, newer = b, a
			}
			if overlap && !(older.to.IsZero() && older.from.Before(newer.from) && older.Def.Version.Number < newer.Def.Version.Number) {
				ps = append(ps, fmt.Sprintf("%s and %s are both effective on some days", a.Def.ID(), b.Def.ID()))
			}
		}
	}
	if len(ps) > 0 {
		return ps
	}
	return nil
}

// EffectiveOn reports whether the version is effective on d.
func (v *Version) EffectiveOn(d calendar.Date) bool {
	return !d.Before(v.from) && (v.to.IsZero() || d.Before(v.to))
}

// RequiresFiling reports whether an event dockets documents from a filing.
func (v *Version) RequiresFiling(code string) bool {
	if ev := v.events[code]; ev != nil {
		for _, ef := range ev.Effects {
			if ef.Type == "docketEntry" && (ef.Documents == "all" || ef.Documents == "lead") {
				return true
			}
		}
	}
	return false
}
