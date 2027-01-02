package standing

import (
	"strings"
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestOrders(t *testing.T) {
	day, _ := calendar.ParseDate("2027-05-10")
	c := &engine.Case{Participants: []engine.Participant{{ID: "d", Role: "defendant"}, {ID: "s", Role: "prosecution"}}, Records: map[string]map[string]any{RecordKind: {}}}
	warrant := Begin{UseCase: "criminal.IssueWarrant", Kind: Warrant, Roles: []string{"defendant"}}
	bond := Begin{UseCase: "criminal.PostBond", Kind: Bond, Roles: []string{"defendant"}, Amount: true}
	order := Begin{UseCase: "family.IssueProtectionOrder", Kind: ProtectionOrder, Roles: []string{"defendant"}, Until: true}
	recall := End{UseCase: "criminal.EndWarrant", Kind: Warrant, Reasons: []string{"served", "recalled"}}
	run := func(u engine.UseCase, want string, kv ...any) Order {
		t.Helper()
		in := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			in[kv[i].(string)] = kv[i+1]
		}
		res, err := u.Run(engine.UseCaseInput{Case: c, Input: in, Today: day})
		if err != nil {
			t.Fatal(err)
		}
		if want != "" || res.Reject != "" {
			if want == "" || !strings.Contains(res.Reject, want) {
				t.Fatalf("%s %v: %q, want %q", u.Name(), in, res.Reject, want)
			}
			return Order{}
		}
		o := res.Records[0].Value.(Order)
		c.Records[RecordKind][o.ID] = o
		return o
	}
	run(warrant, "own parties", "participant", "s", "detail", "x")
	run(warrant, "Say what", "participant", "d")
	run(warrant, "no later than today", "participant", "d", "detail", "x", "from", "2027-05-11")
	w := run(warrant, "", "participant", "d", "detail", "Failure to appear")
	if w.ID != "warrant-1" || !w.InEffect(day) {
		t.Fatalf("%+v", w)
	}
	run(warrant, "already in effect", "participant", "d", "detail", "Failure to appear")
	run(bond, "needs its amount", "participant", "d", "detail", "Surety")
	run(bond, "above zero", "participant", "d", "detail", "Surety", "amount", "0.00 USD")
	if b := run(bond, "", "participant", "d", "detail", "Surety", "amount", "5000.00 USD"); b.AmountMinor != 500000 {
		t.Fatalf("%+v", b)
	}
	run(order, "needs its last day", "participant", "d", "detail", "Stay away")
	o := run(order, "", "participant", "d", "detail", "Stay away", "until", "2027-05-12")
	serve := Serve{UseCase: "family.ServeProtectionOrder", Kind: ProtectionOrder}
	run(serve, "no such protection order", "id", "warrant-1", "on", "2027-05-10")
	run(serve, "between 2027-05-10 and today", "id", o.ID, "on", "2027-05-11")
	run(serve, "between 2027-05-10 and today", "id", o.ID)
	if o = run(serve, "", "id", o.ID, "on", "2027-05-10"); o.ServedOn != day || !o.InEffect(day) {
		t.Fatalf("%+v", o)
	}
	run(serve, "was served on 2027-05-10", "id", o.ID, "on", "2027-05-10")
	last, _ := calendar.ParseDate("2027-05-12")
	after, _ := calendar.ParseDate("2027-05-13")
	if !o.InEffect(last) || o.InEffect(after) {
		t.Fatal("a protection order stands through its last day")
	}
	run(recall, "no such warrant", "id", "bond-1", "reason", "served")
	run(recall, "because it is served, recalled", "id", "warrant-1", "reason", "lost")
	if w = run(recall, "", "id", "warrant-1", "reason", "recalled"); w.InEffect(day) || w.EndedOn != day {
		t.Fatalf("%+v", w)
	}
	run(recall, "ended on 2027-05-10", "id", "warrant-1", "reason", "served")
	if w = run(warrant, "", "participant", "d", "detail", "Failure to appear"); w.ID != "warrant-2" {
		t.Fatalf("%+v", w)
	}
}

func TestOrderDates(t *testing.T) {
	day := calendar.MustDate
	c := &engine.Case{Participants: []engine.Participant{{ID: "d", Role: "defendant"}}, Records: map[string]map[string]any{RecordKind: {
		"b": Order{ID: "b", Kind: Warrant, From: day("2027-05-01")},
		"a": Order{ID: "a", Kind: ProtectionOrder, From: day("2027-04-01"), EndedOn: day("2027-04-20")},
		"c": Order{ID: "c", Kind: Warrant, From: day("2027-05-01")},
	}}}
	t.Run("in the order they began", func(t *testing.T) {
		ids := ""
		for _, o := range Orders(c) {
			ids += o.ID
		}
		if ids != "abc" {
			t.Error(ids)
		}
	})
	for _, tc := range []struct {
		name string
		uc   engine.UseCase
		in   map[string]any
		want string
	}{
		{"served after it ended", Serve{Kind: ProtectionOrder}, map[string]any{"id": "a"}, "ended on 2027-04-20"},
		{"ended before it began", End{Kind: Warrant, Reasons: []string{"served"}}, map[string]any{"id": "b", "reason": "served", "on": "2027-04-30"}, "ends between 2027-05-01 and today"},
		{"ended tomorrow", End{Kind: Warrant, Reasons: []string{"served"}}, map[string]any{"id": "b", "reason": "served", "on": "2027-05-11"}, "ends between"},
		{"ended on a day that never was", End{Kind: Warrant, Reasons: []string{"served"}}, map[string]any{"id": "b", "reason": "served", "on": "2027-05-32"}, "ends between"},
		{"ended last week", End{Kind: Warrant, Reasons: []string{"served"}}, map[string]any{"id": "b", "reason": "served", "on": "2027-05-03"}, ""},
		{"a last day already past", Begin{Kind: ProtectionOrder, Roles: []string{"defendant"}, Until: true}, map[string]any{"participant": "d", "detail": "x", "until": "2027-05-09"}, "today or later"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := tc.uc.Run(engine.UseCaseInput{Case: c, Input: tc.in, Today: day("2027-05-10")})
			if err != nil || (r.Reject == "") != (tc.want == "") || !strings.Contains(r.Reject, tc.want) {
				t.Errorf("%q %v", r.Reject, err)
			}
		})
	}
}
