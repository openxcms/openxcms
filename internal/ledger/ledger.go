// Package ledger keeps the court's money (docs/financial.md, ADR 0031): a
// double-entry ledger in integer minor units with an ISO 4217 currency
// code. Every movement is a balanced transaction with its authority;
// nothing is edited or deleted, and a correction is a reversal. Balances
// are computed from the entries. Fees come from a versioned fee schedule
// in configuration. Card numbers never reach it: a card payment carries
// the processor's token, last four digits, and transaction ID only.
//
// The types and checks here have no database access; store.go posts
// transactions inside the command processor's transaction.
package ledger

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
)

// Accounts of the court's chart (migration 0019).
const (
	Receivable = "receivable"       // what payers owe, per obligation
	Cash       = "cash.undeposited" // payments received
	Unapplied  = "unapplied"        // received, not yet applied, per payment
	Revenue    = "revenue.fees"     // fees earned
	Waived     = "waived.fees"      // fees waived by order (contra revenue)
)

var accounts = map[string]bool{Receivable: true, Cash: true, Unapplied: true, Revenue: true, Waived: true}

// Money is an amount in minor units of a currency.
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

var reCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// minorDigits is how many minor-unit digits a currency has. The pilot
// uses USD; others are added with the courts that need them.
var minorDigits = map[string]int{"USD": 2}

var reAmount = regexp.MustCompile(`^\$?(\d{1,3}(?:,\d{3})*|\d+)(?:\.(\d+))?$`)

// ParseAmount reads an amount such as "435.00", "$1,250", or "90" in a
// currency's major units, exactly, with no floating point. It refuses
// zero, negative amounts, more fraction digits than the currency has, and
// amounts above one billion major units.
func ParseAmount(s, currency string) (Money, error) {
	digits, ok := minorDigits[currency]
	if !ok {
		return Money{}, fmt.Errorf("currency %q is not supported", currency)
	}
	m := reAmount.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Money{}, fmt.Errorf("%q is not an amount", s)
	}
	whole := strings.ReplaceAll(m[1], ",", "")
	frac := m[2]
	if len(frac) > digits {
		return Money{}, fmt.Errorf("%q has more than %d decimal places", s, digits)
	}
	frac += strings.Repeat("0", digits-len(frac))
	if len(whole) > 10 {
		return Money{}, fmt.Errorf("%q is too large", s)
	}
	v, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil || v <= 0 || v > 1_000_000_000*pow10(digits) {
		return Money{}, fmt.Errorf("%q is not a positive amount", s)
	}
	return Money{Amount: v, Currency: currency}, nil
}

func pow10(n int) int64 {
	v := int64(1)
	for ; n > 0; n-- {
		v *= 10
	}
	return v
}

// String formats money in major units with its code, such as "435.00 USD".
func (m Money) String() string {
	d := minorDigits[m.Currency]
	sign := ""
	a := m.Amount
	if a < 0 {
		sign, a = "-", -a
	}
	if d == 0 {
		return fmt.Sprintf("%s%d %s", sign, a, m.Currency)
	}
	p := pow10(d)
	return fmt.Sprintf("%s%d.%0*d %s", sign, a/p, d, a%p, m.Currency)
}

// Line is one entry of a transaction: a debit (positive) or credit
// (negative) to an account, for an obligation or a payment.
type Line struct {
	Account    string `json:"account"`
	Obligation string `json:"obligation,omitempty"`
	Payment    string `json:"payment,omitempty"`
	Amount     int64  `json:"amount"`
	Currency   string `json:"currency"`
}

// Kinds of transaction.
const (
	KindAssessment = "assessment"
	KindWaiver     = "waiver"
	KindPayment    = "payment"
	KindAllocation = "allocation"
	KindReversal   = "reversal"
)

