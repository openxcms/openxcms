// Package criminal holds the records and use cases particular to criminal
// cases (AGENTS.md: practice-specific code lives in internal/domain/<practice>
// and in configuration). A case type definition calls these use cases with
// invoke effects; the engine stays practice-neutral.
//
// The records follow docs/requirements/criminal.md: a count per defendant
// (CR-03, CR-08), the charge as filed and every amendment (CR-04, CR-05),
// pleas per count with their history (CR-10), a disposition per count
// (CR-14), a sentence per convicted count (CR-50, CR-57, CR-64) and the
// arrest each count came from (CR-68).
package criminal

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

const CountKind = "criminal.count"

// Charge is the statute and level a count alleges.
type Charge struct {
	Statute string `json:"statute"`
	Level   string `json:"level"` // felony, misdemeanor or infraction
}

// Change is one entry in a count's history. An amendment changes what the
// prosecutor alleges. A correction fixes a data entry error. Neither erases
// the earlier charge.
type Change struct {
	On     calendar.Date `json:"on"`
	Kind   string        `json:"kind"` // amendment or correction
	From   Charge        `json:"from"`
	To     Charge        `json:"to"`
	Reason string        `json:"reason"`
}

// Plea is one plea entered on a count. Later pleas never replace earlier ones.
type Plea struct {
	On   calendar.Date `json:"on"`
	Plea string        `json:"plea"`
}

// Disposition is the result for one count.
type Disposition struct {
	On     calendar.Date `json:"on"`
	Kind   string        `json:"kind"`
	Reason string        `json:"reason,omitempty"`
}

// Sentence is the sentence imposed on one convicted count.
type Sentence struct {
	On               calendar.Date `json:"on"`
	JailDays         int           `json:"jailDays,omitempty"`
	JailStayed       bool          `json:"jailStayed,omitempty"`
	SuspendedDays    int           `json:"suspendedDays,omitempty"` // the part of JailDays not served now
	ProbationMonths  int           `json:"probationMonths,omitempty"`
	FineMinor        int64         `json:"fineMinor,omitempty"`
	RestitutionMinor int64         `json:"restitutionMinor,omitempty"`
	Currency         string        `json:"currency,omitempty"`
	CreditDays       int           `json:"creditDays,omitempty"`
	ConsecutiveTo    string        `json:"consecutiveTo,omitempty"` // another count's ID; empty means concurrent
}

// Arrest links a count to the arrest it came from, so that the state
// repository can match its disposition. A count with no arrest, such as one
// begun by summons, says why. A correction never replaces the earlier entry.
type Arrest struct {
	On             calendar.Date `json:"on"`
	Kind           string        `json:"kind"` // filed, added or correction
	Number         string        `json:"number,omitempty"`
	Agency         string        `json:"agency,omitempty"`
	Incident       string        `json:"incident,omitempty"`
	NoArrestReason string        `json:"noArrestReason,omitempty"`
	Reason         string        `json:"reason,omitempty"` // why it was corrected
}

// Count is one alleged offense against one defendant.
type Count struct {
	ID          string        `json:"id"`
	Defendant   string        `json:"defendant"`
	Number      int           `json:"number"`
	OffenseDate calendar.Date `json:"offenseDate"`
	Original    Charge        `json:"original"`
	Current     Charge        `json:"current"`
	History     []Change      `json:"history,omitempty"`
	Arrests     []Arrest      `json:"arrests,omitempty"` // the last one is current
	Pleas       []Plea        `json:"pleas,omitempty"`
	Disposition *Disposition  `json:"disposition,omitempty"`
	Sentence    *Sentence     `json:"sentence,omitempty"`
}

// Open reports whether the count still awaits a disposition.
func (c Count) Open() bool { return c.Disposition == nil }

// Convicted reports whether the disposition is a conviction.
func (c Count) Convicted() bool {
	return c.Disposition != nil && slices.Contains(convictions, c.Disposition.Kind)
}

var (
	levels       = []string{"felony", "misdemeanor", "infraction"}
	pleas        = []string{"not_guilty", "guilty", "no_contest"}
	convictions  = []string{"convicted_plea", "convicted_trial", "paid_without_appearance"} // PayCitation alone records the last
	dispositions = []string{"convicted_plea", "convicted_trial", "acquitted", "dismissed", "nolle_prosequi", "deferred_judgment"}
)

