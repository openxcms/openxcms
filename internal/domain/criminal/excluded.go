package criminal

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

// ExcludedKind is the record kind of a period of excluded time.
const ExcludedKind = "criminal.excluded_time"

// Excluded is one period that does not count toward a defendant's speedy
// trial deadline (CR-38). FirstDay and LastDay are both excluded. A period
// without a LastDay is still running. Periods may overlap, each with its own
// reason. A mistaken one is voided, never removed.
type Excluded struct {
	ID          string        `json:"id"`
	Defendant   string        `json:"defendant"`
	FirstDay    calendar.Date `json:"firstDay"`
	LastDay     calendar.Date `json:"lastDay,omitzero"`
	Reason      string        `json:"reason"`
	RequestedBy string        `json:"requestedBy"` // a participant, or court
	OrderedOn   calendar.Date `json:"orderedOn"`
	Order       string        `json:"order"` // the order's document
	VoidedOn    calendar.Date `json:"voidedOn,omitzero"`
	VoidReason  string        `json:"voidReason,omitempty"`
}

// ExcludedPeriods lists a case's periods by first day.
func ExcludedPeriods(c *engine.Case) []Excluded {
	var out []Excluded
	if c != nil {
		for _, v := range c.Records[ExcludedKind] {
			if p, ok := v.(Excluded); ok {
				out = append(out, p)
			}
		}
	}
	slices.SortFunc(out, func(a, b Excluded) int {
		if n := a.FirstDay.Compare(b.FirstDay); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// ExcludedDays counts a defendant's excluded days through the given day. A
// day inside several periods counts once.
func ExcludedDays(c *engine.Case, defendant string, through calendar.Date) int {
	days, next := 0, calendar.Date{} // next is the first day not yet counted
	for _, p := range ExcludedPeriods(c) {
		if p.Defendant != defendant || !p.VoidedOn.IsZero() {
			continue
		}
		first, last := p.FirstDay, p.LastDay
		if last.IsZero() || last.After(through) {
			last = through
		}
		if !next.IsZero() && first.Before(next) {
			first = next
		}
		if last.Before(first) {
			continue
		}
		days += first.DaysUntil(last) + 1
		next = last.AddDays(1)
	}
	return days
}

func excluded(p Excluded) (engine.UseCaseResult, error) {
	return engine.UseCaseResult{Records: []engine.Record{{Kind: ExcludedKind, ID: p.ID, Value: p}}}, nil
}

func day(in map[string]any, key string) (calendar.Date, bool) {
	d, err := calendar.ParseDate(text(in, key))
	return d, err == nil
}

// ExcludeTime v1 enters one period on the court's order.
type ExcludeTime struct{}

func (ExcludeTime) Name() string { return "criminal.ExcludeTime" }
func (ExcludeTime) Version() int { return 1 }
func (ExcludeTime) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	p := Excluded{Defendant: text(in.Input, "defendant"), Reason: strings.TrimSpace(text(in.Input, "reason")), RequestedBy: text(in.Input, "requestedBy")}
	if !isDefendant(in.Case, p.Defendant) {
		return reject("%q is not a defendant in this case.", p.Defendant)
	}
	if p.Reason == "" {
		return reject("Excluded time needs a reason.")
	}
	if p.RequestedBy != "court" && !slices.ContainsFunc(in.Case.Participants, func(x engine.Participant) bool { return x.ID == p.RequestedBy }) {
		return reject("Say who asked for the excluded time: a participant in this case, or the court.")
	}
	var ok bool
	if p.FirstDay, ok = day(in.Input, "firstDay"); !ok {
		return reject("Excluded time needs its first day.")
	}
	if text(in.Input, "lastDay") != "" {
		if p.LastDay, ok = day(in.Input, "lastDay"); !ok || p.LastDay.Before(p.FirstDay) {
			return reject("The last day must be a date on or after the first day, %s.", p.FirstDay)
		}
	}
	order, _ := in.Input["order"].(map[string]any)
	if p.Order = text(order, "document"); p.Order == "" {
		return reject("Excluded time needs the order that allows it.")
	}
	if p.OrderedOn, ok = day(order, "entryDate"); !ok || p.OrderedOn.After(in.Today) {
		return reject("The order needs its entry date, no later than today.")
	}
	periods := ExcludedPeriods(in.Case)
	for _, q := range periods {
		if q.VoidedOn.IsZero() && q.Defendant == p.Defendant && q.FirstDay == p.FirstDay && q.Reason == p.Reason {
			return reject("%s already excludes time from %s for the same reason.", q.ID, p.FirstDay)
		}
	}
	p.ID = fmt.Sprintf("excluded-%d", len(periods)+1) // periods are never removed
	return excluded(p)
}

func period(in engine.UseCaseInput) (Excluded, string) {
	id := text(in.Input, "period")
	for _, p := range ExcludedPeriods(in.Case) {
		if p.ID == id {
			if !p.VoidedOn.IsZero() {
				return p, fmt.Sprintf("%s was voided on %s.", id, p.VoidedOn)
			}
			return p, ""
		}
	}
	return Excluded{}, fmt.Sprintf("There is no excluded time %q in this case.", id)
}

// EndExcludedTime v1 gives a running period its last day.
type EndExcludedTime struct{}

func (EndExcludedTime) Name() string { return "criminal.EndExcludedTime" }
func (EndExcludedTime) Version() int { return 1 }
func (EndExcludedTime) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	p, why := period(in)
	if why != "" {
		return reject("%s", why)
	}
	if !p.LastDay.IsZero() {
		return reject("%s already ended on %s. Void it and enter it again to correct it.", p.ID, p.LastDay)
	}
	last, ok := day(in.Input, "lastDay")
	if !ok || last.Before(p.FirstDay) {
		return reject("The last day must be a date on or after the first day, %s.", p.FirstDay)
	}
	p.LastDay = last
	return excluded(p)
}

// VoidExcludedTime v1 takes a mistaken period out of the count and keeps it
// on the record with the reason.
type VoidExcludedTime struct{}

func (VoidExcludedTime) Name() string { return "criminal.VoidExcludedTime" }
func (VoidExcludedTime) Version() int { return 1 }
func (VoidExcludedTime) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	p, why := period(in)
	if why != "" {
		return reject("%s", why)
	}
	if p.VoidReason = strings.TrimSpace(text(in.Input, "reason")); p.VoidReason == "" {
		return reject("Voiding excluded time needs a reason.")
	}
	p.VoidedOn = in.Today
	return excluded(p)
}

// ExcludedStore keeps excluded time in criminal_excluded_time (migration 0026).
type ExcludedStore struct{}

func (ExcludedStore) Kind() string { return ExcludedKind }

func (ExcludedStore) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT period_key, defendant, first_day::text, COALESCE(last_day::text, ''), reason, requested_by, ordered_on::text, order_document,
			COALESCE(voided_on::text, ''), COALESCE(void_reason, '')
		FROM criminal_excluded_time WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Excluded, error) {
		var p Excluded
		var first, last, ordered, voided string
		if err := r.Scan(&p.ID, &p.Defendant, &first, &last, &p.Reason, &p.RequestedBy, &ordered, &p.Order, &voided, &p.VoidReason); err != nil {
			return p, err
		}
		for _, d := range []struct {
			s   string
			dst *calendar.Date
		}{{first, &p.FirstDay}, {last, &p.LastDay}, {ordered, &p.OrderedOn}, {voided, &p.VoidedOn}} {
			if d.s == "" {
				continue
			}
			var err error
			if *d.dst, err = date(d.s); err != nil {
				return p, err
			}
		}
		return p, nil
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, p := range list {
		out[p.ID] = p
	}
	return out, nil
}

// Save enters a period. Afterwards only its end and its voiding are written.
func (ExcludedStore) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, eventID int64, r engine.Record) error {
	p, ok := r.Value.(Excluded)
	if !ok {
		return fmt.Errorf("criminal: record %s is a %T", r.ID, r.Value)
	}
	opt := func(d calendar.Date) *string {
		if d.IsZero() {
			return nil
		}
		s := d.String()
		return &s
	}
	_, err := tx.Exec(ctx, `INSERT INTO criminal_excluded_time (case_id, period_key, defendant, first_day, last_day, reason, requested_by, ordered_on, order_document, voided_on, void_reason, case_event_id)
		VALUES ($1, $2, $3, $4::date, $5::date, $6, $7, $8::date, $9, $10::date, NULLIF($11, ''), $12)
		ON CONFLICT (case_id, period_key) DO UPDATE SET last_day = EXCLUDED.last_day, voided_on = EXCLUDED.voided_on, void_reason = EXCLUDED.void_reason`,
		caseID, p.ID, p.Defendant, p.FirstDay.String(), opt(p.LastDay), p.Reason, p.RequestedBy, p.OrderedOn.String(), p.Order, opt(p.VoidedOn), p.VoidReason, eventID)
	return err
}
