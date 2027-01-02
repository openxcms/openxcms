// Package standing keeps the orders and releases that stand on a case until
// they end: a warrant, a bond, a protection order, an estate's letters.
// Whoever opens or lists the case should see them. The practices that issue them register the use
// cases, under their own names (internal/domain/criminal, family, probate).
package standing

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

const RecordKind = "case.standing"

// The kinds of order.
const (
	Warrant         = "warrant"
	Bond            = "bond"
	ProtectionOrder = "protection_order"
	Letters         = "letters" // a personal representative's authority
)

var labels = map[string]string{Warrant: "Warrant", Bond: "Bond", ProtectionOrder: "Protection order", Letters: "Letters"}

// Order is one warrant, bond, protection order, or grant of letters. It is ended with a
// reason and never removed.
type Order struct {
	ID          string        `json:"id"`
	Kind        string        `json:"kind"`
	Participant string        `json:"participant"` // whom it is for
	Detail      string        `json:"detail"`
	From        calendar.Date `json:"from"`
	Until       calendar.Date `json:"until,omitzero"` // the last day, if it has one
	AmountMinor int64         `json:"amountMinor,omitempty"`
	Currency    string        `json:"currency,omitempty"`
	ServedOn    calendar.Date `json:"servedOn,omitzero"` // on the person it restrains
	EndedOn     calendar.Date `json:"endedOn,omitzero"`
	EndReason   string        `json:"endReason,omitempty"`
}

// InEffect reports whether the order stands on a day.
func (o Order) InEffect(day calendar.Date) bool {
	return o.EndedOn.IsZero() && (o.Until.IsZero() || !o.Until.Before(day))
}

// Orders are a case's orders, oldest first.
func Orders(c *engine.Case) []Order {
	var out []Order
	if c != nil {
		for _, r := range c.Records[RecordKind] {
			if o, ok := r.(Order); ok {
				out = append(out, o)
			}
		}
	}
	slices.SortFunc(out, compare)
	return out
}

func compare(a, b Order) int {
	switch {
	case a.From.Before(b.From):
		return -1
	case b.From.Before(a.From):
		return 1
	}
	return strings.Compare(a.ID, b.ID)
}

func text(in map[string]any, key string) string {
	s, _ := in[key].(string)
	return strings.TrimSpace(s)
}

func reject(format string, args ...any) (engine.UseCaseResult, error) {
	return engine.UseCaseResult{Reject: fmt.Sprintf(format, args...)}, nil
}

func record(o Order) (engine.UseCaseResult, error) {
	return engine.UseCaseResult{Records: []engine.Record{{Kind: RecordKind, ID: o.ID, Value: o}}}, nil
}

// Begin is the use case that issues one kind of order for a participant in
// one of the roles. Input: participant, detail, from, until, amount.
type Begin struct {
	UseCase, Kind string
	Roles         []string
	Amount        bool // it needs an amount, as a bond does
	Until         bool // it needs a last day, as a protection order does
}

func (b Begin) Name() string { return b.UseCase }
func (Begin) Version() int   { return 1 }
func (b Begin) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	label := strings.ToLower(labels[b.Kind])
	o := Order{Kind: b.Kind, Participant: text(in.Input, "participant"), Detail: text(in.Input, "detail"), From: in.Today}
	if in.Case == nil || !slices.ContainsFunc(in.Case.Participants, func(p engine.Participant) bool { return p.ID == o.Participant && slices.Contains(b.Roles, p.Role) }) {
		return reject("A %s is for one of the case's own parties.", label)
	}
	if o.Detail == "" {
		return reject("Say what the %s is for.", label)
	}
	var err error
	if s := text(in.Input, "from"); s != "" {
		if o.From, err = calendar.ParseDate(s); err != nil || o.From.After(in.Today) {
			return reject("The %s starts no later than today.", label)
		}
	}
	if s := text(in.Input, "until"); s != "" {
		if o.Until, err = calendar.ParseDate(s); err != nil || o.Until.Before(in.Today) {
			return reject("The %s's last day is today or later.", label)
		}
	} else if b.Until {
		return reject("A %s needs its last day.", label)
	}
	if s := text(in.Input, "amount"); s != "" {
		m, err := engine.ParseMoney(s)
		if err != nil || m.Minor <= 0 {
			return reject("The amount is above zero, like \"5000.00 USD\".")
		}
		o.AmountMinor, o.Currency = m.Minor, m.Currency
	} else if b.Amount {
		return reject("A %s needs its amount.", label)
	}
	n := 1
	for _, q := range Orders(in.Case) {
		if q.Kind == b.Kind {
			n++
		}
		if q.Kind == b.Kind && q.Participant == o.Participant && q.InEffect(in.Today) && q.Detail == o.Detail {
			return reject("The same %s is already in effect.", label)
		}
	}
	o.ID = fmt.Sprintf("%s-%d", strings.ReplaceAll(b.Kind, "_", "-"), n) // orders are never removed
	return record(o)
}

// Serve is the use case that records when an order was served on the person
// it restrains. Input: id, on.
type Serve struct{ UseCase, Kind string }