// UseCases are this package's use cases.
func UseCases() []engine.UseCase {
	return append(releaseUseCases(), []engine.UseCase{FileCounts{}, AmendCharge{}, RecordPlea{}, RecordDisposition{}, RecordSentence{}, CheckResolved{}, PayCitation{},
		FileCountsV2{}, RecordArrest{}, RecordSentenceV2{}, CheckResolvedV2{},
		ExcludeTime{}, EndExcludedTime{}, VoidExcludedTime{}}...)
}

// Counts returns a case's counts by defendant, then number.
func Counts(c *engine.Case) []Count {
	var out []Count
	if c != nil {
		for _, r := range c.Records[CountKind] {
			if n, ok := r.(Count); ok {
				out = append(out, n)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Defendant != out[j].Defendant {
			return out[i].Defendant < out[j].Defendant
		}
		return out[i].Number < out[j].Number
	})
	return out
}

func countID(defendant string, number int) string {
	return fmt.Sprintf("count-%s-%d", defendant, number)
}

func find(c *engine.Case, defendant string, number int64) (Count, bool) {
	for _, n := range Counts(c) {
		if n.Defendant == defendant && int64(n.Number) == number {
			return n, true
		}
	}
	return Count{}, false
}

func text(in map[string]any, key string) string { s, _ := in[key].(string); return s }
func num(in map[string]any, key string) int64   { n, _ := in[key].(int64); return n }

func reject(format string, args ...any) (engine.UseCaseResult, error) {
	return engine.UseCaseResult{Reject: fmt.Sprintf(format, args...)}, nil
}

func record(n Count) engine.UseCaseResult {
	return engine.UseCaseResult{Records: []engine.Record{{Kind: CountKind, ID: n.ID, Value: n}}}
}

func isDefendant(c *engine.Case, id string) bool {
	return c != nil && slices.ContainsFunc(c.Participants, func(p engine.Participant) bool { return p.ID == id && p.Role == "defendant" })
}

// target finds the count an event names by defendant and count number.
func target(in engine.UseCaseInput) (Count, *engine.UseCaseResult) {
	n, ok := find(in.Case, text(in.Input, "defendant"), num(in.Input, "count"))
	if !ok {
		r := engine.UseCaseResult{Reject: "The case has no such count for that defendant."}
		return n, &r
	}
	return n, nil
}

// FileCounts v1 files the counts of a charging document. Each defendant's
// counts are numbered from 1 without gaps. The charge as filed is kept as
// the original for good.
type FileCounts struct{}

func (FileCounts) Name() string { return "criminal.FileCounts" }
func (FileCounts) Version() int { return 1 }
func (FileCounts) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return fileCounts(in, false)
}

// FileCountsV2 also records the arrest behind each count when the charging
// document gives it. A definition opens a task for the counts without one.
type FileCountsV2 struct{}

func (FileCountsV2) Name() string { return "criminal.FileCounts" }
func (FileCountsV2) Version() int { return 2 }
func (FileCountsV2) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return fileCounts(in, true)
}

func fileCounts(in engine.UseCaseInput, arrests bool) (engine.UseCaseResult, error) {
	list, _ := in.Input["counts"].([]any)
	if len(list) == 0 {
		return reject("A charging document alleges at least one count.")
	}
	next := map[string]int{}
	var out engine.UseCaseResult
	for _, it := range list {
		m, _ := it.(map[string]any)
		d := text(m, "defendant")
		if !isDefendant(in.Case, d) {
			return reject("%q is not a defendant in this case.", d)
		}
		next[d]++
		if num(m, "number") != int64(next[d]) {
			return reject("Counts against %s are numbered 1, 2, 3 in order; found %d where %d belongs.", d, num(m, "number"), next[d])
		}
		off, err := calendar.ParseDate(text(m, "offenseDate"))
		if err != nil || off.After(in.Today) {
			return reject("Count %d of %s needs an offense date no later than today.", next[d], d)
		}
		ch := Charge{Statute: text(m, "statute"), Level: text(m, "level")}
		if ch.Statute == "" || !slices.Contains(levels, ch.Level) {
			return reject("Count %d of %s needs a statute and a level (felony, misdemeanor or infraction).", next[d], d)
		}
		n := Count{ID: countID(d, next[d]), Defendant: d, Number: next[d], OffenseDate: off, Original: ch, Current: ch}
		if a := arrestOf(m); arrests && a != (Arrest{}) {
			if why := a.problem(); why != "" {
				return reject("Count %d of %s: %s", next[d], d, why)
			}
			a.On, a.Kind = in.Today, "filed"
			n.Arrests = []Arrest{a}
		}
		out.Records = append(out.Records, engine.Record{Kind: CountKind, ID: n.ID, Value: n})
	}
	return out, nil
}

