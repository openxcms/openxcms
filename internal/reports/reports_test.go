package reports

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

var zone = func() *time.Location {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		panic(err)
	}
	return loc
}()

// now is a Tuesday afternoon in the court's zone.
var now = time.Date(2027, 3, 16, 15, 0, 0, 0, zone)

func at(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 10, 0, 0, 0, zone) }
func ptr(t time.Time) *time.Time              { return &t }

// fixture: a hand-counted set of cases, hearings, and orders.
func fixture() Facts {
	return Facts{
		Cases: []Case{
			{ID: "g1", Number: "GC-2027-000001", Caption: "Conservatorship of A", Practice: "guardianship_conservatorship", Status: "Pending", Judge: "Hon. A", County: "North", Filed: at(2027, 3, 1)},
			{ID: "g2", Number: "GC-2025-000002", Caption: "Conservatorship of B", Practice: "guardianship_conservatorship", Status: "Under supervision", Judge: "Hon. A", County: "North", Filed: at(2025, 1, 10), Confidential: true},
			{ID: "p1", Number: "PR-2026-000001", Caption: "Estate of C", Practice: "probate", Status: "Closed", Judge: "Hon. B", County: "South", Filed: at(2026, 6, 1), Disposed: ptr(at(2026, 12, 1))},
			{ID: "p2", Number: "PR-2026-000002", Caption: "Estate of D", Practice: "probate", Status: "Letters issued", Judge: "Hon. B", County: "South", Filed: at(2026, 9, 15)},
			{ID: "c1", Number: "CV-2024-000001", Caption: "E v. F", Practice: "civil", Status: "Dismissed", Judge: "", County: "South", Filed: at(2024, 2, 1), Disposed: ptr(at(2027, 2, 1))},
			{ID: "c2", Number: "CV-2025-000002", Caption: "G v. H", Practice: "civil", Status: "Dismissed", Judge: "Hon. B", County: "North", Filed: at(2025, 5, 1), Disposed: ptr(at(2025, 11, 1))},
			// Filed after now: not yet part of any report.
			{ID: "f1", Number: "CV-2027-000009", Caption: "Later v. Case", Practice: "civil", Status: "Pending service", Judge: "Hon. A", Filed: now.Add(time.Hour)},
		},
		Hearings: []Hearing{
			{ID: "h1", CaseID: "g1", Type: "Hearing on petition for appointment", Start: at(2027, 3, 18), Courtroom: "Dept. 9", Judge: "Hon. A", Status: "scheduled"},
			{ID: "h2", CaseID: "g2", Type: "Review of conservatorship", Start: at(2027, 3, 16).Add(-2 * time.Hour), Courtroom: "Dept. 9", Judge: "Hon. A", Status: "held"},
			{ID: "h3", CaseID: "p2", Type: "Review hearing", Start: at(2027, 2, 1), Courtroom: "Dept. 2", Status: "continued"},
			{ID: "h4", CaseID: "p2", Type: "Review hearing", Start: at(2027, 3, 22), Courtroom: "Dept. 2", Status: "scheduled"},
			{ID: "h5", CaseID: "p2", Type: "Review hearing", Start: at(2027, 3, 23), Courtroom: "Dept. 2", Status: "vacated"},
			{ID: "h6", CaseID: "c1", Type: "Motion hearing", Start: at(2027, 1, 20), Courtroom: "Dept. 4", Status: "vacated"},
			// A hearing on a case the viewer may not see is left out.
			{ID: "hx", CaseID: "hidden", Type: "Secret", Start: at(2027, 3, 17), Status: "scheduled"},
		},
		Orders: []Order{
			{Number: "PO-2027-000001", CaseID: "g2", Type: "Elder abuse restraining order", Status: "Active", Issued: at(2027, 1, 1), Expires: at(2027, 4, 1)},
			{Number: "PO-2026-000004", CaseID: "g2", Type: "Elder abuse restraining order", Status: "Temporary", Issued: at(2026, 12, 1), Expires: at(2027, 9, 1)},
			{Number: "PO-2025-000002", CaseID: "g2", Type: "Elder abuse restraining order", Status: "Expired", Issued: at(2025, 1, 1), Expires: at(2026, 1, 1)},
			{Number: "PO-2027-000009", CaseID: "hidden", Type: "Civil harassment restraining order", Status: "Active", Issued: at(2027, 1, 1), Expires: at(2027, 5, 1)},
		},
	}
}

func runReport(t *testing.T, id string) Result {
	t.Helper()
	res, ok := Run(id, fixture(), Options{Now: now, Zone: zone})
	if !ok {
		t.Fatalf("report %s is unknown", id)
	}
	// Every result travels as JSON.
	if _, err := json.Marshal(res); err != nil {
		t.Fatal(err)
	}
	return res
}

