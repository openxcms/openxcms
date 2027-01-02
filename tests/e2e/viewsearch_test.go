package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// Each record view has a search box where the command bar was. It finds only
// that view's kind of record, and choosing a result opens it in the view.
func TestViewSearchFindsOnlyItsKind(t *testing.T) {
	base := site(t, true)
	rosa := browser(t, base, rosaID)
	c := judgeChangeCase(t)

	// The record views and User Admin's three have a search box. Cases (New
	// filing) and User Admin's (New user, group, role) also have a command bar,
	// and so do Hearings (Continue all) and Deadlines (Send reminders).
	var boxes []string
	var bars int
	run(t, rosa, chromedp.Evaluate(`[...document.querySelectorAll('.view-search-input')].map(n => n.dataset.view + ':' + n.getAttribute('aria-label'))`, &boxes),
		chromedp.Evaluate(`[...document.querySelectorAll('.commandbar-svg')].filter(n => n.closest('#view-cases')).length === 1 ? document.querySelectorAll('.commandbar-svg').length - 1 : -1`, &bars))
	want := "queues:Search tasks,cases:Search cases,parties:Search parties,hearings:Search hearings,payments:Search accounts,users:Search users,userGroups:Search groups,userRoles:Search roles"
	if strings.Join(boxes, ",") != want || bars != 5 {
		t.Fatalf("search boxes %v, other command bars %d", boxes, bars)
	}

	// Cases: a party's surname finds only cases; Enter opens the first.
	openView(t, rosa, "cases")
	axeScan(t, rosa, "cases with its search box", "#view-cases .commandbar")
	surname := c.Caption[strings.LastIndex(c.Caption, " ")+1:]
	kinds := `[...document.querySelectorAll('.lookup-row .lookup-kind')].map(n => n.textContent)`
	run(t, rosa, chromedp.SendKeys(`#search-cases`, surname, chromedp.ByID))
	eventually(t, rosa, "case results", `document.querySelectorAll('.lookup-row').length > 0`, 3*time.Second)
	var got []string
	run(t, rosa, chromedp.Evaluate(kinds, &got))
	for _, k := range got {
		if k != "Case" {
			t.Fatalf("Cases search returned %v", got)
		}
	}
	run(t, rosa, chromedp.SendKeys(`#search-cases`, "\r", chromedp.ByID))
	eventually(t, rosa, "case opened", `!!document.querySelector('#view-cases .row[aria-selected="true"]') || document.querySelector('#pane-cases-reading .detail-title')?.textContent.length > 0`, 5*time.Second)
	var value string
	run(t, rosa, chromedp.Value(`#search-cases`, &value, chromedp.ByID))
	if value != "" {
		t.Fatalf("the box kept %q after opening a result", value)
	}

	// Parties: the same word finds only parties, opened in Parties.
	openView(t, rosa, "parties")
	run(t, rosa, chromedp.SendKeys(`#search-parties`, surname, chromedp.ByID))
	eventually(t, rosa, "party results", `document.querySelectorAll('.lookup-row').length > 0`, 3*time.Second)
	run(t, rosa, chromedp.Evaluate(kinds, &got))
	for _, k := range got {
		if k != "Party" {
			t.Fatalf("Parties search returned %v", got)
		}
	}
	run(t, rosa, chromedp.SendKeys(`#search-parties`, "\r", chromedp.ByID))
	eventually(t, rosa, "party opened", `!document.getElementById('view-parties').hidden && !!document.querySelector('#pane-parties-reading .detail-title')`, 5*time.Second)

	// Hearings: a word of the first hearing's title finds hearings only.
	openFirstRow(t, rosa, "hearings")
	var title string
	run(t, rosa, chromedp.Evaluate(`document.querySelector('#pane-hearings-reading .detail-title').textContent`, &title))
	word := strings.Fields(title)[0]
	run(t, rosa, chromedp.SendKeys(`#search-hearings`, word, chromedp.ByID))
	eventually(t, rosa, "hearing results", `[...document.querySelectorAll('.lookup-row .lookup-kind')].length > 0 && [...document.querySelectorAll('.lookup-row .lookup-kind')].every(n => n.textContent === 'Hearing')`, 3*time.Second)

	// Escape closes the results, as in the menu bar's search; a second
	// Escape clears the box.
	run(t, rosa, chromedp.KeyEvent(kb.Escape))
	eventually(t, rosa, "results closed", `document.querySelectorAll('.lookup-row').length === 0 && document.getElementById('search-hearings').value !== ''`, 2*time.Second)
	run(t, rosa, chromedp.KeyEvent(kb.Escape))
	eventually(t, rosa, "box cleared", `document.getElementById('search-hearings').value === ''`, 2*time.Second)
}
