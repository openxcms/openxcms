package ledger

import (
	"errors"
	"strings"
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]int64{"435.00": 43500, "$1,250": 125000, "90": 9000, "0.5": 50, "12.34": 1234} {
		m, err := ParseAmount(in, "USD")
		if err != nil || m.Amount != want || m.Currency != "USD" {
			t.Errorf("%q: %v %v, want %d", in, m, err, want)
		}
	}
	for _, in := range []string{"", "0", "0.00", "-5", "1.234", "1e3", "12,34", "abc", "99999999999.00", "1,0000"} {
		if _, err := ParseAmount(in, "USD"); err == nil {
			t.Errorf("%q parsed", in)
		}
	}
	if _, err := ParseAmount("5", "XXX"); err == nil {
		t.Error("an unsupported currency parsed")
	}
	if s := (Money{Amount: -4305, Currency: "USD"}).String(); s != "-43.05 USD" {
		t.Errorf("String = %q", s)
	}
}

func TestTransactionsBalance(t *testing.T) {
	usd := Money{Amount: 43500, Currency: "USD"}
	ok := []Transaction{
		{Kind: KindAssessment, Authority: "fee", Lines: Assess("o1", usd)},
		{Kind: KindWaiver, Authority: "order", OrderDocument: "d1", Lines: Waive("o1", usd)},
		{Kind: KindPayment, Authority: "R-1", Lines: Receive("p1", usd)},
		{Kind: KindAllocation, Authority: "R-1", Lines: Allocate("p1", "o1", usd)},
		{Kind: KindReversal, Authority: "R-1", Reverses: "t1", Lines: Negate(Receive("p1", usd))},
	}
	for _, tr := range ok {
		if err := tr.Check(); err != nil {
			t.Errorf("%s: %v", tr.Kind, err)
		}
	}
	unbalanced := Transaction{Kind: KindAssessment, Authority: "fee", Lines: []Line{
		{Account: Receivable, Obligation: "o1", Amount: 100, Currency: "USD"}, {Account: Revenue, Amount: -99, Currency: "USD"}}}
	if err := unbalanced.Check(); !errors.Is(err, ErrUnbalanced) {
		t.Errorf("unbalanced: %v", err)
	}
	mixed := Transaction{Kind: KindAssessment, Authority: "fee", Lines: []Line{
		{Account: Receivable, Obligation: "o1", Amount: 100, Currency: "USD"}, {Account: Revenue, Amount: -100, Currency: "EUR"}}}
	if err := mixed.Check(); !errors.Is(err, ErrUnbalanced) {
		t.Errorf("two currencies: %v", err)
	}
	bad := map[string]Transaction{
		"waiver without order":    {Kind: KindWaiver, Authority: "x", Lines: Waive("o1", usd)},
		"no authority":            {Kind: KindAssessment, Lines: Assess("o1", usd)},
		"reversal without target": {Kind: KindReversal, Authority: "x", Lines: Assess("o1", usd)},
		"receivable of nothing":   {Kind: KindAssessment, Authority: "x", Lines: Assess("", usd)},
		"unknown account": {Kind: KindAssessment, Authority: "x", Lines: []Line{
			{Account: "petty.cash", Amount: 1, Currency: "USD"}, {Account: Revenue, Amount: -1, Currency: "USD"}}},
		"one line":  {Kind: KindAssessment, Authority: "x", Lines: Assess("o1", usd)[:1]},
		"zero line": {Kind: KindAssessment, Authority: "x", Lines: Assess("o1", Money{0, "USD"})},
	}
	for name, tr := range bad {
		if tr.Check() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSchedule(t *testing.T) {
	s, err := LoadSchedule("../../definitions/fee-schedule.yaml")
	if err != nil {
		t.Fatal(err)
	}
	day, _ := calendar.ParseDate("2027-03-15")
	fees := s.ForPacket("GC-PETITION-PACKET", day)
	if len(fees) != 1 || fees[0].Money().Amount != 43500 || fees[0].PayerKey != "petitioner" {
		t.Fatalf("petition fees = %+v", fees)
	}
	if f, ok := s.Lookup("CERTIFIED-COPY", day); !ok || f.Money().Amount != 4000 {
		t.Error("certified copy fee")
	}
	before, _ := calendar.ParseDate("2025-12-31")
	if _, ok := s.Lookup("CERTIFIED-COPY", before); ok {
		t.Error("a fee is in force before its from date")
	}
	overlap := `feeSchedule: 1
currency: USD
fees:
  - { code: A, description: a, amount: "1.00", authority: x, from: "2026-01-01" }
  - { code: A, description: a, amount: "2.00", authority: x, from: "2027-01-01" }
`
	if _, err := ParseSchedule([]byte(overlap), "t"); err == nil || !strings.Contains(err.Error(), "overlapping") {
		t.Errorf("overlap: %v", err)
	}
	priceChange := strings.Replace(overlap, `from: "2026-01-01" }`, `from: "2026-01-01", to: "2027-01-01" }`, 1)
	s2, err := ParseSchedule([]byte(priceChange), "t")
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := s2.Lookup("A", day); f.Money().Amount != 200 {
		t.Error("the later entry is in force after the change")
	}
	for name, doc := range map[string]string{
		"float amount": "feeSchedule: 1\ncurrency: USD\nfees: [{ code: A, description: a, amount: \"1.005\", authority: x, from: \"2026-01-01\" }]\n",
		"no authority": "feeSchedule: 1\ncurrency: USD\nfees: [{ code: A, description: a, amount: \"1\", from: \"2026-01-01\" }]\n",
		"unknown key":  "feeSchedule: 1\ncurrency: USD\nfees: [{ code: A, description: a, amount: \"1\", authority: x, from: \"2026-01-01\", tax: 1 }]\n",
		"currency":     "feeSchedule: 1\ncurrency: usd\nfees: []\n",
	} {
		if _, err := ParseSchedule([]byte(doc), "t"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
