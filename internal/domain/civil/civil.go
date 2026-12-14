// Package civil holds the records and use cases particular to civil cases
// (AGENTS.md: practice-specific code lives in internal/domain/<practice>
// and in configuration). A case type definition calls these use cases with
// invoke effects; the engine stays practice-neutral.
//
// The records follow docs/requirements/civil.md: service and response per
// defendant (CV-02..CV-04), a money judgment with several debtors and the
// liability of each (CV-30), payments and satisfaction (CV-32, CV-34),
// discharge of one debtor (CV-35), and writs (CV-33).
package civil

import (
	"fmt"
	"slices"
	"sort"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

const (
	ServiceKind  = "civil.service"
	JudgmentKind = "civil.judgment"
	WritKind     = "civil.writ"
)

// Service is one defendant's service and response. Each defendant has their
// own, so one defendant's answer leaves another's deadline untouched.
type Service struct {
	ID               string        `json:"id"`
	Defendant        string        `json:"defendant"` // participant ID
	ServedOn         calendar.Date `json:"servedOn,omitzero"`
	Method           string        `json:"method,omitempty"`
	AnsweredOn       calendar.Date `json:"answeredOn,omitzero"`
	DefaultRequested bool          `json:"defaultRequested,omitempty"`
	DefaultEnteredOn calendar.Date `json:"defaultEnteredOn,omitzero"`
}

func (s Service) Served() bool   { return !s.ServedOn.IsZero() }
func (s Service) Answered() bool { return !s.AnsweredOn.IsZero() }
func (s Service) Defaulted() bool {
	return !s.DefaultEnteredOn.IsZero()
}

// Debtor is one party's liability under a judgment.
type Debtor struct {
	Participant  string        `json:"participant"`
	Liability    string        `json:"liability"` // joint_and_several or several
	Share        int64         `json:"share,omitempty"`
	DischargedOn calendar.Date `json:"dischargedOn,omitzero"`
	WrittenOff   int64         `json:"writtenOff,omitempty"` // a several share released by discharge
}

// Payment is money applied to a judgment.
type Payment struct {
	ID    string        `json:"id"`
	On    calendar.Date `json:"on"`
	Minor int64         `json:"minor"`
	By    string        `json:"by,omitempty"` // a debtor, when known
}

// Judgment is a money judgment for one creditor against one or more debtors.
// Satisfying or discharging never deletes anything.
type Judgment struct {
	ID        string        `json:"id"`
	Kind      string        `json:"kind"` // default, summary, trial, stipulated, arbitration
	Creditor  string        `json:"creditor"`
	EnteredOn calendar.Date `json:"enteredOn"`
	Document  string        `json:"document,omitempty"`
	Currency  string        `json:"currency"`
	Principal int64         `json:"principal"`
	Costs     int64         `json:"costs"`
	Interest  int64         `json:"interest"`
	Debtors   []Debtor      `json:"debtors"`
	Payments  []Payment     `json:"payments,omitempty"`
}

// Total is everything the judgment awards.
func (j Judgment) Total() int64 { return j.Principal + j.Costs + j.Interest }

// Paid is the sum of payments.
func (j Judgment) Paid() int64 {
	var n int64
	for _, p := range j.Payments {
		n += p.Minor
	}
	return n
}

// Balance is what is still owed.
func (j Judgment) Balance() int64 {
	n := j.Total() - j.Paid()
	for _, d := range j.Debtors {
		n -= d.WrittenOff
	}
	return max(n, 0)
}

// Satisfied reports whether nothing is owed.
func (j Judgment) Satisfied() bool { return j.Balance() == 0 }

// Debtor returns the named debtor.
func (j Judgment) Debtor(id string) (Debtor, bool) {
	for _, d := range j.Debtors {
		if d.Participant == id {
			return d, true
		}
	}
	return Debtor{}, false
}

// Writ is a writ of execution or garnishment against one debtor.
type Writ struct {
	ID         string        `json:"id"`
	Judgment   string        `json:"judgment"`
	Kind       string        `json:"kind"` // execution or garnishment
	Against    string        `json:"against"`
	IssuedOn   calendar.Date `json:"issuedOn"`
	ReturnedOn calendar.Date `json:"returnedOn,omitzero"`
	Collected  int64         `json:"collected,omitempty"`
}

// UseCases are this package's use cases.
func UseCases() []engine.UseCase {
	return []engine.UseCase{RecordService{}, RecordServiceAfterAnswer{}, RecordAnswer{}, RequestDefault{}, EnterDefault{},
		EnterJudgment{}, RecordPayment{}, DischargeDebtor{}, IssueWrit{}, RecordWritReturn{}, CheckJudgmentsSatisfied{}}
}

// Services returns a case's service records, by defendant.
func Services(c *engine.Case) map[string]Service {
	out := map[string]Service{}
	if c != nil {
		for _, r := range c.Records[ServiceKind] {
			if s, ok := r.(Service); ok {
				out[s.Defendant] = s
			}
		}
	}
	return out
}

// Judgments returns a case's judgments, oldest first.
func Judgments(c *engine.Case) []Judgment {
	var out []Judgment
	if c != nil {
		for _, r := range c.Records[JudgmentKind] {
			if j, ok := r.(Judgment); ok {
				out = append(out, j)
			}
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}

// Writs returns a case's writs, oldest first.
func Writs(c *engine.Case) []Writ {
	var out []Writ
	if c != nil {
		for _, r := range c.Records[WritKind] {
			if w, ok := r.(Writ); ok {
				out = append(out, w)
			}
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}

func hasParticipant(c *engine.Case, id string, roles ...string) bool {
	return c != nil && slices.ContainsFunc(c.Participants, func(p engine.Participant) bool {
		return p.ID == id && (len(roles) == 0 || slices.Contains(roles, p.Role))
	})
}

func text(in map[string]any, key string) string { s, _ := in[key].(string); return s }

func dateOf(in map[string]any, key string) (calendar.Date, error) {
	return calendar.ParseDate(text(in, key))
}

func reject(format string, args ...any) (engine.UseCaseResult, error) {
	return engine.UseCaseResult{Reject: fmt.Sprintf(format, args...)}, nil
}

func record(kind, id string, v any) engine.UseCaseResult {
	return engine.UseCaseResult{Records: []engine.Record{{Kind: kind, ID: id, Value: v}}}
}

func serviceID(defendant string) string { return "service-" + defendant }

// defendantOf checks that the input names a defendant of the case.
func defendantOf(in engine.UseCaseInput) (string, *engine.UseCaseResult) {
	id := text(in.Input, "defendant")
	if !hasParticipant(in.Case, id, "defendant") {
		r := engine.UseCaseResult{Reject: fmt.Sprintf("%q is not a defendant in this case.", id)}
		return "", &r
	}
	return id, nil
}

// RecordService v1 records proof of service on one defendant, who has not
// yet answered. The definition starts that defendant's response deadline.
type RecordService struct{}

func (RecordService) Name() string { return "civil.RecordService" }
func (RecordService) Version() int { return 1 }
func (RecordService) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return recordService(in, false)
}

// RecordServiceAfterAnswer v1 records proof of service on a defendant who
// answered first. No response is due, so no clock starts.
type RecordServiceAfterAnswer struct{}

func (RecordServiceAfterAnswer) Name() string { return "civil.RecordServiceAfterAnswer" }
func (RecordServiceAfterAnswer) Version() int { return 1 }
func (RecordServiceAfterAnswer) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return recordService(in, true)
}

func recordService(in engine.UseCaseInput, afterAnswer bool) (engine.UseCaseResult, error) {
	id, rej := defendantOf(in)
	if rej != nil {
		return *rej, nil
	}
	on, err := dateOf(in.Input, "serviceDate")
	if err != nil || on.After(in.Today) {
		return reject("The service date must be a date no later than today.")
	}
	s := Services(in.Case)[id]
	if s.Served() {
		return reject("%s has already been served.", id)
	}
	if afterAnswer != s.Answered() {
		if afterAnswer {
			return reject("%s has not answered; file the proof of service so a response deadline starts.", id)
		}
		return reject("%s has already answered; use the proof filed after an answer.", id)
	}
	s.ID, s.Defendant, s.ServedOn, s.Method = serviceID(id), id, on, text(in.Input, "method")
	return record(ServiceKind, s.ID, s), nil
}

// RecordAnswer v1 records one defendant's answer. A pending request for
// default against that defendant ends; other defendants are unaffected.
type RecordAnswer struct{}

func (RecordAnswer) Name() string { return "civil.RecordAnswer" }
func (RecordAnswer) Version() int { return 1 }
func (RecordAnswer) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	id, rej := defendantOf(in)
	if rej != nil {
		return *rej, nil
	}
	s := Services(in.Case)[id]
	if s.Answered() {
		return reject("%s has already answered.", id)
	}
	if s.Defaulted() {
		return reject("A default is entered against %s; ask the court to set it aside.", id)
	}
	s.ID, s.Defendant, s.AnsweredOn, s.DefaultRequested = serviceID(id), id, in.Today, false
	return record(ServiceKind, s.ID, s), nil
}

// RequestDefault v1 checks one defendant's service and silence and records
// the request. The response deadline itself is checked by the definition.
// A military status affidavit is required (CV-04).
type RequestDefault struct{}

func (RequestDefault) Name() string { return "civil.RequestDefault" }
func (RequestDefault) Version() int { return 1 }
func (RequestDefault) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	id, rej := defendantOf(in)
	if rej != nil {
		return *rej, nil
	}
	s := Services(in.Case)[id]
	switch {
	case !s.Served():
		return reject("%s has not been served.", id)
	case s.Answered():
		return reject("%s has answered.", id)
	case s.Defaulted() || s.DefaultRequested:
		return reject("A default is already requested or entered against %s.", id)
	}
	if text(in.Input, "militaryStatus") == "" {
		return reject("A military status declaration for %s is required before a default.", id)
	}
	s.DefaultRequested = true
	return record(ServiceKind, s.ID, s), nil
}

// EnterDefault v1 enters the default the clerk reviewed.
type EnterDefault struct{}

func (EnterDefault) Name() string { return "civil.EnterDefault" }
func (EnterDefault) Version() int { return 1 }
func (EnterDefault) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	id, rej := defendantOf(in)
	if rej != nil {
		return *rej, nil
	}
	s := Services(in.Case)[id]
	if !s.DefaultRequested {
		return reject("No default is requested against %s.", id)
	}
	s.DefaultRequested, s.DefaultEnteredOn = false, in.Today
	return record(ServiceKind, s.ID, s), nil
}

