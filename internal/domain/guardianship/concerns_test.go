package guardianship

import "testing"

func TestAccountConcerns(t *testing.T) {
	sound := map[string]string{"beginning_balance": "1000.00", "receipts": "500", "disbursements": "400", "ending_balance": "1,100.00",
		"assets": "Savings", "period_start": "2027-01-01", "period_end": "2027-12-31"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range sound {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	for name, c := range map[string]struct {
		account, prior map[string]string
		want           []string
	}{
		"sound":            {sound, nil, nil},
		"unreadable":       {map[string]string{}, nil, nil},
		"spent down":       {with("receipts", "0", "disbursements", "600", "ending_balance", "400"), nil, []string{"paid_over_received", "balance_fell"}},
		"exactly 3/4 left": {with("receipts", "0", "disbursements", "250", "ending_balance", "750"), nil, []string{"paid_over_received"}},
		"no assets":        {with("assets", ""), nil, []string{"no_assets_listed"}},
		"long":             {with("period_end", "2028-06-30"), nil, []string{"period_long"}},
		"backwards":        {with("period_end", "2026-06-30"), nil, []string{"period_backwards"}},
		"follows on":       {sound, map[string]string{"ending_balance": "1000", "period_end": "2026-12-31"}, nil},
		"gap":              {sound, map[string]string{"ending_balance": "1200", "period_end": "2026-11-30"}, []string{"balance_not_carried", "period_gap"}},
		"overlap":          {sound, map[string]string{"ending_balance": "1000", "period_end": "2027-01-31"}, []string{"period_overlap"}},
	} {
		got := AccountConcerns(c.account, c.prior)
		ok := len(got) == len(c.want)
		for i := range got {
			ok = ok && got[i].Code == c.want[i] && got[i].Text != ""
		}
		if !ok {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
