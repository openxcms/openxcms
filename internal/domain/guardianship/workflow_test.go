package guardianship

import (
	"slices"
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

func refused(t *testing.T, uc engine.UseCase, c *engine.Case, in map[string]any) string {
	t.Helper()
	r, err := uc.Run(engine.UseCaseInput{Case: c, Input: in, Today: calendar.MustDate("2028-06-01")})
	if err != nil {
		t.Fatal(err)
	}
	return r.Reject
}

func TestAccountingPeriod(t *testing.T) {
	for _, tc := range []struct{ name, from, to, want string }{
		{"the first year", "2027-03-15", "2028-03-14", ""},
		{"a day before the appointment", "2027-03-14", "2028-03-14", "The accounting period starts before any appointment began."},
		{"an end tomorrow", "2027-03-15", "2028-06-02", "The accounting period cannot end after today."},
		{"no end", "2027-03-15", "", "The accounting needs its period's start and end dates."},
		{"a day that never was", "2027-02-29", "2028-03-14", "The accounting needs its period's start and end dates."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := refused(t, CheckAccountingPeriodWithinTerm{}, withAppointment(), map[string]any{"periodStart": tc.from, "periodEnd": tc.to}); got != tc.want {
				t.Errorf("%q", got)
			}
		})
	}
	t.Run("a case without an appointment", func(t *testing.T) {
		if refused(t, CheckAccountingPeriodWithinTerm{}, &engine.Case{}, map[string]any{"periodStart": "2027-03-15", "periodEnd": "2028-03-14"}) == "" || Appointments(nil) != nil {
			t.Error("accepted")
		}
	})
}

func TestAppointmentWords(t *testing.T) {
	order := map[string]any{"order": map[string]any{"entryDate": "2028-05-01", "document": "o"}}
	with := func(k string, v any) map[string]any { return map[string]any{"order": order["order"], k: v} }
	t.Run("a substitute nobody proposed", func(t *testing.T) {
		if got := refused(t, SubstituteFiduciary{}, withAppointment(), with("appointees", []any{"p5"})); got != "p5 is not proposed as conservator in this case." {
			t.Errorf("%q", got)
		}
	})
	t.Run("no substitute named", func(t *testing.T) {
		if got := refused(t, SubstituteFiduciary{}, withAppointment(), with("appointees", []any{7})); got != "Name the substitute fiduciary." {
			t.Errorf("%q", got)
		}
	})
	t.Run("nobody to replace", func(t *testing.T) {
		if got := refused(t, SubstituteFiduciary{}, &engine.Case{}, with("appointees", []any{"p4"})); got != "No appointment is in effect on the order's date." {
			t.Errorf("%q", got)
		}
	})
	t.Run("an order without its date", func(t *testing.T) {
		if refused(t, SubstituteFiduciary{}, withAppointment(), nil) != "The order needs its entry date." {
			t.Error("accepted")
		}
	})
	t.Run("two protected people", func(t *testing.T) {
		c := &engine.Case{Participants: []engine.Participant{{ID: "a", Role: "protected_person"}, {ID: "b", Role: "protected_person"}}}
		if refused(t, CreateAppointment{}, c, order) != "The case must have exactly one protected person before an appointment." {
			t.Error("accepted")
		}
	})
	t.Run("powers over the person and the estate", func(t *testing.T) {
		c := &engine.Case{Participants: []engine.Participant{{ID: "g", Role: "proposed_guardian"}, {ID: "w", Role: "protected_person"}}}
		if refused(t, CreateAppointmentV2{}, c, nil) != "The order needs its entry date." {
			t.Error("accepted without an order")
		}
		in := with("appointees", []any{"g"})
		in["powers"], in["personalPowers"] = []any{"sell"}, []any{"reside", "treat"}
		r, err := CreateAppointmentV2{}.Run(engine.UseCaseInput{Case: c, Input: in, Today: calendar.MustDate("2028-06-01")})
		if err != nil || r.Reject != "" {
			t.Fatal(r.Reject, err)
		}
		if a := r.Records[0].Value.(Appointment); !slices.Equal(a.Powers, []string{"sell", "reside", "treat"}) || a.ProtectedPerson != "w" {
			t.Errorf("%+v", a)
		}
	})
	t.Run("in the order they began", func(t *testing.T) {
		day := calendar.MustDate
		c := &engine.Case{Records: map[string]map[string]any{AppointmentKind: {
			"x": Appointment{ID: "x", From: day("2027-02-01")}, "b": Appointment{ID: "b", From: day("2027-01-01")}, "a": Appointment{ID: "a", From: day("2027-01-01")}, "odd": 7}}}
		if as := Appointments(c); len(as) != 3 || as[0].ID+as[1].ID+as[2].ID != "abx" {
			t.Errorf("%+v", as)
		}
	})
}
