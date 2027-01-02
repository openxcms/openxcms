package civil

import (
	"strings"
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

// step is one event of a case: what is recorded, and what the court says
// when it may not be.
type step struct {
	name string
	uc   engine.UseCase
	in   map[string]any
	want string // part of the refusal, empty when it is recorded
}

func walk(t *testing.T, c *engine.Case, steps []step) {
	t.Helper()
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			r := run(t, s.uc, c, s.in)
			if (r.Reject == "") != (s.want == "") || !strings.Contains(r.Reject, s.want) {
				t.Fatalf("%q, want %q", r.Reject, s.want)
			}
			for _, rec := range r.Records {
				if c.Records[rec.Kind] == nil {
					c.Records[rec.Kind] = map[string]any{}
				}
				c.Records[rec.Kind][rec.ID] = rec.Value
			}
		})
	}
}

func TestServiceToDefault(t *testing.T) {
	on := func(id, date string) map[string]any {
		return map[string]any{"defendant": id, "serviceDate": date, "method": "personal"}
	}
	who := func(id string) map[string]any { return map[string]any{"defendant": id} }
	mil := func(id string) map[string]any {
		return map[string]any{"defendant": id, "militaryStatus": "not_in_service"}
	}
	c := caseWith()
	walk(t, c, []step{
		{"the plaintiff cannot be served", RecordService{}, on("p", "2027-07-01"), `"p" is not a defendant`},
		{"service tomorrow", RecordService{}, on("a", "2027-08-02"), "no later than today"},
		{"a day that never was", RecordService{}, on("a", "2027-02-30"), "no later than today"},
		{"a proof after an answer that never came", RecordServiceAfterAnswer{}, on("a", "2027-07-01"), "a has not answered"},
		{"a default before service", RequestDefault{}, mil("a"), "has not been served"},
		{"service on the first defendant", RecordService{}, on("a", "2027-07-01"), ""},
		{"served twice", RecordService{}, on("a", "2027-07-02"), "already been served"},
		{"a default without a military declaration", RequestDefault{}, who("a"), "military status declaration for a"},
		{"a default nobody asked for", EnterDefault{}, who("a"), "No default is requested"},
		{"a default is requested", RequestDefault{}, mil("a"), ""},
		{"requested twice", RequestDefault{}, mil("a"), "already requested"},
		{"the default is entered", EnterDefault{}, who("a"), ""},
		{"an answer after the default", RecordAnswer{}, who("a"), "set it aside"},
		{"the other defendant answers first", RecordAnswer{}, who("b"), ""},
		{"answered twice", RecordAnswer{}, who("b"), "already answered"},
		{"a late proof by the ordinary way", RecordService{}, on("b", "2027-07-01"), "already answered; use the proof"},
		{"a late proof", RecordServiceAfterAnswer{}, on("b", "2027-07-01"), ""},
		{"a default against one who answered", RequestDefault{}, mil("b"), "has answered"},
		{"nobody by that name", EnterDefault{}, who("z"), `"z" is not a defendant`},
		{"an answer by nobody", RecordAnswer{}, who(""), `"" is not a defendant`},
		{"a request against nobody", RequestDefault{}, who("z"), `"z" is not a defendant`},
	})
	s := Services(c)
	if !s["a"].Defaulted() || s["a"].DefaultRequested || s["a"].Method != "personal" || !s["b"].Answered() || s["b"].ServedOn != calendar.MustDate("2027-07-01") {
		t.Errorf("%+v", s)
	}
}

func TestAnAnswerWithdrawsTheRequestForDefault(t *testing.T) {
	c := caseWith(engine.Record{Kind: ServiceKind, ID: serviceID("a"), Value: Service{ID: serviceID("a"), Defendant: "a", ServedOn: today, DefaultRequested: true}})
	walk(t, c, []step{
		{"an answer in time", RecordAnswer{}, map[string]any{"defendant": "a"}, ""},
		{"the clerk enters the default anyway", EnterDefault{}, map[string]any{"defendant": "a"}, "No default is requested"},
	})
}