func money(in map[string]any, key string) (int64, string, error) {
	s, ok := in[key].(string)
	if !ok {
		return 0, "", nil
	}
	m, err := engine.ParseMoney(s)
	if err != nil || m.Minor < 0 {
		return 0, "", fmt.Errorf("%s: write an amount like \"125.00 USD\"", key)
	}
	return m.Minor, m.Currency, nil
}

// EnterJudgment v1 enters a money judgment. A default judgment may name only
// defendants against whom a default is entered. Several debtors each carry
// their own liability; shares of several debtors must add up to the total.
type EnterJudgment struct{}

func (EnterJudgment) Name() string { return "civil.EnterJudgment" }
func (EnterJudgment) Version() int { return 1 }
func (EnterJudgment) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	j, _ := in.Input["judgment"].(map[string]any)
	order, _ := in.Input["order"].(map[string]any)
	on, err := calendar.ParseDate(text(order, "entryDate"))
	if err != nil || on.After(in.Today) {
		return reject("The order needs its entry date, no later than today.")
	}
	kind := text(j, "kind")
	if !slices.Contains([]string{"default", "summary", "trial", "stipulated", "arbitration"}, kind) {
		return reject("%q is not a kind of judgment.", kind)
	}
	creditor := text(j, "creditor")
	if !hasParticipant(in.Case, creditor, "plaintiff") {
		return reject("%q is not a plaintiff in this case.", creditor)
	}
	var amounts [3]int64
	currency := ""
	for i, k := range []string{"principal", "costs", "interest"} {
		n, cur, err := money(j, k)
		if err != nil {
			return reject("%v", err)
		}
		if cur != "" {
			if currency != "" && currency != cur {
				return reject("A judgment is in one currency.")
			}
			currency = cur
		}
		amounts[i] = n
	}
	if currency == "" || amounts[0] <= 0 {
		return reject("A money judgment needs a principal amount above zero.")
	}
	listed, _ := j["debtors"].([]any)
	if len(listed) == 0 {
		return reject("A judgment needs at least one debtor.")
	}
	judgment := Judgment{ID: fmt.Sprintf("judgment-%d", len(Judgments(in.Case))+1), Kind: kind, Creditor: creditor, EnteredOn: on,
		Document: text(order, "document"), Currency: currency, Principal: amounts[0], Costs: amounts[1], Interest: amounts[2]}
	total := judgment.Total()
	var several int64
	svc := Services(in.Case)
	seen := map[string]bool{}
	for _, it := range listed {
		m, _ := it.(map[string]any)
		id, liability := text(m, "participant"), text(m, "liability")
		if !hasParticipant(in.Case, id, "defendant") || seen[id] {
			return reject("%q is not a defendant named once.", id)
		}
		seen[id] = true
		if kind == "default" && !svc[id].Defaulted() {
			return reject("A default is not entered against %s, so a default judgment cannot name them.", id)
		}
		d := Debtor{Participant: id, Liability: liability}
		switch liability {
		case "joint_and_several":
		case "several":
			share, cur, err := money(m, "share")
			if err != nil || share <= 0 || cur != currency {
				return reject("%s is liable severally and needs a share in %s.", id, currency)
			}
			d.Share = share
			several += share
		default:
			return reject("%s needs a liability: joint_and_several or several.", id)
		}
		judgment.Debtors = append(judgment.Debtors, d)
	}
	if several > 0 && several != total {
		return reject("The debtors' several shares add up to %d, not the judgment's %d.", several, total)
	}
	return record(JudgmentKind, judgment.ID, judgment), nil
}