func arrestOf(m map[string]any) Arrest {
	get := func(key string) string { return strings.TrimSpace(text(m, key)) }
	return Arrest{Number: get("arrestNumber"), Agency: get("arrestingAgency"), Incident: get("incidentNumber"), NoArrestReason: get("noArrestReason")}
}

func (a Arrest) problem() string {
	if a.NoArrestReason != "" {
		if a.Number != "" || a.Agency != "" {
			return "give the arrest, or the reason there was none, not both."
		}
		return ""
	}
	if a.Number == "" || a.Agency == "" {
		return "an arrest needs its number and the arresting agency, or the reason there was none."
	}
	return ""
}

// RecordArrest v1 records the arrest behind one count, or why there was
// none. It works after the disposition too, because the repository may
// refuse a disposition whose arrest number is wrong. Changing an entry is a
// correction with a reason, and every entry is kept.
type RecordArrest struct{}

func (RecordArrest) Name() string { return "criminal.RecordArrest" }
func (RecordArrest) Version() int { return 1 }
func (RecordArrest) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	n, rej := target(in)
	if rej != nil {
		return *rej, nil
	}
	a := arrestOf(in.Input)
	if why := a.problem(); why != "" {
		return reject("Count %d: %s", n.Number, why)
	}
	kind := "added"
	if len(n.Arrests) > 0 {
		last := n.Arrests[len(n.Arrests)-1]
		last.On, last.Kind, last.Reason = calendar.Date{}, "", ""
		if a == last {
			return reject("The arrest is unchanged.")
		}
		kind, a.Reason = "correction", strings.TrimSpace(text(in.Input, "reason"))
		if a.Reason == "" {
			return reject("Count %d already has an arrest entry. A correction needs a reason.", n.Number)
		}
	}
	a.On, a.Kind = in.Today, kind
	n.Arrests = append(slices.Clone(n.Arrests), a)
	return record(n), nil
}

// AmendCharge v1 changes what one open count alleges. The original stays,
// and the change is recorded with its reason, as an amendment or as a
// correction of a data entry error.
type AmendCharge struct{}

func (AmendCharge) Name() string { return "criminal.AmendCharge" }
func (AmendCharge) Version() int { return 1 }
func (AmendCharge) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	n, rej := target(in)
	if rej != nil {
		return *rej, nil
	}
	if !n.Open() {
		return reject("Count %d already has a disposition.", n.Number)
	}
	kind, reason := text(in.Input, "changeKind"), text(in.Input, "reason")
	if kind != "amendment" && kind != "correction" || reason == "" {
		return reject("A change is an amendment or a correction, with a reason.")
	}
	to := Charge{Statute: text(in.Input, "statute"), Level: text(in.Input, "level")}
	if to.Statute == "" || !slices.Contains(levels, to.Level) {
		return reject("The new charge needs a statute and a level.")
	}
	if to == n.Current {
		return reject("The charge is unchanged.")
	}
	n.History = append(slices.Clone(n.History), Change{On: in.Today, Kind: kind, From: n.Current, To: to, Reason: reason})
	n.Current = to
	return record(n), nil
}

// RecordPlea v1 records a plea on one open count. Every plea is kept.
type RecordPlea struct{}

