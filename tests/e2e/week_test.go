package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// fixtureWeek is the week of the preview calendar's hearings (16 March 2027).
const fixtureWeek = "2027-03-15"

// TestHearingWeekGrid: the Hearing week view lays the week's hearings on a
// grid, moves between weeks, is used from the keyboard, and passes axe.
func TestHearingWeekGrid(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "week")
	title := `document.querySelector('#pane-week-list .pane-title')?.textContent || ''`
	// The grid opens on this week; step to the fixture's week.
	la, _ := time.LoadLocation("America/Los_Angeles")
	now := time.Now().In(la)
	monday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monday = monday.AddDate(0, 0, -((int(monday.Weekday()) + 6) % 7))
	target, _ := time.Parse(time.DateOnly, fixtureWeek)
	weeks := int(target.Sub(monday).Hours() / (24 * 7))
	button := `[data-id="cal-nav-1"]`
	if weeks < 0 {
		button, weeks = `[data-id="cal-nav--1"]`, -weeks
	}
	for i := 0; i < weeks; i++ {
		var before string
		run(t, ctx, chromedp.Evaluate(title, &before), clickCommand(`#pane-week-list `+button))
		eventually(t, ctx, "the next week drawn", fmt.Sprintf(`(%s) !== %q && !!document.querySelector('#pane-week-list .pane-title')`, title, before), 5*time.Second)
	}
	eventually(t, ctx, "16 March's four hearings", `document.querySelectorAll('#pane-week-list .cal-item').length === 4`, 5*time.Second)
	var label string
	run(t, ctx, chromedp.Evaluate(title, &label))
	if !strings.Contains(label, "2027") {
		t.Fatalf("grid title %q", label)
	}
	// Items are options in time order; the arrow keys move between them and select.
	run(t, ctx, chromedp.Focus(`#pane-week-list .cal-item[tabindex="0"]`, chromedp.ByQuery), chromedp.KeyEvent(kb.ArrowDown))
	eventually(t, ctx, "second hearing focused", `document.activeElement.matches('#pane-week-list .cal-item') && [...document.querySelectorAll('#pane-week-list .cal-item')].indexOf(document.activeElement) === 1`, 2*time.Second)
	eventually(t, ctx, "its detail shown", `document.activeElement.getAttribute('aria-selected') === 'true' && !!document.querySelector('#pane-week-reading .detail-title')`, 3*time.Second)
	var aria string
	run(t, ctx, chromedp.Evaluate(`document.activeElement.getAttribute('aria-label')`, &aria))
	if !strings.Contains(aria, "2027") {
		t.Errorf("an item's accessible name lacks its time: %q", aria)
	}
	axeScan(t, ctx, "Hearing week", "#view-week")
	// Without room for the week's columns the hearings are a list by day.
	resize(t, ctx, 320, 640)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#view-week .pane-back:not([hidden]) button')?.click()`, nil))
	eventually(t, ctx, "the week as a list", `document.querySelectorAll('#pane-week-list.current .cal-item').length === 4 && !document.querySelector('#pane-week-list .cal-line') && document.querySelectorAll('#pane-week-list .cal-day').length === 1`, 3*time.Second)
	var cut []string
	run(t, ctx, chromedp.Evaluate(outside, &cut))
	if len(cut) > 0 {
		t.Errorf("the week's list: %v", cut)
	}
	axeScan(t, ctx, "Hearing week as a list", "html")
	shot(t, ctx, "week-agenda")
	resize(t, ctx, 1440, 900)
	// Back to this week.
	run(t, ctx, clickCommand(`#pane-week-list [data-id="cal-nav-0"]`))
	eventually(t, ctx, "this week again", fmt.Sprintf(`(%s) !== %q`, title, label), 5*time.Second)
	if weeks != 0 { // this week has no fixture hearings: the empty grid passes axe too
		axeScan(t, ctx, "An empty Hearing week", "#view-week")
	}
}

// TestLightTheme: a user switches to the light theme from the View menu;
// the browser keeps it across a reload, and it passes axe.
func TestLightTheme(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	theme := `document.documentElement.dataset.theme`
	var got string
	run(t, ctx, chromedp.Evaluate(theme, &got))
	if got != "dark" {
		t.Fatalf("the spec's theme is dark, the page has %q", got)
	}
	run(t, ctx, clickCommand(`.menu-item[data-command="app.theme"]`))
	eventually(t, ctx, "light theme", theme+` === 'light' && getComputedStyle(document.documentElement).getPropertyValue('--reading-bg').trim() === '#ffffff'`, 2*time.Second)
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(`#view-dashboard .tile-row`, chromedp.ByQuery))
	eventually(t, ctx, "light theme kept", theme+` === 'light'`, 2*time.Second)
	axeScan(t, ctx, "Dashboard in the light theme", "#view-dashboard")
	openView(t, ctx, "cases")
	axeScan(t, ctx, "Cases in the light theme", "#view-cases")
	run(t, ctx, clickCommand(`.menu-item[data-command="app.theme"]`))
	eventually(t, ctx, "dark again", theme+` === 'dark'`, 2*time.Second)
}