func judgmentOf(in engine.UseCaseInput) (Judgment, bool) {
	id := text(in.Input, "judgment")
	for _, j := range Judgments(in.Case) {
		if j.ID == id {
			return j, true
		}
	}
	return Judgment{}, false
}

// RecordPayment v1 applies a payment to a judgment, no more than is owed.
// Paying the last dollar satisfies the judgment.
type RecordPayment struct{}

func (RecordPayment) Name() string { return "civil.RecordPayment" }
func (RecordPayment) Version() int { return 1 }
func (RecordPayment) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	j, ok := judgmentOf(in)
	if !ok {
		return reject("The case has no judgment %q.", text(in.Input, "judgment"))
	}
	amount, cur, err := money(in.Input, "amount")
	if err != nil || amount <= 0 || cur != j.Currency {
		return reject("A payment is an amount above zero in %s.", j.Currency)
	}
	on, err := dateOf(in.Input, "paidOn")
	if err != nil || on.After(in.Today) || on.Before(j.EnteredOn) {
		return reject("The payment date must fall between the judgment's entry and today.")
	}
	if amount > j.Balance() {
		return reject("The payment of %d exceeds the balance of %d.", amount, j.Balance())
	}
	by := text(in.Input, "by")
	if by != "" {
		if d, ok := j.Debtor(by); !ok || !d.DischargedOn.IsZero() {
			return reject("%q is not a debtor still liable on this judgment.", by)
		}
	}
	j.Payments = append(slices.Clone(j.Payments), Payment{ID: fmt.Sprintf("payment-%d", len(j.Payments)+1), On: on, Minor: amount, By: by})
	return record(JudgmentKind, j.ID, j), nil
}