// Transaction is one balanced movement of money.
type Transaction struct {
	ID            string
	Kind          string
	CaseID        string
	Obligation    string // the obligation it concerns, if one
	Payment       string // the payment it concerns, if one
	Authority     string // fee schedule entry, waiver order, receipt
	OrderDocument string // a waiver's order (document version)
	Reverses      string // the transaction a reversal negates
	Memo          string
	PostedOn      calendar.Date
	Lines         []Line
}

// ErrUnbalanced: a transaction's lines do not sum to zero in a currency.
var ErrUnbalanced = errors.New("ledger: the transaction does not balance")

// Check verifies a transaction: known kind and accounts, nonzero lines in
// valid currencies, receivables tied to an obligation and unapplied money
// to a payment, an authority, and a zero sum in each currency.
func (t Transaction) Check() error {
	switch t.Kind {
	case KindAssessment, KindWaiver, KindPayment, KindAllocation:
		if t.Reverses != "" {
			return errors.New("ledger: only a reversal reverses")
		}
	case KindReversal:
		if t.Reverses == "" {
			return errors.New("ledger: a reversal names the transaction it reverses")
		}
	default:
		return fmt.Errorf("ledger: kind %q", t.Kind)
	}
	if t.Kind == KindWaiver && t.OrderDocument == "" {
		return errors.New("ledger: a waiver references its order")
	}
	if strings.TrimSpace(t.Authority) == "" {
		return errors.New("ledger: every transaction has an authority")
	}
	if len(t.Lines) < 2 {
		return ErrUnbalanced
	}
	sums := map[string]int64{}
	for _, l := range t.Lines {
		if !accounts[l.Account] {
			return fmt.Errorf("ledger: account %q", l.Account)
		}
		if l.Amount == 0 || !reCurrency.MatchString(l.Currency) {
			return errors.New("ledger: a line needs a nonzero amount and a currency")
		}
		if l.Account == Receivable && l.Obligation == "" || l.Account == Unapplied && l.Payment == "" {
			return fmt.Errorf("ledger: a %s line names what it is for", l.Account)
		}
		sums[l.Currency] += l.Amount
	}
	for _, s := range sums {
		if s != 0 {
			return ErrUnbalanced
		}
	}
	return nil
}

// Assess books a fee owed: debit the obligation's receivable, credit revenue.
func Assess(obligation string, m Money) []Line {
	return []Line{
		{Account: Receivable, Obligation: obligation, Amount: m.Amount, Currency: m.Currency},
		{Account: Revenue, Amount: -m.Amount, Currency: m.Currency},
	}
}

// Waive reduces what is owed by order: debit waived fees, credit the receivable.
func Waive(obligation string, m Money) []Line {
	return []Line{
		{Account: Waived, Amount: m.Amount, Currency: m.Currency},
		{Account: Receivable, Obligation: obligation, Amount: -m.Amount, Currency: m.Currency},
	}
}

// Receive books a payment as received and not yet applied.
func Receive(payment string, m Money) []Line {
	return []Line{
		{Account: Cash, Amount: m.Amount, Currency: m.Currency},
		{Account: Unapplied, Payment: payment, Amount: -m.Amount, Currency: m.Currency},
	}
}

// Allocate applies part of a payment to an obligation.
func Allocate(payment, obligation string, m Money) []Line {
	return []Line{
		{Account: Unapplied, Payment: payment, Amount: m.Amount, Currency: m.Currency},
		{Account: Receivable, Obligation: obligation, Amount: -m.Amount, Currency: m.Currency},
	}
}

// Negate returns the lines that reverse lines.
func Negate(lines []Line) []Line {
	out := make([]Line, len(lines))
	for i, l := range lines {
		l.Amount = -l.Amount
		out[i] = l
	}
	return out
}

// ---------------------------------------------------------------- fee schedule

// Schedule is the court's fee schedule (configuration, ADR 0010): what
// each fee costs, from when, and on what authority.
type Schedule struct {
	FeeSchedule int    `yaml:"feeSchedule"`
	Court       string `yaml:"court"`
	Currency    string `yaml:"currency"`
	Fees        []Fee  `yaml:"fees"`
}