func (s Serve) Name() string { return s.UseCase }
func (Serve) Version() int   { return 1 }
func (s Serve) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	label := strings.ToLower(labels[s.Kind])
	for _, o := range Orders(in.Case) {
		if o.ID != text(in.Input, "id") || o.Kind != s.Kind {
			continue
		}
		if !o.ServedOn.IsZero() {
			return reject("That %s was served on %s.", label, o.ServedOn)
		}
		if !o.EndedOn.IsZero() {
			return reject("That %s ended on %s.", label, o.EndedOn)
		}
		on, err := calendar.ParseDate(text(in.Input, "on"))
		if err != nil || on.After(in.Today) || on.Before(o.From) {
			return reject("The %s was served between %s and today.", label, o.From)
		}
		o.ServedOn = on
		return record(o)
	}
	return reject("The case has no such %s.", label)
}

// End is the use case that ends one kind of order for one of the reasons.
// Input: id, reason, on.
type End struct {
	UseCase, Kind string
	Reasons       []string
}

func (e End) Name() string { return e.UseCase }
func (End) Version() int   { return 1 }
func (e End) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	label := strings.ToLower(labels[e.Kind])
	id, reason := text(in.Input, "id"), text(in.Input, "reason")
	for _, o := range Orders(in.Case) {
		if o.ID != id || o.Kind != e.Kind {
			continue
		}
		if !o.EndedOn.IsZero() {
			return reject("That %s ended on %s.", label, o.EndedOn)
		}
		if !slices.Contains(e.Reasons, reason) {
			return reject("A %s ends because it is %s.", label, strings.Join(e.Reasons, ", "))
		}
		o.EndedOn, o.EndReason = in.Today, reason
		if s := text(in.Input, "on"); s != "" {
			on, err := calendar.ParseDate(s)
			if err != nil || on.After(in.Today) || on.Before(o.From) {
				return reject("The %s ends between %s and today.", label, o.From)
			}
			o.EndedOn = on
		}
		return record(o)
	}
	return reject("The case has no such %s.", label)
}

// Store keeps orders in case_standing (migration 0028).
type Store struct{}

func (Store) Kind() string { return RecordKind }

func (Store) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	list, err := load(ctx, tx, caseID)
	out := map[string]any{}
	for _, o := range list {
		out[o.ID] = o
	}
	return out, err
}

func load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) ([]Order, error) {
	rows, err := tx.Query(ctx, `SELECT standing_key, kind, participant, detail, from_on::text, COALESCE(until_on::text, ''), COALESCE(amount_minor, 0), COALESCE(currency, ''),
			COALESCE(served_on::text, ''), COALESCE(ended_on::text, ''), COALESCE(end_reason, '')
		FROM case_standing WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Order, error) {
		var o Order
		var from, until, served, ended string
		if err := r.Scan(&o.ID, &o.Kind, &o.Participant, &o.Detail, &from, &until, &o.AmountMinor, &o.Currency, &served, &ended, &o.EndReason); err != nil {
			return o, err
		}
		for _, d := range []struct {
			s   string
			dst *calendar.Date
		}{{from, &o.From}, {until, &o.Until}, {served, &o.ServedOn}, {ended, &o.EndedOn}} {
			if d.s == "" {
				continue
			}
			var err error
			if *d.dst, err = calendar.ParseDate(d.s); err != nil {
				return o, err
			}
		}
		return o, nil
	})
	slices.SortFunc(list, compare)
	return list, err
}

// Save enters an order. Afterwards only its service and its end are written.
func (Store) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, eventID int64, r engine.Record) error {
	o, ok := r.Value.(Order)
	if !ok {
		return fmt.Errorf("standing: record %s is a %T", r.ID, r.Value)
	}
	opt := func(d calendar.Date) *string {
		if d.IsZero() {
			return nil
		}
		s := d.String()
		return &s
	}
	_, err := tx.Exec(ctx, `INSERT INTO case_standing (case_id, standing_key, kind, participant, detail, from_on, until_on, amount_minor, currency, served_on, ended_on, end_reason, case_event_id)
		VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, NULLIF($8::bigint, 0), NULLIF($9, ''), $10::date, $11::date, NULLIF($12, ''), $13)
		ON CONFLICT (case_id, standing_key) DO UPDATE SET served_on = EXCLUDED.served_on, ended_on = EXCLUDED.ended_on, end_reason = EXCLUDED.end_reason`,
		caseID, o.ID, o.Kind, o.Participant, o.Detail, o.From.String(), opt(o.Until), o.AmountMinor, o.Currency, opt(o.ServedOn), opt(o.EndedOn), o.EndReason, eventID)
	return err
}

// View is a case's orders for a screen, those in effect first.
func View(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, name func(string) string, today calendar.Date) ([]map[string]any, error) {
	list, err := load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, on := range []bool{true, false} {
		for _, o := range list {
			if o.InEffect(today) != on {
				continue
			}
			state, until := "In effect", ""
			if !o.EndedOn.IsZero() {
				state, until = strings.ToUpper(o.EndReason[:1])+o.EndReason[1:], o.EndedOn.String()
			} else if !o.Until.IsZero() {
				until = o.Until.String()
				if !on {
					state = "Expired"
				}
			}
			row := map[string]any{"id": o.ID, "kind": labels[o.Kind], "who": name(o.Participant), "detail": o.Detail, "from": o.From.String(), "until": until, "status": state, "open": on}
			if !o.ServedOn.IsZero() {
				row["served"] = o.ServedOn.String()
			}
			if on && o.Kind == ProtectionOrder { // it binds once served
				row["status"] = "Not served"
				if !o.ServedOn.IsZero() {
					row["status"] = "Served"
				}
			}
			if o.AmountMinor > 0 {
				row["amount"] = map[string]any{"amount": o.AmountMinor, "currency": o.Currency}
			}
			out = append(out, row)
		}
	}
	return out, nil
}