// DischargeDebtor v1 discharges one debtor, such as after a bankruptcy,
// without affecting the others. A several share not yet paid is released.
type DischargeDebtor struct{}

func (DischargeDebtor) Name() string { return "civil.DischargeDebtor" }
func (DischargeDebtor) Version() int { return 1 }
func (DischargeDebtor) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	j, ok := judgmentOf(in)
	if !ok {
		return reject("The case has no judgment %q.", text(in.Input, "judgment"))
	}
	who := text(in.Input, "debtor")
	i := slices.IndexFunc(j.Debtors, func(d Debtor) bool { return d.Participant == who })
	if i < 0 || !j.Debtors[i].DischargedOn.IsZero() {
		return reject("%q is not a debtor still liable on this judgment.", who)
	}
	j.Debtors = slices.Clone(j.Debtors)
	d := &j.Debtors[i]
	d.DischargedOn = in.Today
	if d.Liability == "several" {
		var paid int64
		for _, p := range j.Payments {
			if p.By == who {
				paid += p.Minor
			}
		}
		d.WrittenOff = max(d.Share-paid, 0)
	}
	return record(JudgmentKind, j.ID, j), nil
}

// IssueWrit v1 issues a writ of execution or garnishment against a debtor
// still liable on an unsatisfied judgment.
type IssueWrit struct{}

