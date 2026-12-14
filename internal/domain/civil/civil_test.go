package civil

import (
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

var today = calendar.MustDate("2027-08-01")

func caseWith(recs ...engine.Record) *engine.Case {
	c := &engine.Case{Participants: []engine.Participant{{ID: "p", Role: "plaintiff"}, {ID: "a", Role: "defendant"}, {ID: "b", Role: "defendant"}},
		Records: map[string]map[string]any{}}
	for _, r := range recs {
		if c.Records[r.Kind] == nil {
			c.Records[r.Kind] = map[string]any{}
		}
		c.Records[r.Kind][r.ID] = r.Value
	}
	return c
}

func run(t *testing.T, uc engine.UseCase, c *engine.Case, in map[string]any) engine.UseCaseResult {
	t.Helper()
	r, err := uc.Run(engine.UseCaseInput{Case: c, Input: in, Today: today})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestJudgmentBalance(t *testing.T) {
	j := Judgment{Principal: 90000, Costs: 10000, Debtors: []Debtor{{Participant: "a", Liability: "several", Share: 60000}, {Participant: "b", Liability: "several", Share: 40000}},
		Payments: []Payment{{Minor: 10000, By: "a"}}}
	if j.Balance() != 90000 || j.Satisfied() {
		t.Fatalf("balance %d", j.Balance())
	}
	j.Debtors[0].WrittenOff = 50000
	if j.Balance() != 40000 {
		t.Fatalf("after discharge %d", j.Balance())
	}
	j.Payments = append(j.Payments, Payment{Minor: 40000})
	if !j.Satisfied() {
		t.Fatal("not satisfied")
	}
}

func TestEnterJudgmentChecks(t *testing.T) {
	order := map[string]any{"entryDate": "2027-07-30"}
	debtors := func(items ...any) map[string]any {
		return map[string]any{"kind": "stipulated", "creditor": "p", "principal": "100.00 USD", "debtors": items}
	}
	joint := func(id string) map[string]any {
		return map[string]any{"participant": id, "liability": "joint_and_several"}
	}
	for name, j := range map[string]map[string]any{
		"no debtors":         debtors(),
		"a plaintiff debtor": debtors(joint("p")),
		"a debtor twice":     debtors(joint("a"), joint("a")),
		"shares too small":   debtors(map[string]any{"participant": "a", "liability": "several", "share": "40.00 USD"}),
		"mixed currency":     {"kind": "trial", "creditor": "p", "principal": "100.00 USD", "costs": "5.00 EUR", "debtors": []any{joint("a")}},
		"not a creditor":     {"kind": "trial", "creditor": "a", "principal": "100.00 USD", "debtors": []any{joint("b")}},
	} {
		if r := run(t, EnterJudgment{}, caseWith(), map[string]any{"order": order, "judgment": j}); r.Reject == "" {
			t.Errorf("%s was accepted", name)
		}
	}
	// A default judgment names only a defendant against whom default is entered.
	def := debtors(joint("a"))
	def["kind"] = "default"
	if r := run(t, EnterJudgment{}, caseWith(), map[string]any{"order": order, "judgment": def}); r.Reject == "" {
		t.Error("default judgment without a default")
	}
	c := caseWith(engine.Record{Kind: ServiceKind, ID: "service-a", Value: Service{Defendant: "a", DefaultEnteredOn: calendar.MustDate("2027-07-01")}})
	if r := run(t, EnterJudgment{}, c, map[string]any{"order": order, "judgment": def}); r.Reject != "" || len(r.Records) != 1 {
		t.Errorf("%+v", r)
	}
}

func TestDischargeKeepsOtherDebtorsLiable(t *testing.T) {
	j := Judgment{ID: "judgment-1", Currency: "USD", Principal: 1000, Debtors: []Debtor{{Participant: "a", Liability: "joint_and_several"}, {Participant: "b", Liability: "joint_and_several"}}}
	c := caseWith(engine.Record{Kind: JudgmentKind, ID: j.ID, Value: j})
	r := run(t, DischargeDebtor{}, c, map[string]any{"judgment": "judgment-1", "debtor": "a"})
	got := r.Records[0].Value.(Judgment)
	if got.Balance() != 1000 || got.Debtors[0].DischargedOn != today || !got.Debtors[1].DischargedOn.IsZero() {
		t.Errorf("%+v", got)
	}
	// The input judgment is untouched.
	if !j.Debtors[0].DischargedOn.IsZero() {
		t.Error("discharge changed the stored record")
	}
	c = caseWith(engine.Record{Kind: JudgmentKind, ID: j.ID, Value: got})
	if r := run(t, RecordPayment{}, c, map[string]any{"judgment": "judgment-1", "amount": "1.00 USD", "paidOn": "2027-07-31", "by": "a"}); r.Reject == "" {
		t.Error("payment by a discharged debtor")
	}
}