// TestRailThemeToggle: the theme toggle sits at the bottom of the rail,
// directly above Settings, and switches between dark and light. The demo
// start page and the public portal follow the choice, so the light theme
// is light everywhere, and pass axe in it.
func TestRailThemeToggle(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	theme := `document.documentElement.dataset.theme`
	var order []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.rail-bottom .rail-item')].map(n => n.dataset.railId)`, &order))
	if strings.Join(order, ",") != "theme,settings" {
		t.Fatalf("rail bottom = %v, want the theme toggle above settings", order)
	}
	eventually(t, ctx, "dark by default", theme+` === 'dark'`, 2*time.Second)
	run(t, ctx, clickCommand(`.rail-item[data-rail-id="theme"]`))
	eventually(t, ctx, "light theme", theme+` === 'light' && localStorage.getItem('openxcms.theme') === 'light'`, 2*time.Second)
	bg := `getComputedStyle(document.body).backgroundColor`
	for _, page := range []struct{ path, ready string }{{"/try/", ".tiles"}, {"/workspace/portal/", "#q"}} {
		run(t, ctx, chromedp.Navigate(base+page.path), chromedp.WaitVisible(page.ready, chromedp.ByQuery))
		eventually(t, ctx, page.path+" light", theme+` === 'light' && ['rgb(255, 255, 255)', 'rgb(248, 248, 250)'].includes(`+bg+`)`, 2*time.Second)
		axeScan(t, ctx, page.path+" in the light theme", "body")
	}
	run(t, ctx, chromedp.Navigate(base+"/workspace/"), chromedp.WaitVisible(`#view-dashboard .tile-row`, chromedp.ByQuery))
	run(t, ctx, clickCommand(`.rail-item[data-rail-id="theme"]`))
	eventually(t, ctx, "dark again", theme+` === 'dark'`, 2*time.Second)
	run(t, ctx, chromedp.Navigate(base+"/try/"), chromedp.WaitVisible(".tiles", chromedp.ByQuery))
	eventually(t, ctx, "/try/ dark again", theme+` === 'dark' && `+bg+` === 'rgb(25, 25, 27)'`, 2*time.Second)
}

// TestFileAnAccountOpensThePacketFilledIn: the workspace's File an account
// opens the account packet with the selected case's number, and the forms
// page fills it in.
func TestFileAnAccountOpensThePacketFilledIn(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID, `window.__opened = []; window.open = (url) => { window.__opened.push(url); return null; };`)
	openView(t, ctx, "cases")
	run(t, ctx, chromedp.Click(`#pane-cases-list .row`, chromedp.ByQuery))
	eventually(t, ctx, "File an account enabled", `document.querySelector('#pane-cases-reading [data-command="filing.account"]')?.getAttribute('aria-disabled') === 'false'`, 5*time.Second)
	// A case has many actions; they wrap inside the pane rather than run past its edge.
	var outside []string
	run(t, ctx, chromedp.Evaluate(`(() => { const p = document.querySelector('#pane-cases-reading').getBoundingClientRect(); return [...document.querySelectorAll('#pane-cases-reading .detail-actions .cmd-btn')].filter(b => { const r = b.getBoundingClientRect(); return r.right > p.right || r.left < p.left; }).map(b => b.dataset.command); })()`, &outside))
	if len(outside) > 0 {
		t.Errorf("case actions outside the pane: %v", outside)
	}
	run(t, ctx, clickCommand(`#pane-cases-reading [data-command="filing.account"]`))
	var opened []string
	run(t, ctx, chromedp.Evaluate(`window.__opened`, &opened))
	if len(opened) != 1 || !strings.HasPrefix(opened[0], "forms/#packet=GC-ACCOUNT-PACKET&case.number=") {
		t.Fatalf("File an account opened %v", opened)
	}
	// The forms page fills the case number into the packet's case-number fields.
	run(t, ctx, chromedp.Navigate(base+"/workspace/"+opened[0]))
	eventually(t, ctx, "packet open", `document.getElementById('packet-GC-ACCOUNT-PACKET')?.hidden === false`, 5*time.Second)
	want := opened[0][strings.Index(opened[0], "case.number=")+len("case.number="):]
	eventually(t, ctx, "case number filled in", fmt.Sprintf(`[...document.querySelectorAll('#packet-GC-ACCOUNT-PACKET [data-field="case_number"]')].some(e => e.value === decodeURIComponent(%q))`, want), 3*time.Second)
}
