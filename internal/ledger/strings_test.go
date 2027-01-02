package ledger

import (
	"strings"
	"testing"
)

// Amounts as people type them. What is not plainly an amount is refused,
// never guessed at.
func TestAmountText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     int64 // 0 when refused
	}{
		{"one cent", "0.01", 1},
		{"spaces and a dollar sign", "\t$7.5 ", 750},
		{"zeros in front", "007", 700},
		{"the largest amount", "1,000,000,000.00", 100000000000},
		{"one cent more than the largest", "1000000000.01", 0},
		{"a comma in the wrong place", "1,00,000", 0},
		{"commas that stop", "1000,000", 0},
		{"a space after the dollar sign", "$ 5", 0},
		{"a European decimal comma", "1.250,00", 0},
		{"a point without cents", "5.", 0},
		{"cents without a dollar", ".50", 0},
		{"digits of another script", "５", 0},
		{"a minus sign of another kind", "−5", 0},
		{"a hidden space inside", "5\u200b0", 0},
		{"two dollar signs", "$$5", 0},
		{"the currency after it", "5 USD", 0},
		{"eleven digits of zeros", "00000000001", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := ParseAmount(tc.in, "USD")
			if (err == nil) != (tc.want != 0) || m.Amount != tc.want {
				t.Errorf("%q: %v %v", tc.in, m, err)
			}
		})
	}
	t.Run("a refusal repeats what was typed, quoted", func(t *testing.T) {
		if _, err := ParseAmount("5\n; DROP", "USD"); err == nil || !strings.Contains(err.Error(), `"5\n; DROP"`) {
			t.Error(err)
		}
	})
}

func TestMoneyAsText(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    Money
		want string
	}{
		{"one cent owed back", Money{-1, "USD"}, "-0.01 USD"},
		{"cents keep their zero", Money{105, "USD"}, "1.05 USD"},
		{"nothing", Money{0, "USD"}, "0.00 USD"},
		{"no separators in a large amount", Money{123456789012, "USD"}, "1234567890.12 USD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.m.String(); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
	t.Run("a currency without cents", func(t *testing.T) {
		minorDigits["ZZZ"] = 0
		defer delete(minorDigits, "ZZZ")
		if got := (Money{-1500, "ZZZ"}).String(); got != "-1500 ZZZ" {
			t.Errorf("%q", got)
		}
		if _, err := ParseAmount("15.0", "ZZZ"); err == nil {
			t.Error("decimals accepted")
		}
	})
}

func TestScheduleMistakesAreNamed(t *testing.T) {
	const good = "feeSchedule: 1\ncurrency: USD\nfees: [{ code: A, description: a, amount: \"1.00\", authority: x, from: \"2026-01-01\", to: \"2027-01-01\" }]\n"
	if _, err := ParseSchedule([]byte(good), "t"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, from, to, want string }{
		{"a later format", "feeSchedule: 1", "feeSchedule: 2", "t: feeSchedule must be 1"},
		{"a start that never was", "2026-01-01", "2026-02-30", "from: "},
		{"an end on the first day", "2027-01-01", "2026-01-01", "to must be a date after from"},
		{"an end in words", "2027-01-01", "next year", "to must be a date after from"},
		{"an amount with a line break", `"1.00"`, `"1.00\n;"`, `"1.00\n;"`},
		{"a word too many", "currency:", "color: red\ncurrency:", "color"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseSchedule([]byte(strings.Replace(good, tc.from, tc.to, 1)), "t"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v", err)
			}
		})
	}
	if _, err := LoadSchedule("no/such.yaml"); err == nil {
		t.Error("loaded")
	}
	usd := Money{100, "USD"}
	if (Transaction{Kind: KindPayment, Authority: "x", Reverses: "t1", Lines: Assess("o1", usd)}).Check() == nil || (Transaction{Kind: "gift", Authority: "x", Lines: Assess("o1", usd)}).Check() == nil {
		t.Error("a payment that reverses, or a gift")
	}
}
