// Package guardianship holds the records and use cases particular to
// guardianship and conservatorship (AGENTS.md: guardianship-specific code
// lives only here and in configuration). A case type definition calls
// these use cases with invoke effects; the engine stays practice-neutral.
//
// The records follow docs/database-model.md: a protected person, the
// appointment of one or more fiduciaries with granted powers and an
// effective period, and the oversight obligations that follow from it.
// Several appointments can exist for one person over time.
package guardianship

import (
	"fmt"
	"slices"
	"sort"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

// AppointmentKind is the record kind of an appointment.
const AppointmentKind = "guardianship.appointment"

// Appointment is one appointment of fiduciaries for a protected person.
// Ending it never deletes it: a substitution ends one appointment and
// starts another, so the court can show who was responsible on any day.
type Appointment struct {
	ID              string        `json:"id"`
	ProtectedPerson string        `json:"protectedPerson"` // participant ID
	Fiduciaries     []string      `json:"fiduciaries"`     // participant IDs
	Powers          []string      `json:"powers"`          // codes from the estate_powers list
	From            calendar.Date `json:"from"`            // effective from the order's entry date
	Until           calendar.Date `json:"until,omitzero"`  // the day it ended; zero while in effect
	OrderDocument   string        `json:"orderDocument,omitempty"`
}

// Active reports whether the appointment is in effect on d.
func (a Appointment) Active(d calendar.Date) bool {
	return !d.Before(a.From) && (a.Until.IsZero() || d.Before(a.Until))
}

// Appointments returns a case's appointments, oldest first.
func Appointments(c *engine.Case) []Appointment {
	if c == nil {
		return nil
	}
	var out []Appointment
	for _, r := range c.Records[AppointmentKind] {
		if a, ok := r.(Appointment); ok {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].From.Before(out[j].From) || (out[i].From == out[j].From && out[i].ID < out[j].ID)
	})
	return out
}

// UseCases are this package's use cases.
func UseCases() []engine.UseCase {
	return []engine.UseCase{CreateAppointment{}, CreateAppointmentV2{}, SubstituteFiduciary{}, Discharge{}, CheckAccountingPeriodWithinTerm{}}
}

func participantIn(c *engine.Case, id string, roles ...string) bool {
	return slices.ContainsFunc(c.Participants, func(p engine.Participant) bool { return p.ID == id && slices.Contains(roles, p.Role) })
}

func strings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func orderOf(in map[string]any) (date calendar.Date, document string, err error) {
	order, _ := in["order"].(map[string]any)
	s, _ := order["entryDate"].(string)
	date, err = calendar.ParseDate(s)
	document, _ = order["document"].(string)
	return date, document, err
}

// CreateAppointment v1 appoints the fiduciaries an order names, with its
// powers, from the order's entry date. The protected person is the case's
// protected_person participant; each appointee must be a participant
// proposed as conservator. One appointment may be in effect at a time.
type CreateAppointment struct{}

func (CreateAppointment) Name() string { return "guardianship.CreateAppointment" }
func (CreateAppointment) Version() int { return 1 }

func (CreateAppointment) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	return createAppointment(in, strings(in.Input["powers"]), "proposed_conservator")
}

// CreateAppointmentV2 also supports petitions for authority over the person.
type CreateAppointmentV2 struct{ CreateAppointment }

func (CreateAppointmentV2) Version() int { return 2 }
func (CreateAppointmentV2) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	powers := append(strings(in.Input["powers"]), strings(in.Input["personalPowers"])...)
	return createAppointment(in, powers, "proposed_guardian", "proposed_guardian_conservator")
}
func createAppointment(in engine.UseCaseInput, powers []string, roles ...string) (engine.UseCaseResult, error) {
	c := in.Case
	var protected []string
	for _, p := range c.Participants {
		if p.Role == "protected_person" {
			protected = append(protected, p.ID)
		}
	}
	if len(protected) != 1 {
		return engine.UseCaseResult{Reject: "The case must have exactly one protected person before an appointment."}, nil
	}
	from, doc, err := orderOf(in.Input)
	if err != nil {
		return engine.UseCaseResult{Reject: "The order needs its entry date."}, nil
	}
	appointees := strings(in.Input["appointees"])
	for _, id := range appointees {
		if !participantIn(c, id, roles...) {
			return engine.UseCaseResult{Reject: fmt.Sprintf("%s is not proposed as conservator in this case.", id)}, nil
		}
	}
	for _, a := range Appointments(c) {
		if a.Active(from) {
			return engine.UseCaseResult{Reject: "An appointment is already in effect; substitute the fiduciary instead."}, nil
		}
	}
	a := Appointment{ID: fmt.Sprintf("appointment-%d", len(Appointments(c))+1), ProtectedPerson: protected[0],
		Fiduciaries: appointees, Powers: powers, From: from, OrderDocument: doc}
	return engine.UseCaseResult{Records: []engine.Record{{Kind: AppointmentKind, ID: a.ID, Value: a}}}, nil
}

