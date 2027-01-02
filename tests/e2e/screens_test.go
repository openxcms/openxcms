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

// The rest of docs/requirements/ui.md: a calendar by month or agenda, a
// start page each user arranges, choosing the rows a command is for, going
// to the field that is missing, and parties in many cases.

func TestCalendarByMonthAndAgenda(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "week")
	eventually(t, ctx, "a week, without a month's cells", `!!document.querySelector('#view-week .cal-line') && !document.querySelector('#view-week .cal-cell')`, 5*time.Second)
	run(t, ctx, chromedp.Focus(`#view-week [data-id="cal-mode-week"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.ArrowRight))
	eventually(t, ctx, "the month, with the choice kept in focus", `document.querySelectorAll('#view-week .cal-cell').length >= 20 && document.activeElement.dataset.id === 'cal-mode-month' && document.activeElement.getAttribute('aria-checked') === 'true'`, 5*time.Second)
	// Step to the fixture's month.
	title := `document.querySelector('#pane-week-list .pane-title').textContent`
	target, _ := time.Parse(time.DateOnly, fixtureWeek)
	for range 48 {
		var at string
		run(t, ctx, chromedp.Evaluate(title, &at))
		if at == target.Format("January 2006") {
			break
		}
		button := `[data-id="cal-nav-1"]`
		if m, err := time.Parse("January 2006", at); err != nil {
			t.Fatalf("title %q", at)
		} else if m.After(target) {
			button = `[data-id="cal-nav--1"]`
		}
		run(t, ctx, clickCommand(`#pane-week-list `+button))
		eventually(t, ctx, "another month", title+` !== '`+at+`'`, 5*time.Second)
	}
	eventually(t, ctx, "the month's hearings, each with a color named in the key", `document.querySelectorAll('#view-week .cal-item').length >= 4 && document.querySelectorAll('#view-week .cal-item .cal-color').length === document.querySelectorAll('#view-week .cal-item').length && document.querySelectorAll('#view-week .cal-key text').length > 1`, 5*time.Second)
	axeScan(t, ctx, "Calendar by month", "#view-week")
	shot(t, ctx, "calendar-month")
	run(t, ctx, chromedp.Focus(`#view-week [data-id="cal-mode-month"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.ArrowRight))
	eventually(t, ctx, "the agenda", `!document.querySelector('#view-week .cal-cell') && document.activeElement.dataset.id === 'cal-mode-agenda'`, 5*time.Second)
	run(t, ctx, chromedp.Reload())
	openView(t, ctx, "week")
	eventually(t, ctx, "the choice is kept", `document.querySelector('#view-week [data-id="cal-mode-agenda"]')?.getAttribute('aria-checked') === 'true'`, 8*time.Second)
	resize(t, ctx, 320, 640)
	var cut []string
	run(t, ctx, chromedp.Sleep(300*time.Millisecond), chromedp.Evaluate(outside, &cut))
	if len(cut) > 0 {
		t.Errorf("the calendar at 320 pixels: %v", cut)
	}
	axeScan(t, ctx, "Agenda at 320 pixels", "html")
}

func TestStartPageArranged(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	order := `[...document.querySelectorAll('#view-dashboard [data-id^="tile-hide-"]')].map(b => b.dataset.id.slice(10))`
	run(t, ctx, chromedp.WaitVisible(`#view-dashboard [data-id="arrange"]`, chromedp.ByQuery), chromedp.Focus(`#view-dashboard [data-id="arrange"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "arranging", order+`.length > 2`, 3*time.Second)
	var before []string
	run(t, ctx, chromedp.Evaluate(order, &before))
	run(t, ctx, chromedp.Focus(`#view-dashboard [data-id="tile-on-`+before[0]+`"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "the first tile is second, and can move on", order+`[1] === '`+before[0]+`' && document.activeElement.dataset.id === 'tile-on-`+before[0]+`'`, 3*time.Second)
	run(t, ctx, chromedp.Focus(`#view-dashboard [data-id="tile-hide-`+before[2]+`"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "one hidden, with a way back", `!`+order+`.includes('`+before[2]+`') && document.activeElement.dataset.id === 'tile-show-`+before[2]+`'`, 3*time.Second)
	axeScan(t, ctx, "Arranging the start page", "#view-dashboard")
	shot(t, ctx, "arrange")
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(`#view-dashboard [data-id="arrange"]`, chromedp.ByQuery))
	run(t, ctx, chromedp.Focus(`#view-dashboard [data-id="arrange"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "the arrangement is kept", order+`[1] === '`+before[0]+`' && !`+order+`.includes('`+before[2]+`')`, 5*time.Second)
	run(t, ctx, chromedp.Focus(`#view-dashboard [data-id="tiles-reset"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "as it was", order+`.join() === '`+join(before)+`'`, 3*time.Second)
	resize(t, ctx, 320, 640)
	var cut []string
	run(t, ctx, chromedp.Sleep(300*time.Millisecond), chromedp.Evaluate(outside, &cut))
	if len(cut) > 0 {
		t.Errorf("arranging at 320 pixels: %v", cut)
	}
}

func join(list []string) string {
	out := ""
	for i, s := range list {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

func TestChooseRowsAndMissingField(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "hearings")
	run(t, ctx, chromedp.WaitVisible(`#pane-hearings-list [role="option"]`, chromedp.ByQuery),
		clickCommand(`#view-hearings .commandbar [data-command="hearing.continueAll"]`), chromedp.WaitVisible(`.dialog [name="eachRows"]`, chromedp.ByQuery))
	eventually(t, ctx, "every hearing chosen", `[...document.querySelectorAll('.dialog [name="eachRows"]')].length > 1 && [...document.querySelectorAll('.dialog [name="eachRows"]')].every(c => c.checked)`, 2*time.Second)

	// Submitting without a reason goes to the reason, and says what is missing.
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.dialog .primary').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "at the missing field", `document.activeElement.name === 'reason' && document.activeElement.getAttribute('aria-invalid') === 'true' && document.querySelector('.dialog .missing').textContent.startsWith('Fill in')`, 2*time.Second)
	axeScan(t, ctx, "A missing field", ".dialog")
	shot(t, ctx, "missing-field")

	run(t, ctx, chromedp.KeyEvent("Fictional: the judge is ill."))
	eventually(t, ctx, "nothing missing", `!document.querySelector('.dialog .missing') && !document.activeElement.hasAttribute('aria-invalid')`, 2*time.Second)

	// One hearing left out: the rest are sent.
	var n int
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.dialog [name="eachRows"]').click(), document.querySelectorAll('.dialog [name="eachRows"]').length`, &n))

	// + and - move a day; N is the next Monday.
	run(t, ctx, chromedp.Focus(`.dialog input[type="date"]`, chromedp.ByQuery), chromedp.KeyEvent("n"))
	eventually(t, ctx, "a Monday", `new Date(document.activeElement.value + 'T00:00:00Z').getUTCDay() === 1`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent("+"), chromedp.KeyEvent("+"), chromedp.KeyEvent("-"))
	eventually(t, ctx, "a Tuesday", `new Date(document.activeElement.value + 'T00:00:00Z').getUTCDay() === 2`, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.dialog input[type="date"]').value = ''`, nil), clickCommand(`.dialog .primary`))
	eventually(t, ctx, "all but one sent", fmt.Sprintf(`document.body.textContent.includes('%d of %d done.')`, n-1, n-1), 10*time.Second)
}

func TestPartiesInManyCases(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "parties")
	run(t, ctx, chromedp.WaitVisible(`#view-parties [data-id="frequent"]`, chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector('#view-parties [data-id="frequent"]').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "the list is chosen", `document.querySelector('#view-parties [data-id="frequent"]').getAttribute('aria-selected') === 'true' || document.querySelector('#view-parties [data-id="frequent"]').getAttribute('aria-current') !== null`, 3*time.Second)
	eventually(t, ctx, "parties listed", `document.querySelectorAll('#pane-parties-list [data-id]').length > 0`, 5*time.Second)
}

// A judge works a session from the hearings: signs for the case shown, and
// goes on to the next. A clerk's outcome takes the text for the docket.
func TestSessionFromOneScreen(t *testing.T) {
	base := site(t, true)
	judge := browser(t, base, celiaID)
	openView(t, judge, "hearings")
	openHearing(t, judge, "h-7")
	run(t, judge, chromedp.WaitVisible(`#pane-hearings-reading [data-command="order.signHearing"]`, chromedp.ByQuery),
		chromedp.Evaluate(`window.opened = []; window.open = u => { opened.push(String(u)); return null; }`, nil),
		clickCommand(`#pane-hearings-reading [data-command="order.signHearing"]`))
	eventually(t, judge, "the order page for this hearing's case", `opened.length === 1 && opened[0].includes('RULING-ORDER-PACKET') && /case\.id=[^&{]+/.test(opened[0])`, 3*time.Second)
	run(t, judge, clickCommand(`#pane-hearings-reading [data-command="go.next"]`))
	eventually(t, judge, "the next hearing", `document.querySelector('#pane-hearings-list [aria-selected="true"]').dataset.id !== 'h-7'`, 3*time.Second)
	axeScan(t, judge, "A session from one screen", "#view-hearings")

	clerk := browser(t, base, rosaID)
	openView(t, clerk, "hearings")
	openHearing(t, clerk, "h-7")
	if !menuHasNot(t, clerk, `#pane-hearings-reading [data-command="order.signHearing"]`) {
		t.Error("a clerk is offered an order to sign")
	}
	run(t, clerk, clickCommand(`#pane-hearings-reading [data-command="hearing.outcome"]`), chromedp.WaitVisible(`.dialog-form [name="docket"]`, chromedp.ByQuery))
	axeScan(t, clerk, "Record an outcome", ".dialog")
	run(t, clerk, chromedp.KeyEvent(kb.Escape))
	eventually(t, clerk, "dialog closed", `!document.querySelector('.dialog-form')`, 2*time.Second)

	// One outcome for several hearings, each its own command.
	var n int
	run(t, clerk, clickCommand(`#view-hearings .commandbar [data-command="hearing.outcomeAll"]`), chromedp.WaitVisible(`.dialog [name="eachRows"]`, chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector('.dialog [name="eachRows"]').click(), document.querySelectorAll('.dialog [name="eachRows"]').length`, &n))
	axeScan(t, clerk, "Record outcomes", ".dialog")
	shot(t, clerk, "outcomes")
	run(t, clerk, chromedp.Evaluate(`(() => { const o = document.querySelector('.dialog [name="outcome"]'); if (o.type === 'radio') o.click(); else o.value = 'held'; })()`, nil), clickCommand(`.dialog .primary`))
	eventually(t, clerk, "one answer for all but the one left out", fmt.Sprintf(`document.body.textContent.includes(' of %d done.')`, n-1), 10*time.Second)
}

func menuHasNot(t *testing.T, ctx context.Context, sel string) bool {
	t.Helper()
	var none bool
	run(t, ctx, chromedp.Evaluate(`!document.querySelector('`+sel+`')`, &none))
	return none
}

// A case with a warrant is marked in the list, and says what is still open
// before it closes. An estate shows its letters.
func TestStandingOrdersInTheWorkspace(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	section := func(s string) string {
		return `!!document.querySelector('#pane-cases-reading [data-section="` + s + `"]')`
	}
	openCase(t, ctx, caseLike(t, func(c devdata.Case) bool { return c.Practice == "probate" && c.State == "Letters issued" }))
	eventually(t, ctx, "the letters", section("Orders, bonds, and letters")+` && document.querySelector('#pane-cases-reading').textContent.includes('Full authority')`, 5*time.Second)
	eventually(t, ctx, "what is open", section("Before closing"), 5*time.Second)
	axeScan(t, ctx, "A case with standing orders", "#view-cases")
	shot(t, ctx, "standing-orders")
	run(t, ctx, chromedp.Click(`#pane-cases-filters .nav-item[data-id="cr"]`, chromedp.ByQuery))
	eventually(t, ctx, "warrants marked in the list", `document.querySelector('#pane-cases-list').innerHTML.includes('arrant')`, 5*time.Second)
	shot(t, ctx, "warrant-flags")
}

// A clerk, whose role has the right, finds a party by address. A judge does
// not.
func TestPartyByAddress(t *testing.T) {
	base := site(t, true)
	atRisk := map[string]bool{}
	for _, c := range data.Cases {
		for _, p := range c.Parties {
			atRisk[p.PartyID] = atRisk[p.PartyID] || c.Confidential || c.Practice == "family"
		}
	}
	var party devdata.Party
	names := map[string]int{}
	for _, p := range data.Parties {
		names[p.Name()]++
	}
	for _, p := range data.Parties {
		if !atRisk[p.ID] && names[p.Name()] == 1 && len(data.CasesOf(p.ID)) > 0 {
			party = p
			break
		}
	}
	for user, want := range map[string]bool{rosaID: true, celiaID: false} {
		ctx := browser(t, base, user)
		run(t, ctx, chromedp.SendKeys(`#search`, devdata.AddressOf(party.ID, 0), chromedp.ByQuery), chromedp.Sleep(700*time.Millisecond))
		if found := `[...document.querySelectorAll('.lookup-row')].some(r => r.textContent.includes('` + party.Name() + `'))`; want {
			eventually(t, ctx, "the party at the address", found, 3*time.Second)
		} else {
			eventually(t, ctx, "nobody at the address", `!`+found, 2*time.Second)
		}
	}
}
