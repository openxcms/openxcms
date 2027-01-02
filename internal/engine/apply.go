package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openxcms/internal/calendar"
)

// Case is a case's current state, as the engine sees it.
type Case struct {
	ID           string                    `json:"id"`
	State        string                    `json:"state"`
	Revision     int                       `json:"revision"`
	Fields       map[string]any            `json:"fields"`
	Participants []Participant             `json:"participants"`
	Deadlines    []OpenDeadline            `json:"deadlines"`
	Records      map[string]map[string]any `json:"records,omitempty"` // practice records: kind → ID → value
}

// Participant is a person or organization in the case, in a role.
type Participant struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Name string `json:"name,omitempty"`
}

// OpenDeadline is a deadline not yet satisfied.
type OpenDeadline struct {
	Rule        string        `json:"rule"`
	Due         calendar.Date `json:"due"`
	Responsible string        `json:"responsible"`
	Participant string        `json:"participant,omitempty"` // the participant it binds, when it binds one
}

// Actor is who submits the command, with their roles in this case.
type Actor struct {
	ID    string   `json:"id"`
	Roles []string `json:"roles"`
}

// Command is one event to apply.
type Command struct {
	Event string
	Actor Actor
	Input map[string]any
	Now   time.Time
	// ExpectedRevision, if set, must equal the case's revision: the
	// submitter saw that revision (domain rule 1).
	ExpectedRevision int
}

// Env is the court's environment for an evaluation.
type Env struct {
	Calendar *calendar.Calendar
	UseCases *Registry
}

// Rejection says why an event was refused.
type Rejection struct {
	Code       string         `json:"code"` // unknown_event, wrong_state, not_permitted, revision_conflict, invalid_input, guard, rule, use_case
	Message    string         `json:"message"`
	Expression string         `json:"expression,omitempty"`
	Seen       map[string]any `json:"seen,omitempty"`
}

func (r *Rejection) Error() string { return r.Message }

// Outcome is everything an accepted event does. The caller commits it in
// one transaction.
type Outcome struct {
	Event        string         `json:"event"`
	Creates      bool           `json:"creates"`
	From         string         `json:"from,omitempty"`
	To           string         `json:"to"`
	Revision     int            `json:"revision"` // the case's revision after the event
	Fields       map[string]any `json:"fields,omitempty"`
	Participants []Participant  `json:"participants,omitempty"` // added by the event
	Docket       []DocketEntry  `json:"docket,omitempty"`
	OpenTasks    []Task         `json:"openTasks,omitempty"`
	CompleteIn   []string       `json:"completeTasksIn,omitempty"` // queues
	Deadlines    []Deadline     `json:"deadlines,omitempty"`
	Satisfied    []DeadlineRef  `json:"satisfied,omitempty"` // open deadlines this event meets
	Notices      []Notice       `json:"notices,omitempty"`
	Restrictions []Restriction  `json:"restrictions,omitempty"`
	Records      []Record       `json:"records,omitempty"`
	UseCases     []string       `json:"useCases,omitempty"`
	Definition   string         `json:"definition"` // the version's digest
}

type DocketEntry struct {
	Text      string   `json:"text"`
	Documents []string `json:"documents,omitempty"` // document version IDs
}

type Task struct {
	Queue string `json:"queue"`
	Title string `json:"title"`
}

// DeadlineRef names open deadlines: a rule, and one participant's
// deadline under it, or every deadline under it when Participant is empty.
type DeadlineRef struct {
	Rule        string `json:"rule"`
	Participant string `json:"participant,omitempty"`
}

type Deadline struct {
	Rule        string         `json:"rule"`
	Authority   string         `json:"authority"`
	Responsible string         `json:"responsible,omitempty"`
	Participant string         `json:"participant,omitempty"`
	Due         calendar.Date  `json:"due"`
	Trace       calendar.Trace `json:"trace"`
}

type Notice struct {
	Purpose  string   `json:"purpose"`
	Audience []string `json:"audience"`
}