// SubstituteFiduciary v1 ends the appointment in effect the day before the
// order's entry date and starts a new one with the named fiduciaries and
// the same powers. Obligations already owed, such as an overdue annual
// accounting, stay owed: they belong to the role, and the new fiduciary
// holds it.
type SubstituteFiduciary struct{}

func (SubstituteFiduciary) Name() string { return "guardianship.SubstituteFiduciary" }
func (SubstituteFiduciary) Version() int { return 1 }

func (SubstituteFiduciary) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	c := in.Case
	from, doc, err := orderOf(in.Input)
	if err != nil {
		return engine.UseCaseResult{Reject: "The order needs its entry date."}, nil
	}
	var current *Appointment
	for _, a := range Appointments(c) {
		if a.Active(from) {
			current = &a
		}
	}
	if current == nil {
		return engine.UseCaseResult{Reject: "No appointment is in effect on the order's date."}, nil
	}
	if !from.After(current.From) {
		return engine.UseCaseResult{Reject: "A substitution must take effect after the appointment it replaces began."}, nil
	}
	appointees := strings(in.Input["appointees"])
	if len(appointees) == 0 {
		return engine.UseCaseResult{Reject: "Name the substitute fiduciary."}, nil
	}
	for _, id := range appointees {
		if !participantIn(c, id, "proposed_conservator") {
			return engine.UseCaseResult{Reject: fmt.Sprintf("%s is not proposed as conservator in this case.", id)}, nil
		}
		if slices.Contains(current.Fiduciaries, id) {
			return engine.UseCaseResult{Reject: fmt.Sprintf("%s already serves.", id)}, nil
		}
	}
	ended := *current
	ended.Until = from
	next := Appointment{ID: fmt.Sprintf("appointment-%d", len(Appointments(c))+1), ProtectedPerson: current.ProtectedPerson,
		Fiduciaries: appointees, Powers: current.Powers, From: from, OrderDocument: doc}
	return engine.UseCaseResult{Records: []engine.Record{
		{Kind: AppointmentKind, ID: ended.ID, Value: ended},
		{Kind: AppointmentKind, ID: next.ID, Value: next},
	}}, nil
}

// Discharge ends the current appointment on the entry date. Preserve
// the original order and the accrued obligations for final review.
type Discharge struct{}

func (Discharge) Name() string { return "guardianship.Discharge" }
func (Discharge) Version() int { return 1 }
func (Discharge) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	day, doc, err := orderOf(in.Input)
	if err != nil || doc == "" || day.After(in.Today) {
		return engine.UseCaseResult{Reject: "The discharge needs an entered order and a date no later than today."}, nil
	}
	for _, a := range Appointments(in.Case) {
		if a.Until.IsZero() && day.After(a.From) {
			a.Until = day
			return engine.UseCaseResult{Records: []engine.Record{{Kind: AppointmentKind, ID: a.ID, Value: a}}}, nil
		}
	}
	return engine.UseCaseResult{Reject: "The discharge must follow the start of the current appointment."}, nil
}

// CheckAccountingPeriodWithinTerm v1 refuses an accounting whose period
// starts before any appointment began, or ends after today.
type CheckAccountingPeriodWithinTerm struct{}

func (CheckAccountingPeriodWithinTerm) Name() string {
	return "guardianship.CheckAccountingPeriodWithinTerm"
}
func (CheckAccountingPeriodWithinTerm) Version() int { return 1 }

func (CheckAccountingPeriodWithinTerm) Run(in engine.UseCaseInput) (engine.UseCaseResult, error) {
	start, err1 := calendar.ParseDate(fmt.Sprint(in.Input["periodStart"]))
	end, err2 := calendar.ParseDate(fmt.Sprint(in.Input["periodEnd"]))
	if err1 != nil || err2 != nil {
		return engine.UseCaseResult{Reject: "The accounting needs its period's start and end dates."}, nil
	}
	as := Appointments(in.Case)
	if len(as) == 0 || start.Before(as[0].From) {
		return engine.UseCaseResult{Reject: "The accounting period starts before any appointment began."}, nil
	}
	if end.After(in.Today) {
		return engine.UseCaseResult{Reject: "The accounting period cannot end after today."}, nil
	}
	return engine.UseCaseResult{}, nil
}
