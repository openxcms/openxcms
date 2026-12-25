package reports

import (
	"reflect"
	"testing"
	"time"
)

func TestPracticeMonth(t *testing.T) {
	r := runReport(t, "caseFlow")
	eq(t, "active practice-month cells", r.Total, 5)
	eq(t, "newest filing", r.Rows[0]["practice"], any(PracticeLabels["guardianship_conservatorship"]))
	eq(t, "net for civil", r.Rows[1]["net"], any(-1))
	eq(t, "no filings", r.Rows[1]["rate"], nil)
	eq(t, "show practice with dispositions only", len(r.Series["byPractice"]), 3)
	// Preaggregated count from the database plus a stand-in case.
	opt := Options{Now: now, Zone: zone}
	f := fixture()
	all, _ := Run("caseFlow", f, opt)
	opt.Flow = Flow{"guardianship_conservatorship": {11: {Filed: 1}, 12: {Filed: 1}}}
	f.Cases = f.Cases[1:]
	merged, _ := Run("caseFlow", f, opt)
	if !reflect.DeepEqual(all, merged) {
		t.Error("merging stand-in and warehouse changed report")
	}
}

func TestFlowWindows(t *testing.T) {
	instant := time.Date(2027, 3, 15, 1, 0, 0, 0, zone)
	w := FlowWindows(instant.UTC(), zone)
	if w[10].End != w[11].Start || w[11].Start.Hour() != 0 || w[11].Start.Day() != 1 || w[11].Start.Month() != time.March {
		t.Fatal("calendar boundaries")
	}
	f := Facts{Cases: []Case{
		{ID: "before", Practice: "civil", Filed: w[11].Start.Add(-time.Microsecond)},
		{ID: "exact", Practice: "civil", Filed: w[11].Start},
		{ID: "now", Practice: "civil", Filed: instant},
		{ID: "future", Practice: "civil", Filed: instant.Add(time.Microsecond)},
		{ID: "prior", Practice: "civil", Filed: w[12].Start},
	}}
	r, _ := Run("caseFlow", f, Options{Now: instant.UTC(), Zone: zone})
	eq(t, "March", r.Rows[0]["filed"], any(2))
	eq(t, "February", r.Rows[1]["filed"], any(1))
	eq(t, "rolling year", r.Stats["filed"], any(4))
	eq(t, "monthly totals", r.Total, 2)
}