func (RecordPlea) Name() string { return "criminal.RecordPlea" }
func (RecordPlea) Version() int { return 1 }
func (RecordPlea) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	n, rej := target(in)
	if rej != nil {
		return *rej, nil
	}
	if !n.Open() {
		return reject("Count %d already has a disposition.", n.Number)
	}
	p := text(in.Input, "plea")
	if !slices.Contains(pleas, p) {
		return reject("%q is not a plea.", p)
	}
	on, err := calendar.ParseDate(text(in.Input, "pleaDate"))
	if err != nil || on.After(in.Today) || on.Before(n.OffenseDate) {
		return reject("The plea date falls between the offense date and today.")
	}
	n.Pleas = append(slices.Clone(n.Pleas), Plea{On: on, Plea: p})
	return record(n), nil
}

// RecordDisposition v1 records the result for one count. A conviction on a
// plea needs a plea of guilty or no contest as the latest plea.
type RecordDisposition struct{}

func (RecordDisposition) Name() string { return "criminal.RecordDisposition" }
func (RecordDisposition) Version() int { return 1 }
func (RecordDisposition) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	n, rej := target(in)
	if rej != nil {
		return *rej, nil
	}
	if !n.Open() {
		return reject("Count %d already has a disposition.", n.Number)
	}
	kind := text(in.Input, "disposition")
	if !slices.Contains(dispositions, kind) {
		return reject("%q is not a disposition.", kind)
	}
	if kind == "convicted_plea" {
		if len(n.Pleas) == 0 || n.Pleas[len(n.Pleas)-1].Plea == "not_guilty" {
			return reject("A conviction on a plea needs a plea of guilty or no contest on count %d.", n.Number)
		}
	}
	if (kind == "dismissed" || kind == "nolle_prosequi") && text(in.Input, "reason") == "" {
		return reject("A dismissal needs a reason.")
	}
	order, _ := in.Input["order"].(map[string]any)
	on, err := calendar.ParseDate(text(order, "entryDate"))
	if err != nil || on.After(in.Today) {
		return reject("The order needs its entry date, no later than today.")
	}
	n.Disposition = &Disposition{On: on, Kind: kind, Reason: text(in.Input, "reason")}
	return record(n), nil
}

// RecordSentence v1 records the sentence on one convicted count. A count
// cannot run consecutively to itself or to a count that is not convicted.
type RecordSentence struct{}

func (RecordSentence) Name() string { return "criminal.RecordSentence" }
func (RecordSentence) Version() int { return 1 }
func (RecordSentence) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return recordSentence(in, false)
}

// RecordSentenceV2 checks the arithmetic of a jail term: the days to serve
// and the days suspended add up to the term, and credit is no more than the
// days to serve. A consecutive sentence follows one already imposed, so the
// order of service never runs in a circle.
type RecordSentenceV2 struct{}

func (RecordSentenceV2) Name() string { return "criminal.RecordSentence" }
func (RecordSentenceV2) Version() int { return 2 }
func (RecordSentenceV2) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return recordSentence(in, true)
}

func recordSentence(in engine.UseCaseInput, parts bool) (engine.UseCaseResult, error) {
	n, rej := target(in)
	if rej != nil {
		return *rej, nil
	}
	if !n.Convicted() || n.Sentence != nil {
		return reject("Count %d is not a conviction awaiting sentence.", n.Number)
	}
	s := Sentence{On: in.Today, JailDays: int(num(in.Input, "jailDays")), JailStayed: in.Input["jailStayed"] == true,
		ProbationMonths: int(num(in.Input, "probationMonths")), CreditDays: int(num(in.Input, "creditDays")), ConsecutiveTo: text(in.Input, "consecutiveTo")}
	if s.JailDays < 0 || s.ProbationMonths < 0 || s.CreditDays < 0 || s.CreditDays > s.JailDays && !s.JailStayed {
		return reject("Time served cannot be more than the jail term, and no term is negative.")
	}
	if parts {
		serve := int(num(in.Input, "executedDays"))
		s.SuspendedDays = int(num(in.Input, "suspendedDays"))
		if serve < 0 || s.SuspendedDays < 0 || serve+s.SuspendedDays != s.JailDays {
			return reject("%d days to serve and %d suspended do not add up to a jail term of %d days.", serve, s.SuspendedDays, s.JailDays)
		}
		if s.CreditDays > serve {
			return reject("Credit of %d days is more than the %d days to serve.", s.CreditDays, serve)
		}
		s.JailStayed = s.JailDays > 0 && serve == 0
	} else if s.JailStayed {
		s.SuspendedDays = s.JailDays
	}
	for k, dst := range map[string]*int64{"fine": &s.FineMinor, "restitution": &s.RestitutionMinor} {
		if v, ok := in.Input[k].(string); ok {
			m, err := engine.ParseMoney(v)
			if err != nil || m.Minor < 0 || s.Currency != "" && s.Currency != m.Currency {
				return reject("The %s is an amount like \"250.00 USD\" in one currency.", k)
			}
			*dst, s.Currency = m.Minor, m.Currency
		}
	}
	if s.JailDays == 0 && s.ProbationMonths == 0 && s.FineMinor == 0 && s.RestitutionMinor == 0 {
		return reject("A sentence imposes something.")
	}
	if s.ConsecutiveTo != "" {
		var found bool
		for _, c := range Counts(in.Case) {
			if c.ID == s.ConsecutiveTo && c.ID != n.ID && c.Defendant == n.Defendant && c.Convicted() && (!parts || c.Sentence != nil) {
				found = true
			}
		}
		if !found {
			if parts {
				return reject("%q is not another count of this defendant with a sentence to follow.", s.ConsecutiveTo)
			}
			return reject("%q is not another convicted count of this defendant.", s.ConsecutiveTo)
		}
	}
	n.Sentence = &s
	return record(n), nil
}