func (IssueWrit) Name() string { return "civil.IssueWrit" }
func (IssueWrit) Version() int { return 1 }
func (IssueWrit) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	j, ok := judgmentOf(in)
	if !ok {
		return reject("The case has no judgment %q.", text(in.Input, "judgment"))
	}
	kind, against := text(in.Input, "writKind"), text(in.Input, "against")
	if kind != "execution" && kind != "garnishment" {
		return reject("A writ is a writ of execution or garnishment.")
	}
	if d, ok := j.Debtor(against); !ok || !d.DischargedOn.IsZero() {
		return reject("%q is not a debtor still liable on this judgment.", against)
	}
	if j.Satisfied() {
		return reject("The judgment is satisfied.")
	}
	w := Writ{ID: fmt.Sprintf("writ-%d", len(Writs(in.Case))+1), Judgment: j.ID, Kind: kind, Against: against, IssuedOn: in.Today}
	return record(WritKind, w.ID, w), nil
}

// RecordWritReturn v1 records the sheriff's return and the amount collected.
// Money collected is applied to the judgment as a payment.
type RecordWritReturn struct{}

func (RecordWritReturn) Name() string { return "civil.RecordWritReturn" }
func (RecordWritReturn) Version() int { return 1 }
func (RecordWritReturn) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	var w Writ
	id := text(in.Input, "writ")
	for _, x := range Writs(in.Case) {
		if x.ID == id {
			w = x
		}
	}
	if w.ID == "" || !w.ReturnedOn.IsZero() {
		return reject("%q is not an outstanding writ.", id)
	}
	j, _ := judgmentOf(engine.UseCaseInput{Case: in.Case, Input: map[string]any{"judgment": w.Judgment}})
	amount, cur, err := money(in.Input, "collected")
	if err != nil || (amount > 0 && cur != j.Currency) {
		return reject("The amount collected is in %s.", j.Currency)
	}
	if amount > j.Balance() {
		return reject("The amount collected exceeds the balance of %d.", j.Balance())
	}
	w.ReturnedOn, w.Collected = in.Today, amount
	res := record(WritKind, w.ID, w)
	if amount > 0 {
		j.Payments = append(slices.Clone(j.Payments), Payment{ID: fmt.Sprintf("payment-%d", len(j.Payments)+1), On: in.Today, Minor: amount, By: w.Against})
		res.Records = append(res.Records, engine.Record{Kind: JudgmentKind, ID: j.ID, Value: j})
	}
	return res, nil
}

// CheckJudgmentsSatisfied v1 refuses to close a case with money still owed.
type CheckJudgmentsSatisfied struct{}

func (CheckJudgmentsSatisfied) Name() string { return "civil.CheckJudgmentsSatisfied" }
func (CheckJudgmentsSatisfied) Version() int { return 1 }
func (CheckJudgmentsSatisfied) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	for _, j := range Judgments(in.Case) {
		if !j.Satisfied() {
			return reject("%s still has a balance of %d %s.", j.ID, j.Balance(), j.Currency)
		}
	}
	for _, w := range Writs(in.Case) {
		if w.ReturnedOn.IsZero() {
			return reject("%s has not been returned.", w.ID)
		}
	}
	return engine.UseCaseResult{}, nil
}
