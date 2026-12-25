package guardianship

import (
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func withAppointment() *engine.Case {
	a := Appointment{ID: "appointment-1", ProtectedPerson: "p3", Fiduciaries: []string{"p2"}, From: calendar.MustDate("2027-03-15")}
	return &engine.Case{
		Participants: []engine.Participant{{ID: "p2", Role: "proposed_conservator"}, {ID: "p3", Role: "protected_person"}, {ID: "p4", Role: "proposed_conservator"}, {ID: "p5", Role: "petitioner"}},
		Records:      map[string]map[string]any{AppointmentKind: {a.ID: a}},
	}
}

func TestActive(t *testing.T) {
	a := Appointment{From: calendar.MustDate("2027-03-15"), Until: calendar.MustDate("2028-04-20")}
	for d, want := range map[string]bool{"2027-03-14": false, "2027-03-15": true, "2028-04-19": true, "2028-04-20": false} {
		if a.Active(calendar.MustDate(d)) != want {
			t.Errorf("%s", d)
		}
	}
}

func TestCreateAppointment(t *testing.T) {
	order := map[string]any{"entryDate": "2027-03-15"}
	c := withAppointment()
	if r, _ := (CreateAppointment{}).Run(engine.UseCaseInput{Case: c, Input: map[string]any{"order": order, "appointees": []any{"p4"}}}); r.Reject == "" {
		t.Error("a second appointment while one is in effect")
	}
	c.Records = nil
	if r, _ := (CreateAppointment{}).Run(engine.UseCaseInput{Case: c, Input: map[string]any{"order": order, "appointees": []any{"p5"}}}); r.Reject == "" {
		t.Error("a petitioner appointed")
	}
	r, _ := (CreateAppointment{}).Run(engine.UseCaseInput{Case: c, Input: map[string]any{"order": order, "appointees": []any{"p2"}, "powers": []any{"make_gifts"}}})
	if r.Reject != "" || len(r.Records) != 1 || r.Records[0].Value.(Appointment).ProtectedPerson != "p3" {
		t.Errorf("%+v", r)
	}
}

func TestSubstituteFiduciary(t *testing.T) {
	c := withAppointment()
	run := func(date string, who ...any) engine.UseCaseResult {
		r, _ := (SubstituteFiduciary{}).Run(engine.UseCaseInput{Case: c, Input: map[string]any{"order": map[string]any{"entryDate": date}, "appointees": who}})
		return r
	}
	if run("2027-03-15", "p4").Reject == "" {
		t.Error("substitution on the appointment's first day")
	}
	if run("2028-04-20", "p2").Reject == "" {
		t.Error("substituting the serving fiduciary")
	}
	r := run("2028-04-20", "p4")
	if r.Reject != "" || len(r.Records) != 2 {
		t.Fatalf("%+v", r)
	}
	ended, next := r.Records[0].Value.(Appointment), r.Records[1].Value.(Appointment)
	if ended.Until != calendar.MustDate("2028-04-20") || next.From != ended.Until || next.Fiduciaries[0] != "p4" {
		t.Errorf("%+v %+v", ended, next)
	}
}

func TestDischarge(t *testing.T) {
	c := withAppointment()
	for _, day := range []string{"2027-03-15", "2027-03-17", "2027-03-16"} {
		r, err := (Discharge{}).Run(engine.UseCaseInput{Case: c, Today: calendar.MustDate("2027-03-16"), Input: map[string]any{"order": map[string]any{"entryDate": day, "document": "dv-discharge"}}})
		if err != nil {
			t.Fatal(err)
		}
		if day != "2027-03-16" {
			if r.Reject == "" {
				t.Errorf("accepted %s", day)
			}
			continue
		}
		if len(r.Records) != 1 || r.Records[0].Value.(Appointment).Active(calendar.MustDate(day)) || !Appointments(c)[0].Until.IsZero() {
			t.Fatalf("discharge: %+v", r)
		}
	}
}