// CheckResolved v1 refuses to close a case while any count lacks a
// disposition or any conviction lacks a sentence.
type CheckResolved struct{}

func (CheckResolved) Name() string { return "criminal.CheckResolved" }
func (CheckResolved) Version() int { return 1 }
func (CheckResolved) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	counts := Counts(in.Case)
	if len(counts) == 0 {
		return reject("The case has no counts.")
	}
	for _, n := range counts {
		switch {
		case n.Open():
			return reject("Count %d against %s has no disposition.", n.Number, n.Defendant)
		case n.Convicted() && n.Sentence == nil:
			return reject("Count %d against %s is a conviction with no sentence.", n.Number, n.Defendant)
		}
	}
	return engine.UseCaseResult{}, nil
}

// Unresolved lists everything the counts still need before the case can
// close, by defendant and count.
func Unresolved(c *engine.Case) []string {
	counts := Counts(c)
	if len(counts) == 0 {
		return []string{"the case has no counts"}
	}
	var out []string
	add := func(n Count, what string) {
		out = append(out, fmt.Sprintf("count %d against %s %s", n.Number, n.Defendant, what))
	}
	for _, n := range counts {
		switch {
		case n.Open():
			add(n, "has no disposition")
		case n.Convicted() && n.Sentence == nil:
			add(n, "is a conviction with no sentence")
		}
		if len(n.Arrests) == 0 {
			add(n, "has no arrest number and no reason why there is none")
		}
	}
	return out
}

// CheckResolvedV2 refuses to close a case and names every open item at once,
// including a count the state repository could not match to an arrest.
type CheckResolvedV2 struct{}

func (CheckResolvedV2) Name() string { return "criminal.CheckResolved" }
func (CheckResolvedV2) Version() int { return 2 }
func (CheckResolvedV2) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	if open := Unresolved(in.Case); len(open) > 0 {
		return reject("The case cannot close: %s.", strings.Join(open, "; "))
	}
	return engine.UseCaseResult{}, nil
}

// PayCitation v1 closes an infraction count when the defendant pays the fine
// without appearing. Payment is a conviction the court reports, and the fine
// is its sentence. Only an infraction can be paid this way (TR-06).
type PayCitation struct{}

func (PayCitation) Name() string { return "criminal.PayCitation" }
func (PayCitation) Version() int { return 1 }
func (PayCitation) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	n, rej := target(in)
	if rej != nil {
		return *rej, nil
	}
	if !n.Open() || n.Current.Level != "infraction" {
		return reject("Only an open infraction can be paid without appearing.")
	}
	m, err := engine.ParseMoney(text(in.Input, "fine"))
	if err != nil || m.Minor <= 0 {
		return reject("The fine is an amount above zero like \"150.00 USD\".")
	}
	n.Disposition = &Disposition{On: in.Today, Kind: "paid_without_appearance"}
	n.Sentence = &Sentence{On: in.Today, FineMinor: m.Minor, Currency: m.Currency}
	return record(n), nil
}
