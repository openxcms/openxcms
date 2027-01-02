package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/devdata"
)

// What a user finds at a glance (docs/requirements/ui.md): a case's own
// facts, a bar that leads to each section, what needs attention, tasks set
// aside, cases by deadline, and letters for dates.

func caseLike(t *testing.T, ok func(devdata.Case) bool) devdata.Case {
	t.Helper()
	for _, c := range data.WithoutConfidential().Cases {
		if ok(c) {
			return c
		}
	}
	t.Fatal("no such generated case")
	return devdata.Case{}
}

const sectionTitles = `[...document.querySelectorAll('#pane-cases-reading .section-bar button')].map(b => b.textContent.replace(/ \d+$/, '')).join(',')`

func TestCaseSectionsByCaseType(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	criminal := caseLike(t, func(c devdata.Case) bool {
		return c.Practice == "criminal" && c.State == "Sentenced" && len(c.Docket) >= 6
	})
	openCase(t, ctx, criminal)
	eventually(t, ctx, "a criminal case's sections", sectionTitles+`.startsWith('Case,Charges,Sentences,Parties')`, 5*time.Second)
	axeScan(t, ctx, "A criminal case", "#view-cases")
	shot(t, ctx, "glance-criminal")

	// Alt+G goes to the bar, the arrows move along it, and Enter leads to a
	// section below it.
	run(t, ctx, chromedp.KeyEvent("g", chromedp.KeyModifiers(1)))
	eventually(t, ctx, "the bar has the focus", `document.activeElement.textContent === 'Case'`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent(kb.End), chromedp.KeyEvent(kb.ArrowRight), chromedp.KeyEvent(kb.ArrowRight), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "at the charges", `document.activeElement.dataset.section === 'Charges' && document.activeElement.getBoundingClientRect().top >= document.querySelector('#pane-cases-reading .section-bar').getBoundingClientRect().bottom - 1`, 2*time.Second)

	// The docket narrows as the user types, and keeps the newest first on
	// the next case.
	run(t, ctx, chromedp.Focus(`#pane-cases-reading .table-tools input`, chromedp.ByQuery), chromedp.KeyEvent("bail"))
	rows := `[...document.querySelectorAll('#pane-cases-reading [data-section="Docket"] [role="table"] [role="row"]')].slice(1).map(r => r.textContent)`
	eventually(t, ctx, "only the bail entry", rows+`.length === 1 && `+rows+`[0].includes('Bail set') && document.activeElement.value === 'bail'`, 3*time.Second)
	run(t, ctx, chromedp.KeyEvent("zz"))
	eventually(t, ctx, "no entry", `document.querySelector('#pane-cases-reading [data-section="Docket"]').textContent.includes('Nothing matches')`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.table-tools button').click()`, nil))
	civil := caseLike(t, func(c devdata.Case) bool {
		return c.Practice == "civil" && c.State == "Judgment entered" && len(c.Docket) >= 6
	})
	openCase(t, ctx, civil)
	eventually(t, ctx, "a civil case's sections", sectionTitles+`.startsWith('Case,Service of process,Judgments,Parties')`, 5*time.Second)
	eventually(t, ctx, "newest first, and nothing filtered", rows+`.length >= 6 && parseInt(`+rows+`[0]) > parseInt(`+rows+`.at(-1)) && document.querySelector('.table-tools input').value === ''`, 3*time.Second)

	// At 320 pixels nothing is cut off.
	resize(t, ctx, 320, 640)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#pane-cases-list.current [aria-selected="true"]')?.dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "the case alone", `!!document.querySelector('#pane-cases-reading.current .section-bar button')`, 3*time.Second)
	var cut []string
	run(t, ctx, chromedp.Evaluate(outside, &cut))
	if len(cut) > 0 {
		t.Errorf("a case at 320 pixels: %v", cut)
	}
	axeScan(t, ctx, "A civil case at 320 pixels", "html")
	shot(t, ctx, "glance-320")
}

// A case opens by its address, as "Open in a new window" gives it.
func TestCaseAddress(t *testing.T) {
	base := site(t, true)
	c := caseLike(t, func(c devdata.Case) bool {
		return c.Practice == "guardianship_conservatorship" && c.State == "Under supervision"
	})
	ctx := browser(t, base, rosaID)
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/workspace/#view=cases&list="+c.ID))
	eventually(t, ctx, "the case by its address", fmt.Sprintf(`(document.querySelector('#pane-cases-reading .detail-title')?.outerHTML || '').includes(%q)`, c.Caption), 8*time.Second)
	eventually(t, ctx, "its appointment", sectionTitles+`.includes('Appointments')`, 2*time.Second)
	var opened string
	run(t, ctx, chromedp.Evaluate(`window.open = u => { window.opened = u; }`, nil), clickCommand(`.menu-item[data-command="app.window"]`), chromedp.Evaluate(`window.opened`, &opened))
	if want := "#view=cases&list=" + c.ID; len(opened) < len(want) || opened[len(opened)-len(want):] != want {
		t.Errorf("opened %q, want …%s", opened, want)
	}
}

func TestDeadlinesView(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "deadlines")
	eventually(t, ctx, "overdue cases", `document.querySelectorAll('#pane-deadlines-list .row').length > 0`, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#pane-deadlines-list .row').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "what is overdue leads the case", `/^Overdue since /.test(document.querySelector('#pane-deadlines-reading .attention')?.textContent || '')`, 5*time.Second)
	axeScan(t, ctx, "Deadlines", "#view-deadlines")
	shot(t, ctx, "glance-deadlines")
	// One reminder for each overdue case listed, on its docket.
	n := `document.querySelectorAll('#pane-deadlines-list .row').length`
	var count int
	run(t, ctx, chromedp.Evaluate(n, &count),
		clickCommand(`#view-deadlines .commandbar [data-command="deadline.remindAll"]`), chromedp.WaitVisible(`.dialog textarea`, chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector('.dialog .primary').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "every reminder sent", fmt.Sprintf(`document.body.textContent.includes('%d of %d done.')`, count, count), 60*time.Second)
	eventually(t, ctx, "the reminder on the docket", `document.querySelector('#pane-deadlines-reading').textContent.includes('Reminder issued')`, 5*time.Second)
	// Alt+J opens the next case in the list.
	selected := `[...document.querySelectorAll('#pane-deadlines-list .row')].findIndex(r => r.getAttribute('aria-selected') === 'true')`
	run(t, ctx, chromedp.KeyEvent("j", chromedp.KeyModifiers(1)))
	eventually(t, ctx, "the next case", selected+` === 1`, 3*time.Second)
}

func TestSetTaskAsideAndGoOn(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "queues")
	row := func(i int) string {
		return fmt.Sprintf(`document.querySelectorAll('#pane-queues-list .row')[%d]`, i)
	}
	eventually(t, ctx, "tasks", row(1)+` !== undefined`, 5*time.Second)
	var first string
	run(t, ctx, chromedp.Evaluate(row(0)+`.dispatchEvent(new MouseEvent('click', { bubbles: true })), `+row(0)+`.dataset.id`, &first))
	eventually(t, ctx, "the task", `!!document.querySelector('#pane-queues-reading [data-command="task.pause"][aria-disabled="false"]') && !!document.querySelector('#pane-queues-reading [data-command="task.resume"][aria-disabled="true"]')`, 5*time.Second)
	run(t, ctx, clickCommand(`#pane-queues-reading [data-command="task.pause"]`), chromedp.WaitVisible(`.dialog input[type="date"]`, chromedp.ByQuery))
	// T is today, W a week later, Shift+W a week earlier, E the month's end.
	date := `document.querySelector('.dialog input[type="date"]').value`
	press := func(k string, mods ...chromedp.KeyOption) string {
		var v string
		run(t, ctx, chromedp.KeyEvent(k, mods...), chromedp.Evaluate(date, &v))
		return v
	}
	run(t, ctx, chromedp.Focus(`.dialog input[type="date"]`, chromedp.ByQuery))
	parse := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatalf("date %q", s)
		}
		return d
	}
	today := parse(press("t"))
	if got := parse(press("w")); !got.Equal(today.AddDate(0, 0, 7)) {
		t.Errorf("W: %s after %s", got, today)
	}
	if got := parse(press("e")); got.AddDate(0, 0, 1).Day() != 1 {
		t.Errorf("E: %s", got)
	}
	run(t, ctx, chromedp.KeyEvent("t"), chromedp.KeyEvent("w"))
	axeScan(t, ctx, "Set aside", ".dialog")
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.dialog [type="submit"], .dialog .primary')][0].dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))`, nil))
	last := `[...document.querySelectorAll('#pane-queues-list .row')].at(-1)`
	eventually(t, ctx, "last, under Set aside", fmt.Sprintf(`%s.dataset.id === %q && [...document.querySelectorAll('#pane-queues-list .group-label')].at(-1).textContent === 'Set aside'`, last, first), 5*time.Second)
	eventually(t, ctx, "the task says so", `/^Set aside until/.test(document.querySelector('#pane-queues-reading .attention')?.textContent || '')`, 5*time.Second)
	axeScan(t, ctx, "A task set aside", "#view-queues")
	shot(t, ctx, "glance-aside")
	// Next goes round the list and passes over it.
	var ids, visited []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#pane-queues-list .row')].map(r => r.dataset.id)`, &ids))
	for range len(ids) {
		var at string
		run(t, ctx, chromedp.KeyEvent("j", chromedp.KeyModifiers(1)), chromedp.Evaluate(`document.querySelector('#pane-queues-list [aria-selected="true"]').dataset.id`, &at))
		visited = append(visited, at)
	}
	for _, id := range visited {
		if id == first {
			t.Errorf("Next opened the task set aside: %v", visited)
		}
	}
}