func TestJudgmentToSatisfaction(t *testing.T) {
	j := Judgment{ID: "judgment-1", Creditor: "p", EnteredOn: calendar.MustDate("2027-07-01"), Currency: "USD", Principal: 10000,
		Debtors: []Debtor{{Participant: "a", Liability: "several", Share: 6000}, {Participant: "b", Liability: "several", Share: 4000}}}
	c := caseWith(engine.Record{Kind: JudgmentKind, ID: j.ID, Value: j})
	pay := func(amount, on, by string) map[string]any {
		return map[string]any{"judgment": "judgment-1", "amount": amount, "paidOn": on, "by": by}
	}
	writ := func(kind, against string) map[string]any {
		return map[string]any{"judgment": "judgment-1", "writKind": kind, "against": against}
	}
	ret := func(id string, collected any) map[string]any {
		return map[string]any{"writ": id, "collected": collected}
	}
	walk(t, c, []step{
		{"a payment on no judgment", RecordPayment{}, map[string]any{"judgment": "judgment-9"}, `no judgment "judgment-9"`},
		{"a payment of nothing", RecordPayment{}, pay("0.00 USD", "2027-07-02", ""), "above zero in USD"},
		{"a payment owed back", RecordPayment{}, pay("-1.00 USD", "2027-07-02", ""), "above zero in USD"},
		{"a payment in another currency", RecordPayment{}, pay("1.00 EUR", "2027-07-02", ""), "above zero in USD"},
		{"a payment before the judgment", RecordPayment{}, pay("1.00 USD", "2027-06-30", ""), "between the judgment's entry and today"},
		{"a cent too much", RecordPayment{}, pay("100.01 USD", "2027-07-02", ""), "10001 exceeds the balance of 10000"},
		{"a payment by a stranger", RecordPayment{}, pay("1.00 USD", "2027-07-02", "p"), "not a debtor still liable"},
		{"a payment by one debtor", RecordPayment{}, pay("10.00 USD", "2027-07-01", "a"), ""},
		{"not satisfied yet", CheckJudgmentsSatisfied{}, nil, "judgment-1 still has a balance of 9000 USD"},
		{"a writ of another kind", IssueWrit{}, writ("attachment", "a"), "execution or garnishment"},
		{"a writ on no judgment", IssueWrit{}, map[string]any{"judgment": ""}, `no judgment ""`},
		{"a writ against the creditor", IssueWrit{}, writ("execution", "p"), "not a debtor still liable"},
		{"a garnishment", IssueWrit{}, writ("garnishment", "b"), ""},
		{"a return in another currency", RecordWritReturn{}, ret("writ-1", "5.00 EUR"), "is in USD"},
		{"more collected than is owed", RecordWritReturn{}, ret("writ-1", "90.01 USD"), "exceeds the balance of 9000"},
		{"a return with what was collected", RecordWritReturn{}, ret("writ-1", "40.00 USD"), ""},
		{"returned twice", RecordWritReturn{}, ret("writ-1", nil), "not an outstanding writ"},
		{"an execution", IssueWrit{}, writ("execution", "a"), ""},
		{"one debtor is discharged", DischargeDebtor{}, map[string]any{"judgment": "judgment-1", "debtor": "a"}, ""},
		{"discharged twice", DischargeDebtor{}, map[string]any{"judgment": "judgment-1", "debtor": "a"}, "not a debtor still liable"},
		{"a discharge on no judgment", DischargeDebtor{}, nil, "no judgment"},
		{"satisfied, but a writ is out", CheckJudgmentsSatisfied{}, nil, "writ-2 has not been returned"},
		{"a writ on a satisfied judgment", IssueWrit{}, writ("execution", "b"), "satisfied"},
		{"nothing collected", RecordWritReturn{}, ret("writ-2", nil), ""},
		{"all is done", CheckJudgmentsSatisfied{}, nil, ""},
	})
	got := Judgments(c)[0]
	if d := got.Debtors[0]; d.WrittenOff != 5000 || len(got.Payments) != 2 || got.Payments[1].By != "b" || got.Payments[1].ID != "payment-2" || got.Balance() != 0 {
		t.Errorf("%+v", got) // the discharged share less what that debtor paid
	}
	if w := Writs(c); len(w) != 2 || w[0].Collected != 4000 || w[1].Collected != 0 || Writs(nil) != nil {
		t.Errorf("%+v", w)
	}
}

func TestJudgmentWords(t *testing.T) {
	joint := []any{map[string]any{"participant": "a", "liability": "joint_and_several"}}
	base := func(edit func(j, order map[string]any)) map[string]any {
		j := map[string]any{"kind": "trial", "creditor": "p", "principal": "100.00 USD", "debtors": joint}
		order := map[string]any{"entryDate": "2027-07-30"}
		edit(j, order)
		return map[string]any{"judgment": j, "order": order}
	}
	for _, tc := range []step{
		{"no entry date", nil, base(func(_, o map[string]any) { delete(o, "entryDate") }), "needs its entry date"},
		{"another kind", nil, base(func(j, _ map[string]any) { j["kind"] = "Trial" }), `"Trial" is not a kind`},
		{"an amount below nothing", nil, base(func(j, _ map[string]any) { j["costs"] = "-1.00 USD" }), `costs: write an amount like "125.00 USD"`},
		{"an amount as people write it", nil, base(func(j, _ map[string]any) { j["principal"] = "$100" }), "principal: write an amount"},
		{"costs alone", nil, base(func(j, _ map[string]any) { j["principal"] = nil; j["costs"] = "1.00 USD" }), "principal amount above zero"},
		{"no liability", nil, base(func(j, _ map[string]any) { j["debtors"] = []any{map[string]any{"participant": "a"}} }), "a needs a liability"},
		{"a share in another currency", nil, base(func(j, _ map[string]any) {
			j["debtors"] = []any{map[string]any{"participant": "a", "liability": "several", "share": "100.00 EUR"}}
		}), "needs a share in USD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if r := run(t, EnterJudgment{}, caseWith(), tc.in); !strings.Contains(r.Reject, tc.want) {
				t.Errorf("%q", r.Reject)
			}
		})
	}
}

func TestStoredText(t *testing.T) {
	if dateArg(calendar.Date{}) != nil || *dateArg(today) != "2027-08-01" || docArg("order-1") != nil || docArg("6BA7B810-9DAD-11D1-80B4-00C04FD430C8").String() != "6ba7b810-9dad-11d1-80b4-00c04fd430c8" {
		t.Error("dateArg or docArg")
	}
	bad := "2027-02-30"
	if d, err := dateOrZero(nil); err != nil || !d.IsZero() {
		t.Error(d, err)
	}
	_, err := dateOrZero(&bad)
	if err == nil || firstErr(nil, err) != err || firstErr(nil, nil) != nil {
		t.Error(err)
	}
}

func TestRowsInOrder(t *testing.T) {
	rows := []map[string]any{{"id": "b", "n": 1}, {"id": "a", "n": 2}, {"id": "b", "n": 3}, {"id": "B", "n": 4}}
	byText(rows, "id")
	if rows[0]["id"] != "B" || rows[1]["id"] != "a" || rows[2]["n"] != 1 || rows[3]["n"] != 3 {
		t.Errorf("%v", rows)
	}
}