type Restriction struct {
	Rule      string   `json:"rule"`
	Authority string   `json:"authority"`
	Target    string   `json:"target"`
	Audience  []string `json:"audience"`
}

func reject(code, format string, args ...any) *Rejection {
	return &Rejection{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Apply decides what an event does to a case: c is nil for an event that
// creates one. It returns a *Rejection as the error when the event may not
// happen, and another error when it could not be evaluated.
func (v *Version) Apply(c *Case, cmd Command, env Env) (*Outcome, error) {
	ev := v.events[cmd.Event]
	if ev == nil {
		return nil, reject("unknown_event", "%s has no event %s.", v.Def.ID(), cmd.Event)
	}
	if ev.Creates() != (c == nil) {
		if c == nil {
			return nil, reject("wrong_state", "%s needs an existing case.", ev.Name)
		}
		return nil, reject("wrong_state", "%s opens a new case; this case already exists.", ev.Name)
	}
	if c != nil && !slices.Contains(ev.From, c.State) {
		return nil, reject("wrong_state", "%s is not allowed while the case is %s.", ev.Name, v.stateName(c.State))
	}
	if !slices.ContainsFunc(cmd.Actor.Roles, func(r string) bool { return slices.Contains(ev.Actors, r) }) {
		return nil, reject("not_permitted", "Your role in this case may not use \"%s\".", ev.Name)
	}
	if c != nil && cmd.ExpectedRevision != 0 && cmd.ExpectedRevision != c.Revision {
		return nil, reject("revision_conflict", "The case changed since you opened it (revision %d, now %d). Reload it and try again.", cmd.ExpectedRevision, c.Revision)
	}
	if cmd.Input == nil {
		cmd.Input = map[string]any{}
	}
	input, err := normalize(cmd.Input)
	if err != nil {
		return nil, reject("invalid_input", "The input is not valid: %v", err)
	}
	today := calendar.DateOf(cmd.Now.UTC())
	if env.Calendar != nil {
		if today, err = env.Calendar.Today(cmd.Now); err != nil {
			return nil, err
		}
	}
	if !v.EffectiveOn(today) && ev.Creates() {
		return nil, reject("wrong_state", "%s is not in effect on %s.", v.Def.ID(), today)
	}

	out := &Outcome{Event: ev.Code, Creates: ev.Creates(), To: ev.To, Fields: map[string]any{}, Definition: v.Digest}
	if c != nil {
		out.From, out.Revision = c.State, c.Revision+1
		if ev.To == "keep" {
			out.To = c.State
		}
	} else {
		out.Revision = 1
	}

	// Participants an event adds, from input.participants.
	if rej := v.addParticipants(c, input, out); rej != nil {
		return nil, rej
	}
	// Field bindings: the actor writes what their role may write.
	if rej := v.bindFields(ev, withParticipants(c, out), cmd.Actor, input, out); rej != nil {
		return nil, rej
	}
	ec := evalCtx{calendar: env.Calendar, vars: vars(caseValue(withParticipants(c, out), out), input, actorValue(cmd.Actor), cmd.Now, today)}
	for code, val := range out.Fields {
		if f := v.fields[code]; f.Validation != "" {
			ok, err := v.cel.evalBool(f.Validation, ec)
			if err != nil || !ok {
				return nil, &Rejection{Code: "invalid_input", Message: fmt.Sprintf("%s is not valid.", f.Label), Expression: f.Validation, Seen: map[string]any{code: val}}
			}
		}
	}
	if ev.Guard != "" {
		ok, err := v.cel.evalBool(ev.Guard, ec)
		if err != nil || !ok {
			r := &Rejection{Code: "guard", Message: fmt.Sprintf("The conditions for \"%s\" are not met.", ev.Name), Expression: ev.Guard, Seen: seen(ev.Guard, ec.vars)}
			if err != nil {
				r.Message += " (" + err.Error() + ")"
			}
			return nil, r
		}
	}
	for _, ef := range ev.Effects {
		if err := v.effect(ef, c, cmd, input, today, env, ec, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (v *Version) stateName(code string) string {
	if s := v.states[code]; s != nil {
		return strings.ToLower(s.Name)
	}
	return code
}

func (v *Version) bindFields(ev *Event, c *Case, actor Actor, input map[string]any, out *Outcome) *Rejection {
	writable := map[string]*FieldBinding{}
	for i := range ev.FieldBindings {
		b := &ev.FieldBindings[i]
		if b.Access != "read" && slices.ContainsFunc(actor.Roles, func(r string) bool { return slices.Contains(b.Roles, r) }) {
			writable[b.Field] = b
		}
	}
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		f := v.fields[k]
		if f == nil {
			continue // event form data, not a case field
		}
		if writable[k] == nil {
			return reject("not_permitted", "Your role may not set %s in this event.", f.Label)
		}
		val, err := v.checkValue(f, f.Type, input[k], c)
		if err != nil {
			return reject("invalid_input", "%s: %v", f.Label, err)
		}
		out.Fields[k] = val
	}
	for k, b := range writable {
		if b.Access == "required" {
			if _, ok := out.Fields[k]; !ok {
				return reject("invalid_input", "%s is required.", v.fields[k].Label)
			}
		}
	}
	return nil
}

var reMoney = regexp.MustCompile(`^(-?)(\d{1,15})(?:\.(\d{2}))? ([A-Z]{3})$`)

// Money is an amount in minor units with its currency: never a float.
type Money struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

// ParseMoney reads "125000.00 USD".
func ParseMoney(s string) (Money, error) {
	m := reMoney.FindStringSubmatch(s)
	if m == nil {
		return Money{}, errors.New(`money is written like "125000.00 USD"`)
	}
	whole, _ := strconv.ParseInt(m[2], 10, 64)
	cents := int64(0)
	if m[3] != "" {
		cents, _ = strconv.ParseInt(m[3], 10, 64)
	}
	minor := whole*100 + cents
	if m[1] == "-" {
		minor = -minor
	}
	return Money{Minor: minor, Currency: m[4]}, nil
}

// checkValue validates a field value and returns it as stored.
func (v *Version) checkValue(f *Field, typ string, val any, c *Case) (any, error) {
	switch typ {
	case "string", "text", "documentRef":
		s, ok := val.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, errors.New("expected text")
		}
		if typ == "string" && (utf8.RuneCountInString(s) > 500 || strings.ContainsAny(s, "\n\r")) {
			return nil, errors.New("expected one line of text")
		}
		return s, nil
	case "integer":
		n, ok := val.(int64)
		if !ok {
			return nil, errors.New("expected a whole number")
		}
		return n, nil
	case "boolean":
		b, ok := val.(bool)
		if !ok {
			return nil, errors.New("expected true or false")
		}
		return b, nil
	case "date":
		s, _ := val.(string)
		if _, err := calendar.ParseDate(s); err != nil {
			return nil, err
		}
		return s, nil
	case "instant":
		s, _ := val.(string)
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return nil, errors.New("expected a time with its offset")
		}
		return s, nil
	case "money":
		s, _ := val.(string)
		m, err := ParseMoney(s)
		if err != nil {
			return nil, err
		}
		return map[string]any{"minor": m.Minor, "currency": m.Currency}, nil
	case "code":
		s, _ := val.(string)
		if !v.lists[f.CodeList][s] {
			return nil, fmt.Errorf("%q is not in %s", s, f.CodeList)
		}
		return s, nil
	case "participantRef":
		s, _ := val.(string)
		if c == nil || !slices.ContainsFunc(c.Participants, func(p Participant) bool { return p.ID == s }) {
			return nil, fmt.Errorf("%q is not a participant in the case", s)
		}
		return s, nil
	case "list":
		items, ok := val.([]any)
		if !ok {
			return nil, errors.New("expected a list")
		}
		out := make([]any, 0, len(items))
		for _, it := range items {
			x, err := v.checkValue(f, f.Items, it, c)
			if err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		return out, nil
	}
	return nil, fmt.Errorf("field type %s", typ)
}

func (v *Version) effect(ef Effect, c *Case, cmd Command, input map[string]any, today calendar.Date, env Env, ec evalCtx, out *Outcome) error {
	switch ef.Type {
	case "docketEntry":
		out.Docket = append(out.Docket, DocketEntry{Text: ef.Text, Documents: documents(ef.Documents, input)})
	case "openTask":
		out.OpenTasks = append(out.OpenTasks, Task{Queue: ef.Queue, Title: ef.Title})
	case "completeTasks":
		out.CompleteIn = append(out.CompleteIn, ef.Queue)
	case "notice":
		out.Notices = append(out.Notices, Notice{Purpose: ef.Purpose, Audience: ef.Audience})
	case "deadline", "applyRule":
		r := v.rules[ef.Rule]
		if r.Condition != "" {
			ok, err := v.cel.evalBool(r.Condition, ec)
			if err != nil {
				return &Rejection{Code: "rule", Message: fmt.Sprintf("Rule %s could not be evaluated: %v", r.Code, err), Expression: r.Condition, Seen: seen(r.Condition, ec.vars)}
			}
			if !ok {
				return nil
			}
		}
		switch r.Result.Type {
		case "dueDate":
			d, err := v.dueDate(r, ec, env)
			if err != nil {
				return err
			}
			d.Responsible = ef.Responsible
			if d.Participant, err = v.participantOf(ef, c, out, ec); err != nil {
				return err
			}
			out.Deadlines = append(out.Deadlines, d)
		case "restrictDisclosure":
			out.Restrictions = append(out.Restrictions, Restriction{Rule: r.Code, Authority: r.Authority, Target: r.Result.Target, Audience: r.Result.Audience})
		case "requireDocument":
			if !hasDocument(input, r.Result.Document) {
				return reject("rule", "A document is required: %s (%s).", strings.ReplaceAll(r.Result.Document, "_", " "), r.Authority)
			}
		case "routeWork":
			out.OpenTasks = append(out.OpenTasks, Task{Queue: r.Result.Queue, Title: r.Code})
		}
	case "satisfyDeadline":
		ref := DeadlineRef{Rule: ef.Rule}
		var err error
		if ref.Participant, err = v.participantOf(ef, c, out, ec); err != nil {
			return err
		}
		open := c != nil && slices.ContainsFunc(c.Deadlines, func(d OpenDeadline) bool {
			return d.Rule == ref.Rule && (ref.Participant == "" || d.Participant == ref.Participant)
		})
		if open { // an answer filed before service has no deadline to meet
			out.Satisfied = append(out.Satisfied, ref)
		}
	case "invoke":
		uc := env.UseCases.get(ef.UseCase, ef.UseCaseVersion)
		if uc == nil {
			return fmt.Errorf("engine: use case %s version %d is not available", ef.UseCase, ef.UseCaseVersion)
		}
		res, err := uc.Run(UseCaseInput{Case: withParticipants(c, out), Input: input, Actor: cmd.Actor, Now: cmd.Now, Today: today})
		if err != nil {
			return fmt.Errorf("%s: %w", ef.UseCase, err)
		}
		if res.Reject != "" {
			return reject("use_case", "%s", res.Reject)
		}
		out.Records = append(out.Records, res.Records...)
		out.UseCases = append(out.UseCases, fmt.Sprintf("%s v%d", ef.UseCase, ef.UseCaseVersion))
	}
	return nil
}

// participantOf evaluates an effect's participant expression and checks that
// the case has that participant. It returns "" when the effect names none.
func (v *Version) participantOf(ef Effect, c *Case, out *Outcome, ec evalCtx) (string, error) {
	if ef.Participant == "" {
		return "", nil
	}
	id, err := v.cel.evalString(ef.Participant, ec)
	cc := withParticipants(c, out)
	if err != nil || cc == nil || !slices.ContainsFunc(cc.Participants, func(p Participant) bool { return p.ID == id }) {
		return "", &Rejection{Code: "invalid_input", Message: fmt.Sprintf("%q is not a participant in the case.", id), Expression: ef.Participant, Seen: seen(ef.Participant, ec.vars)}
	}
	return id, nil
}

func (v *Version) dueDate(r *Rule, ec evalCtx, env Env) (Deadline, error) {
	from, err := v.cel.evalDate(r.Result.From, ec)
	if err != nil {
		return Deadline{}, &Rejection{Code: "rule", Message: fmt.Sprintf("Rule %s has no date to count from: %v", r.Code, err), Expression: r.Result.From, Seen: seen(r.Result.From, ec.vars)}
	}
	if r.Result.Calendar == "court" && env.Calendar == nil {
		return Deadline{}, fmt.Errorf("engine: rule %s needs the court's calendar", r.Code)
	}
	cal := env.Calendar
	req := calendar.Request{From: from, Roll: calendar.Roll(r.Result.Roll), CalendarDays: r.Result.Calendar == "calendar_days",
		Rule: fmt.Sprintf("%s (%s, %s)", r.Code, r.Authority, v.Def.ID()),
		Add:  calendar.Offset{Years: r.Result.Add["years"], Months: r.Result.Add["months"], Days: r.Result.Add["days"], CourtDays: r.Result.Add["courtDays"]}}
	res, err := calendar.Compute(cal, req)
	if err != nil {
		return Deadline{}, fmt.Errorf("engine: rule %s: %w", r.Code, err)
	}
	return Deadline{Rule: r.Code, Authority: r.Authority, Due: res.Due, Trace: res.Trace}, nil
}

// documents picks the document versions a docket entry links.
func documents(which string, input map[string]any) []string {
	var out []string
	switch which {
	case "lead", "all":
		filing, _ := input["filing"].(map[string]any)
		items, _ := filing["items"].([]any)
		for _, it := range items {
			m, _ := it.(map[string]any)
			if m["review"] != "accepted" || (which == "lead" && m["lead"] != true) {
				continue
			}
			if d, ok := m["document"].(string); ok && d != "" {
				out = append(out, d)
			}
		}
	case "order":
		order, _ := input["order"].(map[string]any)
		if d, ok := order["document"].(string); ok && d != "" {
			out = append(out, d)
		}
	}
	return out
}

func hasDocument(input map[string]any, kind string) bool {
	var lists []any
	if f, ok := input["filing"].(map[string]any); ok {
		if items, ok := f["items"].([]any); ok {
			lists = append(lists, items...)
		}
	}
	if docs, ok := input["documents"].([]any); ok {
		lists = append(lists, docs...)
	}
	for _, it := range lists {
		if m, ok := it.(map[string]any); ok && m["kind"] == kind && m["review"] != "rejected" {
			return true
		}
	}
	return false
}

// normalize turns decoded JSON or YAML into CEL-friendly values: whole
// numbers become int64, other numbers are refused (money is a string),
// and maps have string keys.
func normalize(v map[string]any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	n, err := numbers(out)
	if err != nil {
		return nil, err
	}
	return n.(map[string]any), nil
}

func numbers(v any) (any, error) {
	switch x := v.(type) {
	case json.Number:
		i, err := x.Int64()
		if err != nil {
			return nil, fmt.Errorf("%s: numbers must be whole; write money and decimals as text", x)
		}
		return i, nil
	case map[string]any:
		for k, e := range x {
			n, err := numbers(e)
			if err != nil {
				return nil, err
			}
			x[k] = n
		}
		return x, nil
	case []any:
		for i, e := range x {
			n, err := numbers(e)
			if err != nil {
				return nil, err
			}
			x[i] = n
		}
		return x, nil
	}
	return v, nil
}

// caseValue is the case as CEL sees it, with this event's field changes.
func caseValue(c *Case, out *Outcome) map[string]any {
	if c == nil {
		return nil
	}
	fields := map[string]any{}
	for k, v := range c.Fields {
		fields[k] = v
	}
	for k, v := range out.Fields {
		fields[k] = v
	}
	parts := make([]any, 0, len(c.Participants))
	for _, p := range c.Participants {
		parts = append(parts, map[string]any{"id": p.ID, "role": p.Role})
	}
	dls := make([]any, 0, len(c.Deadlines))
	for _, d := range c.Deadlines {
		dls = append(dls, map[string]any{"rule": d.Rule, "due": d.Due.String(), "responsible": d.Responsible, "participant": d.Participant})
	}
	m, _ := normalize(map[string]any{"state": c.State, "revision": c.Revision, "fields": fields, "participants": parts, "deadlines": dls})
	return m
}

func actorValue(a Actor) map[string]any {
	roles := make([]any, len(a.Roles))
	for i, r := range a.Roles {
		roles[i] = r
	}
	return map[string]any{"id": a.ID, "roles": roles}
}

// seen reports the variables an expression read, for explaining a failure.
func seen(expr string, vs map[string]any) map[string]any {
	out := map[string]any{}
	for _, name := range []string{"case", "input", "actor", "today"} {
		if regexp.MustCompile(`\b` + name + `\b`).MatchString(expr) {
			out[name] = vs[name]
		}
	}
	return out
}

var reParticipant = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// addParticipants takes input.participants: [{id, role, name}], people the
// event brings into the case, such as the parties named in a petition.
// Each role must be a participant or appearance role of the definition.
func (v *Version) addParticipants(c *Case, input map[string]any, out *Outcome) *Rejection {
	list, ok := input["participants"].([]any)
	if !ok {
		if _, present := input["participants"]; present {
			return reject("invalid_input", "participants must be a list")
		}
		return nil
	}
	for i, it := range list {
		m, _ := it.(map[string]any)
		id, _ := m["id"].(string)
		role, _ := m["role"].(string)
		name, _ := m["name"].(string)
		r := v.roles[role]
		if !reParticipant.MatchString(id) || r == nil || (r.Kind != "participant" && r.Kind != "appearance") {
			return reject("invalid_input", "participant %d needs an ID and a participant role of this case type", i+1)
		}
		if c != nil && slices.ContainsFunc(c.Participants, func(p Participant) bool { return p.ID == id && p.Role == role }) {
			continue
		}
		out.Participants = append(out.Participants, Participant{ID: id, Role: role, Name: name})
	}
	return nil
}

// withParticipants is the case with the participants an outcome adds, as
// the event's guard and use cases see it. For a creating event it is a new
// case with only those participants.
func withParticipants(c *Case, out *Outcome) *Case {
	if len(out.Participants) == 0 {
		return c
	}
	n := &Case{State: out.To}
	if c != nil {
		cp := *c
		n = &cp
	}
	n.Participants = append(slices.Clone(n.Participants), out.Participants...)
	return n
}

// Next is the case after an accepted outcome, as the simulator and tests
// keep it in memory. The processor keeps the same facts in tables.
func Next(c *Case, id string, o *Outcome) *Case {
	n := &Case{ID: id, Fields: map[string]any{}, Records: map[string]map[string]any{}}
	if c != nil {
		n.ID, n.Participants, n.Deadlines = c.ID, slices.Clone(c.Participants), slices.Clone(c.Deadlines)
		for _, ref := range o.Satisfied {
			n.Deadlines = slices.DeleteFunc(n.Deadlines, func(d OpenDeadline) bool {
				return d.Rule == ref.Rule && (ref.Participant == "" || d.Participant == ref.Participant)
			})
		}
		for k, v := range c.Fields {
			n.Fields[k] = v
		}
		for kind, recs := range c.Records {
			n.Records[kind] = map[string]any{}
			for rid, r := range recs {
				n.Records[kind][rid] = r
			}
		}
	}
	n.State, n.Revision = o.To, o.Revision
	for k, v := range o.Fields {
		n.Fields[k] = v
	}
	n.Participants = append(n.Participants, o.Participants...)
	for _, d := range o.Deadlines {
		n.Deadlines = append(n.Deadlines, OpenDeadline{Rule: d.Rule, Due: d.Due, Responsible: d.Responsible, Participant: d.Participant})
	}
	for _, r := range o.Records {
		if n.Records[r.Kind] == nil {
			n.Records[r.Kind] = map[string]any{}
		}
		n.Records[r.Kind][r.ID] = r.Value
	}
	return n
}