func TestHearingBenchAndFilters(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, danielID)
	openView(t, ctx, "hearings")
	pick := func(label, value string) chromedp.Action {
		return chromedp.Evaluate(fmt.Sprintf(`(() => { const s = [...document.querySelectorAll('#pane-hearings-calendars .list-filters label')].find(l => l.textContent.startsWith(%q)).querySelector('select'); s.value = %q; s.dispatchEvent(new Event('change', { bubbles: true })); return s.value; })()`, label, value), nil)
	}
	calendars := `document.querySelectorAll('#pane-hearings-calendars svg .nav-item, #pane-hearings-calendars svg [role="option"], #pane-hearings-calendars svg [role="treeitem"]').length`
	eventually(t, ctx, "every calendar", calendars+` === 3 && document.querySelectorAll('.list-filters select option[value="Dept. 9"]').length === 1`, 5*time.Second)
	run(t, ctx, pick("Courtroom", "Dept. 9"))
	eventually(t, ctx, "one courtroom's calendars", calendars+` < 3 && `+calendars+` > 0`, 5*time.Second)
	// Every hearing still scheduled is continued with one form.
	run(t, ctx, clickCommand(`#view-hearings .commandbar [data-command="hearing.continueAll"], #view-hearings [data-command="hearing.continueAll"]`), chromedp.WaitVisible(`.dialog textarea`, chromedp.ByQuery))
	eventually(t, ctx, "how many it is for", `/: 4$/.test([...document.querySelectorAll('.dialog text')].map(n => n.textContent).find(s => s.startsWith('Continue hearings')) || '')`, 2*time.Second)
	run(t, ctx, chromedp.SendKeys(`.dialog textarea`, "Fictional: the judge is ill.", chromedp.ByQuery))
	axeScan(t, ctx, "Continue all", ".dialog")
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.dialog .primary').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "each one sent", `document.body.textContent.includes('4 of 4 done.')`, 8*time.Second)
	openHearing(t, ctx, "h-7")
	eventually(t, ctx, "the case at the bench", `['Parties', 'Latest docket entries'].every(s => !!document.querySelector('#pane-hearings-reading [data-section="' + s + '"]'))`, 5*time.Second)
	axeScan(t, ctx, "A hearing at the bench", "#view-hearings")
	shot(t, ctx, "glance-bench")
}

func openHearing(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	sel := fmt.Sprintf(`document.querySelector('#pane-hearings-list [data-id=%q]')`, id)
	eventually(t, ctx, "hearing "+id, `!!`+sel, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(sel+`.dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
}