// Fee is one entry of the schedule, in force over a date range.
type Fee struct {
	Code        string   `yaml:"code"`
	Description string   `yaml:"description"`
	Amount      string   `yaml:"amount"`
	Authority   string   `yaml:"authority"`
	From        string   `yaml:"from"`
	To          string   `yaml:"to,omitempty"` // exclusive; empty means open-ended
	Packets     []string `yaml:"packets,omitempty"`
	// Payer: the filer of the packet, named by a shared answer key, and
	// the participant key they hold on the case, when they are one.
	PayerName string `yaml:"payerName,omitempty"`
	PayerKey  string `yaml:"payerKey,omitempty"`

	money    Money
	from, to calendar.Date
}

// Money is the fee's amount.
func (f *Fee) Money() Money { return f.money }

var reFee = regexp.MustCompile(`^[A-Z][A-Z0-9_-]{0,63}$`)

// LoadSchedule reads and checks a fee schedule file.
func LoadSchedule(path string) (*Schedule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseSchedule(data, filepath.Base(path))
}

// ParseSchedule parses and checks a fee schedule.
func ParseSchedule(data []byte, name string) (*Schedule, error) {
	var s Schedule
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if s.FeeSchedule != 1 {
		return nil, fmt.Errorf("%s: feeSchedule must be 1", name)
	}
	if _, ok := minorDigits[s.Currency]; !ok {
		return nil, fmt.Errorf("%s: currency %q is not supported", name, s.Currency)
	}
	var err error
	for i := range s.Fees {
		f := &s.Fees[i]
		where := fmt.Sprintf("%s: fee %d (%s)", name, i+1, f.Code)
		if !reFee.MatchString(f.Code) || strings.TrimSpace(f.Description) == "" || strings.TrimSpace(f.Authority) == "" {
			return nil, fmt.Errorf("%s: a fee needs a code, a description, and an authority", where)
		}
		if f.money, err = ParseAmount(f.Amount, s.Currency); err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		if f.from, err = calendar.ParseDate(f.From); err != nil {
			return nil, fmt.Errorf("%s: from: %w", where, err)
		}
		if f.To != "" {
			if f.to, err = calendar.ParseDate(f.To); err != nil || !f.from.Before(f.to) {
				return nil, fmt.Errorf("%s: to must be a date after from", where)
			}
		}
	}
	// Two entries for one code may not be in force on the same day.
	byCode := map[string][]*Fee{}
	for i := range s.Fees {
		byCode[s.Fees[i].Code] = append(byCode[s.Fees[i].Code], &s.Fees[i])
	}
	for code, fs := range byCode {
		sort.Slice(fs, func(i, j int) bool { return fs[i].from.Before(fs[j].from) })
		for i := 1; i < len(fs); i++ {
			if fs[i-1].to.IsZero() || fs[i].from.Before(fs[i-1].to) {
				return nil, fmt.Errorf("%s: fee %s has overlapping entries", name, code)
			}
		}
	}
	return &s, nil
}

// Lookup returns the entry for a fee code in force on a day.
func (s *Schedule) Lookup(code string, on calendar.Date) (*Fee, bool) {
	for i := range s.Fees {
		f := &s.Fees[i]
		if f.Code == code && f.inForce(on) {
			return f, true
		}
	}
	return nil, false
}

// ForPacket returns the fees a packet's filing incurs on a day.
func (s *Schedule) ForPacket(packet string, on calendar.Date) []*Fee {
	var out []*Fee
	for i := range s.Fees {
		f := &s.Fees[i]
		if f.inForce(on) {
			for _, p := range f.Packets {
				if p == packet {
					out = append(out, f)
				}
			}
		}
	}
	return out
}

func (f *Fee) inForce(on calendar.Date) bool {
	return !on.Before(f.from) && (f.to.IsZero() || on.Before(f.to))
}
