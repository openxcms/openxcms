package devserver

import (
	"slices"
	"strings"
	"testing"
)

type overviewDetail struct {
	Charges, Sentences, Service, Judgments, Appointments, RelatedCases, OverdueDeadlines, OpenDeadlines []map[string]any
	Parties                                                                                             []struct{ PartyID string }
}

// Each generated case shows its own practice's facts and no other's, and
// they fit its state.
func TestCaseShowsItsPracticesFacts(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	seen := map[string]bool{}
	for _, c := range testData.WithoutConfidential().Cases {
		if seen[c.Practice+c.State] {
			continue
		}
		seen[c.Practice+c.State] = true
		var d overviewDetail
		if code := rosa.do("GET", "/cases/"+c.ID, nil, &d); code != 200 {
			t.Fatalf("%s: HTTP %d", c.ID, code)
		}
		if (len(d.Charges) > 0) != (c.Practice == "criminal") || (len(d.Service) > 0) != (c.Practice == "civil") ||
			len(d.Appointments) > 0 && c.Practice != "guardianship_conservatorship" {
			t.Errorf("%s %s: charges %v, service %v, appointments %v", c.Practice, c.State, d.Charges, d.Service, d.Appointments)
		}
		if (len(d.Sentences) > 0) != (c.State == "Sentenced") || (len(d.Judgments) > 0) != (c.Practice == "civil" && c.State == "Judgment entered") {
			t.Errorf("%s %s: sentences %v, judgments %v", c.Practice, c.State, d.Sentences, d.Judgments)
		}
		if len(d.OpenDeadlines) > 0 {
			t.Errorf("%s offers deadlines nobody can meet", c.ID)
		}
	}
	if len(seen) < 10 {
		t.Fatalf("only %d kinds of case", len(seen))
	}
}

// Related cases are the parties' other cases, without the confidential ones
// a viewer may not see.
func TestRelatedCasesKeepConfidentialOnesOut(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	hidden := map[string]bool{}
	for _, c := range testData.Cases {
		hidden[c.ID] = c.Confidential
	}
	some, kept := 0, 0
	for _, c := range testData.WithoutConfidential().Cases[:400] {
		var all, few overviewDetail
		rosa.do("GET", "/cases/"+c.ID, nil, &all)
		has := slices.ContainsFunc(all.RelatedCases, func(r map[string]any) bool { return hidden[r["caseId"].(string)] })
		some += len(all.RelatedCases)
		if !has {
			continue
		}
		daniel.do("GET", "/cases/"+c.ID, nil, &few)
		kept++
		for _, r := range few.RelatedCases {
			if hidden[r["caseId"].(string)] {
				t.Fatalf("%s shows a confidential case to a viewer who may not see it", c.ID)
			}
		}
		if kept == 3 {
			break
		}
	}
	if some == 0 || kept == 0 {
		t.Fatalf("%d related cases, %d with a confidential one: nothing tested", some, kept)
	}
}

func TestDeadlineLists(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	var lists []struct {
		ID    string
		Count int
	}
	rosa.do("GET", "/deadline-lists", nil, &lists)
	total := 0
	for _, l := range lists {
		var rows []struct{ ID, Due, List, Practice string }
		if code := rosa.do("GET", "/deadline-lists/"+l.ID+"/cases", nil, &rows); code != 200 || len(rows) != l.Count {
			t.Errorf("%s: HTTP %d, %d rows, count %d", l.ID, code, len(rows), l.Count)
		}
		if !slices.IsSortedFunc(rows, func(a, b struct{ ID, Due, List, Practice string }) int { return strings.Compare(a.Due, b.Due) }) {
			t.Errorf("%s is not soonest first", l.ID)
		}
		if l.ID == "overdue" {
			total = len(rows)
			for _, r := range rows {
				if r.Due >= "2027-03-16" || r.List != "overdue" {
					t.Errorf("not overdue: %+v", r)
				}
			}
		}
	}
	var late, later []struct{ ID string }
	rosa.do("GET", "/deadline-lists/overdue/cases", nil, &late)
	rosa.do("GET", "/deadline-lists/later/cases", nil, &later)
	on := func(id string) map[string]string { return map[string]string{"view": "deadlines", "list": id} }
	expect(t, "reminder", rosa.run("deadline.remind", "r-1", on(late[0].ID), map[string]any{}), "committed")
	expect(t, "again at once", rosa.run("deadline.remind", "r-2", on(late[0].ID), map[string]any{}), "rejected", "already sent")
	expect(t, "not overdue", rosa.run("deadline.remind", "r-3", on(later[0].ID), map[string]any{}), "rejected", "overdue")
	expect(t, "a judge", h.as(celiaID).run("deadline.remind", "r-4", on(late[1].ID), map[string]any{}), "rejected")
	if len(lists) != 9 || total == 0 {
		t.Errorf("%d lists, %d overdue", len(lists), total)
	}
}

// A user sets a task aside until a day. It goes to the end of their list
// only, and comes back when they take it up again.
func TestSetTaskAside(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	type row struct {
		ID, DueGroup string
		Paused       bool
	}
	list := func(s *session) (rows []row) {
		s.do("GET", "/queues/intake/tasks", nil, &rows)
		return rows
	}
	first := list(rosa)[1] // one Daniel sees too
	target := map[string]string{"view": "queues", "list": first.ID}
	expect(t, "today", rosa.run("task.pause", "p-0", target, map[string]any{"until": "2027-03-16"}), "rejected", "after today")
	expect(t, "pause", rosa.run("task.pause", "p-1", target, map[string]any{"until": "2027-03-20", "reason": "waiting"}), "committed")
	rows := list(rosa)
	if last := rows[len(rows)-1]; last.ID != first.ID || !last.Paused || last.DueGroup != "Set aside" {
		t.Errorf("the task is not last: %+v", rows)
	}
	if other := list(daniel); !slices.Contains(other, row{ID: first.ID, DueGroup: first.DueGroup}) {
		t.Errorf("another user's list changed: %+v", other)
	}
	var d struct{ PausedUntil, PauseReason string }
	if rosa.do("GET", "/tasks/"+first.ID, nil, &d); d.PausedUntil != "2027-03-20" || d.PauseReason != "waiting" {
		t.Errorf("detail %+v", d)
	}
	expect(t, "resume", rosa.run("task.resume", "p-2", target, map[string]any{}), "committed")
	if again := list(rosa)[1]; again.ID != first.ID || again.Paused {
		t.Errorf("not taken up again: %+v", again)
	}
}

func TestCalendarFilters(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	var opts struct{ Officer, Courtroom []string }
	rosa.do("GET", "/calendar-filter-options", nil, &opts)
	if len(opts.Officer) == 0 || !slices.Contains(opts.Courtroom, "Dept. 9") {
		t.Fatalf("options %+v", opts)
	}
	var cals []struct {
		ID    string
		Count int
	}
	rosa.do("GET", "/calendars?judge="+strings.ReplaceAll(opts.Officer[0], " ", "%20"), nil, &cals)
	if len(cals) != 1 || cals[0].ID != "dept9-0316" || cals[0].Count != 1 {
		t.Errorf("one judge's calendars: %+v", cals)
	}
	if code := rosa.do("GET", "/calendars?from=soon", nil, nil); code != 400 {
		t.Errorf("a bad day: HTTP %d", code)
	}
}
