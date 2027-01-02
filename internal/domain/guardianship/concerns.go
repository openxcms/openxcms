package guardianship

import (
	"fmt"

	"openxcms/internal/calendar"
	"openxcms/internal/ledger"
)

// AccountForm is the conservator's account of the estate.
const AccountForm = "GC-ACCOUNT"

// Concern is something in a filed account its reviewer should look at. It
// says what the figures show. Whether anything is wrong is the reviewer's
// judgment.
type Concern struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// AccountConcerns compares an account's figures with each other, and with
// the last accepted account in the case when there is one. A figure that
// cannot be read raises nothing: the form's own checks refuse it at filing.
func AccountConcerns(account, prior map[string]string) []Concern {
	out := []Concern{}
	money := func(in map[string]string, field string) (int64, bool) {
		if in[field] == "0" || in[field] == "0.00" || in[field] == "$0.00" {
			return 0, true
		}
		m, err := ledger.ParseAmount(in[field], "USD")
		return m.Amount, err == nil
	}
	day := func(in map[string]string, field string) (calendar.Date, bool) {
		d, err := calendar.ParseDate(in[field])
		return d, err == nil
	}
	begin, ok1 := money(account, "beginning_balance")
	end, ok2 := money(account, "ending_balance")
	received, ok3 := money(account, "receipts")
	paid, ok4 := money(account, "disbursements")
	if ok3 && ok4 && paid > received {
		out = append(out, Concern{"paid_over_received", fmt.Sprintf("Payments (%s) are more than receipts (%s)", usd(paid), usd(received))})
	}
	if ok1 && ok2 && begin > 0 && end < begin-begin/4 {
		out = append(out, Concern{"balance_fell", fmt.Sprintf("The balance fell by more than a quarter, from %s to %s", usd(begin), usd(end))})
	}
	if ok2 && end > 0 && account["assets"] == "" {
		out = append(out, Concern{"no_assets_listed", "A balance is reported, but no assets are described"})
	}
	from, ok5 := day(account, "period_start")
	to, ok6 := day(account, "period_end")
	if ok5 && ok6 {
		switch {
		case to.Before(from):
			out = append(out, Concern{"period_backwards", "The period ends before it starts"})
		case from.DaysUntil(to) > 366:
			out = append(out, Concern{"period_long", "The period is longer than a year"})
		}
	}
	if prior == nil {
		return out
	}
	if last, ok := money(prior, "ending_balance"); ok && ok1 && last != begin {
		out = append(out, Concern{"balance_not_carried", fmt.Sprintf("The beginning balance (%s) is not the last account's ending balance (%s)", usd(begin), usd(last))})
	}
	if last, ok := day(prior, "period_end"); ok && ok5 {
		switch n := last.DaysUntil(from); {
		case n > 1:
			out = append(out, Concern{"period_gap", fmt.Sprintf("%d days are not covered since the last account", n-1)})
		case n < 1:
			out = append(out, Concern{"period_overlap", "The period overlaps the last account's"})
		}
	}
	return out
}

func usd(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }
