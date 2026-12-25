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

func TestFilingCohorts(t *testing.T) {
	res := runReport(t, "filingCohorts")
	eq(t, "filed this calendar year window", res.Stats["filed"], any(3))
	eq(t, "older civil filing excluded", res.Stats["disposed"], any(1))
	eq(t, "still pending", res.Stats["pending"], any(2))
	eq(t, "share", res.Stats["rate"], any(1.0/3))
	eqIDs(t, res, "2027-03/guardianship_conservatorship", "2026-09/probate", "2026-06/probate")
	eq(t, "disposed in December attributed to June", res.Rows[2]["disposed"], any(1))
	opt := Options{Now: now, Zone: zone, Flow: Flow{"probate": {2: {Filed: 1, Disposed: 1}, 12: {Filed: 1, Disposed: 1}}}}
	f := fixture()
	f.Cases = append(f.Cases[:2], f.Cases[3:]...)
	merged, _ := Run("filingCohorts", f, opt)
	if !reflect.DeepEqual(merged, res) {
		t.Error("merged cohorts disagree")
	}
}

func TestHearingTrends(t *testing.T) {
	res := runReport(t, "hearingOutcomes")
	eq(t, "outcomes", res.Stats["hearings"], any(3))
	eq(t, "held", res.Stats["certainty"], any(1.0/3))
	eqIDs(t, res, "2027-03/guardianship_conservatorship", "2027-02/probate", "2027-01/civil")
	eq(t, "exclude future vacation", res.Stats["vacated"], any(1))
	opt := Options{Now: now.UTC(), Zone: zone}
	f := fixture()
	f.Hearings = append(f.Hearings, Hearing{CaseID: "g1", Start: now, Status: "decided"})
	got, _ := Run("hearingOutcomes", f, opt)
	eq(t, "decided at boundary", got.Stats["certainty"], any(0.5))
	opt.Calendar = Calendar{"probate": make([]Settings, 12)}
	opt.Calendar["probate"][10].Continued = 1
	f.Hearings = append(f.Hearings[:2], f.Hearings[3:]...)
	merged, _ := Run("hearingOutcomes", f, opt)
	if !reflect.DeepEqual(got, merged) {
		t.Error("merged hearing outcomes disagree")
	}
}

func TestDemandCountsDistinctCasesInLocalWeeks(t *testing.T) {
	opt := Options{Now: at(2027, 3, 10).UTC(), Zone: zone}
	w := CalendarWindows("hearingDemand", opt.Now, zone)
	if len(w) != 6 || w[0].End.Hour() != 0 || w[0].End.Sub(w[0].Start) != 167*time.Hour {
		t.Fatal("week across daylight saving time")
	}
	f := Facts{Cases: []Case{{ID: "a", Practice: "civil"}}}
	for _, start := range []time.Time{w[0].Start, w[0].End.Add(-time.Microsecond), w[0].End, w[5].End} {
		f.Hearings = append(f.Hearings, Hearing{CaseID: "a", Start: start, Status: "scheduled"})
	}
	f.Hearings = append(f.Hearings, Hearing{CaseID: "hidden", Start: w[0].Start, Status: "scheduled"}, Hearing{CaseID: "a", Start: w[0].Start, Status: "continued"})
	got, _ := Run("hearingDemand", f, opt)
	eqIDs(t, got, "2027-03-10/civil", "2027-03-17/civil")
	eq(t, "settings", got.Stats["scheduled"], any(3))
	eq(t, "week one", got.Rows[0]["scheduled"], any(2))
	eq(t, "unique cases", got.Rows[0]["cases"], any(1))
	eq(t, "same case in next week", got.Rows[1]["cases"], any(1))
	opt.Limit = 1
	limited, _ := Run("hearingDemand", f, opt)
	eq(t, "entire count", limited.Total, 2)
	eq(t, "listing limit", limited.Shown, 1)
}