func rowIDs(res Result) []string {
	out := []string{}
	for _, r := range res.Rows {
		out = append(out, r["id"].(string))
	}
	return out
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func eqIDs(t *testing.T, res Result, want ...string) {
	t.Helper()
	got := rowIDs(res)
	if len(got) != len(want) {
		t.Fatalf("%s rows = %v, want %v", res.ID, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s rows = %v, want %v", res.ID, got, want)
		}
	}
}

func TestEveryReportRuns(t *testing.T) {
	for _, id := range IDs {
		res := runReport(t, id)
		if res.Stats == nil || res.Series == nil || res.Rows == nil {
			t.Errorf("%s: stats, series, and rows must never be null", id)
		}
		if res.Total != len(res.Rows) || res.Shown != res.Total {
			t.Errorf("%s: total %d shown %d rows %d", id, res.Total, res.Shown, len(res.Rows))
		}
		// With no facts at all, every report still runs and divides by nothing safely.
		if _, ok := Run(id, Facts{}, Options{Now: now}); !ok {
			t.Errorf("%s does not run on no facts", id)
		}
	}
	if len(IDs) != len(runners) {
		t.Errorf("IDs lists %d reports, runners %d", len(IDs), len(runners))
	}
	if _, ok := Run("nope", Facts{}, Options{Now: now}); ok || Known("nope") {
		t.Error("an unknown report ran")
	}
}

func TestCaseload(t *testing.T) {
	res := runReport(t, "caseload")
	// Active: g1, g2, p2 (p1, c1, c2 disposed; f1 not yet filed).
	eq(t, "active", res.Stats["active"], any(3))
	eq(t, "confidential", res.Stats["confidential"], any(1))
	eq(t, "opened30", res.Stats["opened30"], any(1)) // g1
	eq(t, "disposed30", res.Stats["disposed30"], any(0))
	eqIDs(t, res, "g1", "p2", "g2") // newest filing first
	byPractice := res.Series["byPractice"]
	eq(t, "first practice", byPractice[0]["label"], any("Guardianship and conservatorship"))
	eq(t, "gc count", byPractice[0]["value"], any(2))
	eq(t, "practices listed", len(byPractice), 5) // every practice, even at zero
	eq(t, "row age", res.Rows[0]["ageDays"], any(15))
}

func TestFilings(t *testing.T) {
	res := runReport(t, "filings")
	// Last twelve months (from 2026-03-16): g1, p1, p2. Prior twelve: c2 (2025-05).
	eq(t, "last12", res.Stats["last12"], any(3))
	eq(t, "prior12", res.Stats["prior12"], any(1))
	eq(t, "change", res.Stats["change"], any(2.0))
	eq(t, "thisMonth", res.Stats["thisMonth"], any(1))
	months := res.Series["byMonth"]
	eq(t, "months", len(months), 12)
	eq(t, "first month", months[0]["label"], any("2026-04"))
	eq(t, "last month", months[11]["label"], any("2027-03"))
	eq(t, "march count", months[11]["value"], any(1))
	eqIDs(t, res, "g1", "p2", "p1")
}

func TestPendingAge(t *testing.T) {
	res := runReport(t, "pendingAge")
	// Ages: g1 15, p2 182, g2 795 days.
	eq(t, "median", res.Stats["medianDays"], any(182))
	eq(t, "overYear", res.Stats["overYear"], any(1))
	eq(t, "oldest", res.Stats["oldestDays"], any(795))
	eqIDs(t, res, "g2", "p2", "g1") // oldest first
	buckets := res.Series["byAge"]
	eq(t, "buckets", len(buckets), 5)
	eq(t, "up to 90", buckets[0]["value"], any(1))
	eq(t, "181 to 365", buckets[2]["value"], any(1))
	eq(t, "over 2 years", buckets[4]["value"], any(1))
}

func TestClearance(t *testing.T) {
	res := runReport(t, "clearance")
	// Filed in twelve months: g1, p1, p2 = 3; disposed: p1 (2026-12), c1 (2027-02) = 2.
	eq(t, "filed", res.Stats["filed"], any(3))
	eq(t, "disposed", res.Stats["disposed"], any(2))
	eq(t, "rate", res.Stats["rate"], any(2.0/3))
	eq(t, "rows", len(res.Rows), 12)
	eq(t, "newest month first", res.Rows[0]["month"], any("2027-03"))
	feb := res.Rows[1]
	eq(t, "feb disposed", feb["disposed"], any(1))
	eq(t, "feb rate of no filings", feb["rate"], any(nil))
	rates := res.Series["rateByPractice"]
	eq(t, "gc rate", rates[0]["value"], any(0.0))
	eq(t, "probate rate", rates[1]["value"], any(0.5))
}

func TestTimeToDisposition(t *testing.T) {
	res := runReport(t, "timeToDisposition")
	// Disposed in twelve months: p1 (183 days), c1 (1096 days). c2 was earlier.
	eq(t, "disposed", res.Stats["disposed"], any(2))
	eq(t, "median", res.Stats["medianDays"], any((183+1096)/2))
	eq(t, "p90", res.Stats["p90Days"], any(1096))
	eq(t, "within365", res.Stats["within365"], any(0.5))
	eqIDs(t, res, "c1", "p1") // latest disposition first
	eq(t, "days", res.Rows[0]["days"], any(1096))
}

func TestHearingCertainty(t *testing.T) {
	res := runReport(t, "hearingCertainty")
	// Last 90 days, with an outcome: h2 held, h3 continued, h6 vacated.
	eq(t, "hearings", res.Stats["hearings"], any(3))
	eq(t, "certainty", res.Stats["certainty"], any(1.0/3))
	eq(t, "continued", res.Stats["continued"], any(1))
	eq(t, "vacated", res.Stats["vacated"], any(1))
	eqIDs(t, res, "h3", "h6") // latest first
	eq(t, "status label", res.Rows[0]["statusLabel"], any("Continued"))
}

func TestUpcomingHearings(t *testing.T) {
	res := runReport(t, "upcomingHearings")
	// Today and the next 13 days, not vacated, on visible cases: h2 (today), h1, h4.
	eq(t, "hearings", res.Stats["hearings"], any(3))
	eq(t, "today", res.Stats["today"], any(1))
	eq(t, "courtrooms", res.Stats["courtrooms"], any(2))
	eq(t, "cases", res.Stats["cases"], any(3))
	eqIDs(t, res, "h2", "h1", "h4")
	days := res.Series["byDay"]
	eq(t, "weekdays", len(days), 10)
	eq(t, "first day", days[0]["label"], any("2027-03-16"))
}

func TestJudgeWorkload(t *testing.T) {
	res := runReport(t, "judgeWorkload")
	// Hon. A: g1, g2 active; Hon. B: p2 active, p1 filed and disposed; Unassigned: c1.
	eq(t, "judges", res.Stats["judges"], any(3))
	eq(t, "active", res.Stats["active"], any(3))
	eqIDs(t, res, "Hon. A", "Hon. B", "Unassigned")
	a := res.Rows[0]
	eq(t, "A active", a["active"], any(2))
	eq(t, "A hearings", a["hearings30"], any(1)) // h1; h2 is today but already held
	b := res.Rows[1]
	eq(t, "B filed", b["filed"], any(2))
	eq(t, "B disposed", b["disposed"], any(1))
	eq(t, "B clearance", b["clearance"], any(0.5))
}

func TestGuardianship(t *testing.T) {
	res := runReport(t, "guardianship")
	eq(t, "active", res.Stats["active"], any(2))
	eq(t, "hearings90", res.Stats["hearings90"], any(1))
	eq(t, "noHearing", res.Stats["noHearing"], any(1))
	eqIDs(t, res, "g1", "g2") // next hearing first, none last
	eq(t, "next type", res.Rows[0]["nextHearingType"], any("Hearing on petition for appointment"))
}

func TestProtectiveOrders(t *testing.T) {
	res := runReport(t, "protectiveOrders")
	// In force: PO-2027-000001 (Active), PO-2026-000004 (Temporary); not the expired one or the hidden case's.
	eq(t, "inForce", res.Stats["inForce"], any(2))
	eq(t, "expiring30", res.Stats["expiring30"], any(1))
	eq(t, "temporary", res.Stats["temporary"], any(1))
	eqIDs(t, res, "PO-2027-000001", "PO-2026-000004")
	eq(t, "days left", res.Rows[0]["daysLeft"], any(15))
}

func TestLimitAndMerge(t *testing.T) {
	res, _ := Run("caseload", fixture(), Options{Now: now, Zone: zone, Limit: 2})
	if res.Total != 3 || res.Shown != 2 || len(res.Rows) != 2 {
		t.Fatalf("limit: total %d shown %d rows %d", res.Total, res.Shown, len(res.Rows))
	}
	f := fixture()
	f.Merge(Facts{Cases: []Case{f.Cases[0], {ID: "n1", Practice: "family", Status: "Pending", Filed: at(2027, 1, 1)}},
		Hearings: []Hearing{f.Hearings[0]}})
	if len(f.Cases) != 8 || len(f.Hearings) != 7 {
		t.Fatalf("merge kept %d cases and %d hearings", len(f.Cases), len(f.Hearings))
	}
}

func TestPercentileAndMedian(t *testing.T) {
	eq(t, "p90 of 10", percentile([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 90), any(9))
	eq(t, "p90 of 1", percentile([]int{4}, 90), any(4))
	eq(t, "p90 of none", percentile(nil, 90), any(nil))
	eq(t, "median odd", median([]int{3, 1, 2}), any(2))
	eq(t, "median even", median([]int{4, 1, 3, 2}), any(2))
}

func TestCountEveryUpcomingGuardianshipHearing(t *testing.T) {
	f := fixture()
	f.Hearings = append(f.Hearings, Hearing{ID: "h7", CaseID: "g1", Start: at(2027, 3, 25), Status: "scheduled"})
	r, _ := Run("guardianship", f, Options{Now: now, Zone: zone})
	if r.Stats["hearings90"] != 2 || r.Stats["noHearing"] != 1 || len(r.Rows) != 2 {
		t.Fatalf("%+v", r)
	}
}

func BenchmarkCaseload(b *testing.B) {
	f := fixture()
	template := f.Cases[0]
	f.Cases = nil
	for i := range 10000 {
		c := template
		c.ID = strconv.Itoa(i)
		f.Cases = append(f.Cases, c)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		Run("caseload", f, Options{Now: now, Zone: zone})
	}
}
