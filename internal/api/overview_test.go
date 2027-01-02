package api

import (
	"testing"
	"time"

	"openxcms/internal/calendar"
)

func day(t *testing.T, s string) calendar.Date {
	t.Helper()
	d, err := calendar.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDeadlineGroup(t *testing.T) {
	today := day(t, "2027-03-10")
	for due, want := range map[string][2]string{
		"2027-02-07": {"More than 30 days overdue", "overdue"}, "2027-02-08": {"Overdue", "overdue"}, "2027-03-09": {"Overdue", "overdue"},
		"2027-03-10": {"Due in 7 days", "week"}, "2027-03-17": {"Due in 7 days", "week"}, "2027-03-18": {"Due in 30 days", "month"},
		"2027-04-09": {"Due in 30 days", "month"}, "2027-04-10": {"Later", "later"},
	} {
		if label, list := DeadlineGroup(today, day(t, due)); [2]string{label, list} != want {
			t.Errorf("due %s: %s, %s; want %v", due, label, list, want)
		}
	}
	if (deadlineList{ID: "gc", Practice: "guardianship_conservatorship"}).includes("guardianship_conservatorship", "later") {
		t.Error("a practice's list holds only what is overdue or due in 30 days")
	}
}

// Attention names what is overdue today, not what is due today; the next
// hearing; past hearings nobody closed; and the latest three flags.
func TestAttention(t *testing.T) {
	now := time.Date(2027, 3, 10, 18, 0, 0, 0, time.UTC)
	note := func(text, tag string) threadNote { return threadNote{Text: text, Tag: tag} }
	out := map[string]any{
		"openDeadlines": []map[string]any{{"id": "old", "due": "2027-03-09"}, {"id": "today", "due": "2027-03-10"}},
		"hearings": []map[string]any{
			{"id": "held", "start": "2027-03-01T17:00:00Z", "status": "held"}, {"id": "missed", "start": "2027-03-02T17:00:00Z", "status": "scheduled"},
			{"id": "next", "start": "2027-03-11T17:00:00Z", "status": "scheduled"}, {"id": "later", "start": "2027-04-11T17:00:00Z", "status": "scheduled"},
		},
		"notes": []threadNote{note("1", "Flagged"), note("2", "Flagged"), note("plain", ""), note("3", "Flagged"), note("4", "Flagged")},
	}
	attention(out, day(t, "2027-03-10"), now)
	for field, want := range map[string]string{"overdueDeadlines": "old", "hearingsWithoutOutcome": "missed", "nextHearing": "next"} {
		if rows := out[field].([]map[string]any); len(rows) != 1 || rows[0]["id"] != want {
			t.Errorf("%s: %v, want only %s", field, rows, want)
		}
	}
	if flags := out["flags"].([]threadNote); len(flags) != 3 || flags[0].Text != "4" || flags[2].Text != "2" {
		t.Errorf("flags %v", flags)
	}
}

func TestPauseInput(t *testing.T) {
	today := day(t, "2027-03-10")
	for until, ok := range map[string]bool{"": false, "soon": false, "2027-03-10": false, "2027-03-11": true, "2027-06-08": true, "2027-06-09": false} {
		if _, _, why := PauseInput(map[string]any{"until": until}, today); (why == "") != ok {
			t.Errorf("until %q: %q", until, why)
		}
	}
	if _, reason, _ := PauseInput(map[string]any{"until": "2027-03-11", "reason": "  waiting for the report "}, today); reason != "waiting for the report" {
		t.Errorf("reason %q", reason)
	}
}

func TestCalendarFilters(t *testing.T) {
	start := time.Date(2027, 3, 16, 9, 0, 0, 0, time.UTC)
	f := calendarFilters{judge: "Hon. A", courtroom: "Dept. 9", from: "2027-03-16", to: "2027-03-16"}
	if !f.keep("Hon. A", "Dept. 9", start) || f.keep("Hon. B", "Dept. 9", start) || f.keep("Hon. A", "Dept. 1", start) || f.keep("Hon. A", "Dept. 9", start.AddDate(0, 0, 1)) {
		t.Error("a calendar is kept when it matches every filter")
	}
	if _, ok := parseCalendarFilters(map[string][]string{"from": {"16 March"}}); ok {
		t.Error("a day must be YYYY-MM-DD")
	}
}
