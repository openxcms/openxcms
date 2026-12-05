package devserver

import (
	"strings"
	"testing"
)

type bookmarkRow struct {
	Table, Row, Group, Kind, ID, CaseID, Title, Icon string
}

func (ss *session) bookmarks() []bookmarkRow {
	ss.h.t.Helper()
	var out []bookmarkRow
	if code := ss.do("GET", "/bookmarks", nil, &out); code != 200 {
		ss.h.t.Fatalf("GET /bookmarks: HTTP %d", code)
	}
	return out
}

func bookmark(table, row string, on bool) map[string]any {
	return map[string]any{"table": table, "row": row, "on": on}
}

// A user bookmarks a case, a party, a hearing, a task, and an account. The
// Bookmarks list groups them by kind, and they are the user's own: no one
// else sees them, and they are not notes, flags, or notices.
func TestBookmarksAreGroupedAndPrivate(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	shared := testData.WithoutConfidential()
	c := shared.Cases[0]
	party := c.Parties[0].PartyID
	before := daniel.notices()

	// Out of order on purpose: the list groups them.
	for i, b := range []struct{ table, row string }{
		{"account", "a-3"}, {"task", "t-103"}, {"hearing", "h-7"}, {"party", party}, {"court_case", c.ID},
	} {
		id := "bm-" + b.table
		rosa.command("bookmark.set", id, map[string]string{"view": "cases"}, bookmark(b.table, b.row, true))
		ev := rosa.wait("bookmark", func(ev map[string]any) bool {
			return ev["type"] == "changed" && changedHas("/api/v1/bookmarks")(ev) || rosa.outcomeOf(id)(ev)
		})
		if ev["type"] == "changed" {
			ev = rosa.wait("outcome", rosa.outcomeOf(id))
		}
		expect(t, b.table, ev, "committed")
		if n := len(rosa.bookmarks()); n != i+1 {
			t.Fatalf("after %s: %d bookmarks", b.table, n)
		}
	}
	got := rosa.bookmarks()
	var groups []string
	for _, b := range got {
		groups = append(groups, b.Group)
	}
	if strings.Join(groups, ",") != "Case,Party,Hearing,Task,Account" {
		t.Fatalf("groups %v", groups)
	}
	if got[0].Row != c.ID || got[0].Kind != "case" || got[0].CaseID != c.ID || got[0].Title != c.Number+" · "+c.Caption {
		t.Fatalf("case bookmark %+v", got[0])
	}
	if got[2].Kind != "hearing" || got[2].ID != "h-7" || got[4].Kind != "account" || got[4].Title != "Lena Byrne · GC-2026-000881" {
		t.Fatalf("hearing and account bookmarks %+v %+v", got[2], got[4])
	}

	// No one else sees them, and nothing counts as unread or shows as a note.
	if len(daniel.bookmarks()) != 0 {
		t.Fatal("another user sees Rosa's bookmarks")
	}
	if n := daniel.notices(); n != before {
		t.Fatalf("bookmarks changed Daniel's notices from %d to %d", before, n)
	}
	var detail struct{ Notes []threadNote }
	rosa.do("GET", "/cases/"+c.ID, nil, &detail)
	if len(detail.Notes) != 0 {
		t.Fatalf("a bookmark shows as a note: %v", detail.Notes)
	}
	var feed struct{ Messages []threadMessage }
	rosa.do("GET", "/conversations/"+notesConv, nil, &feed)
	if len(feed.Messages) != 0 {
		t.Fatalf("a bookmark shows in recent notes: %v", feed.Messages)
	}

	// Bookmarking twice keeps one; turning it off removes it, and off again is harmless.
	for _, step := range []struct {
		id   string
		on   bool
		want int
	}{{"again", true, 5}, {"off", false, 4}, {"off-again", false, 4}} {
		expect(t, step.id, rosa.run("bookmark.set", step.id, nil, bookmark("court_case", c.ID, step.on)), "committed")
		if n := len(rosa.bookmarks()); n != step.want {
			t.Fatalf("%s: %d bookmarks, want %d", step.id, n, step.want)
		}
	}
	if rosa.bookmarks()[0].Group != "Party" {
		t.Fatal("the case bookmark was not removed")
	}
}

func TestBookmarkValidation(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	shared := testData.WithoutConfidential()
	c := shared.Cases[0]
	var restricted string
	for _, rc := range testData.Cases {
		if rc.Confidential {
			restricted = rc.ID
			break
		}
	}
	for name, tc := range map[string]struct {
		ss    *session
		input map[string]any
		want  string
	}{
		"unknown table":     {rosa, bookmark("message", c.ID, true), "names a case, party"},
		"no row":            {rosa, bookmark("court_case", "", true), "names a case, party"},
		"on is not a bool":  {rosa, map[string]any{"table": "court_case", "row": c.ID, "on": "yes"}, "names a case, party"},
		"extra field":       {rosa, map[string]any{"table": "court_case", "row": c.ID, "on": true, "text": "x"}, "only a table"},
		"unknown record":    {rosa, bookmark("court_case", "c-nope", true), "only a record you can see"},
		"restricted case":   {daniel, bookmark("court_case", restricted, true), "only a record you can see"},
		"hidden view":       {daniel, bookmark("account", "a-3", true), "only a record you can see"}, // examiners have no payments
		"unknown hearing":   {rosa, bookmark("hearing", "h-nope", true), "only a record you can see"},
		"unknown account":   {rosa, bookmark("account", "a-nope", true), "only a record you can see"},
		"task out of reach": {rosa, bookmark("task", "t-nope", true), "only a record you can see"},
	} {
		expect(t, name, tc.ss.run("bookmark.set", "v-"+name, nil, tc.input), "rejected", tc.want)
	}
	if len(rosa.bookmarks()) != 0 || len(daniel.bookmarks()) != 0 {
		t.Fatal("a rejected bookmark was kept")
	}
	// Bookmarks reach hearings and accounts; notes and flags still do not.
	for _, typ := range []string{"note.add", "note.flag"} {
		ev := rosa.run(typ, "n-"+typ, map[string]string{"list": "h-7"}, map[string]any{"table": "hearing", "text": "x"})
		expect(t, typ+" on a hearing", ev, "rejected", "case, party, or task")
	}
}

// A user keeps at most MaxBookmarks.
func TestBookmarkLimit(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	h.s.mu.Lock()
	for i := range MaxBookmarks {
		h.s.bookmarks = append(h.s.bookmarks, note{ID: "x", Table: "court_case", Row: "fill-" + string(rune('a'+i%26)) + strings.Repeat("z", i/26), UserID: rosaID, Bookmark: true})
	}
	h.s.mu.Unlock()
	ev := rosa.run("bookmark.set", "over", nil, bookmark("hearing", "h-7", true))
	expect(t, "over the limit", ev, "rejected", "at most 200")
	// Turning one off is still allowed at the limit.
	expect(t, "off at the limit", rosa.run("bookmark.set", "off", nil, bookmark("court_case", "fill-a", false)), "committed")
}
