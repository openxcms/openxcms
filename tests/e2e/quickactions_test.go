package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

const quickActions = `#pane-dashboard-tiles .tile[aria-label="Quick actions"]`

// actionButtons lists the Quick actions buttons a user sees, in order.
func actionButtons(t *testing.T, ctx context.Context) string {
	t.Helper()
	var labels []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('`+quickActions+` .tile-action')].map(n => n.getAttribute('aria-label'))`, &labels))
	return strings.Join(labels, ",")
}

// The dashboard's Quick actions tile starts everyday processes with one
// click or key, and shows each role only the processes it may start.
func TestDashboardQuickActions(t *testing.T) {
	base := site(t, true)
	rosa := browser(t, base, rosaID)
	eventually(t, rosa, "quick actions", `!!document.querySelector('`+quickActions+` .tile-action')`, 5*time.Second)
	if got := actionButtons(t, rosa); got != "New filing, Alt+N,Open case, Ctrl+O,Review filings,Hearing calendar,Take a payment" {
		t.Fatalf("clerk's quick actions: %s", got)
	}
	axeScan(t, rosa, "quick actions", quickActions)

	// New filing opens the court forms page in a new tab.
	var ok bool
	run(t, rosa, chromedp.Evaluate(`window.__opened = []; window.open = (u) => { window.__opened.push(u); return null; }; true`, &ok))
	run(t, rosa, chromedp.Click(quickActions+` .tile-action[data-command="filing.new"]`, chromedp.ByQuery))
	eventually(t, rosa, "forms page opened", `window.__opened.length === 1 && window.__opened[0] === 'forms/'`, 2*time.Second)

	// By keyboard: Review filings opens the work queues.
	run(t, rosa, chromedp.Focus(quickActions+` .tile-action[data-command="start.review"]`, chromedp.ByQuery), chromedp.KeyEvent("\r"))
	eventually(t, rosa, "work queues", `!document.getElementById('view-queues').hidden`, 3*time.Second)
	for cmd, view := range map[string]string{"start.calendar": "hearings", "start.payment": "payments"} {
		openView(t, rosa, "dashboard")
		run(t, rosa, chromedp.Click(quickActions+` .tile-action[data-command="`+cmd+`"]`, chromedp.ByQuery))
		eventually(t, rosa, view, `!document.getElementById('view-`+view+`').hidden`, 3*time.Second)
	}
	// Open case puts the cursor in the search box.
	openView(t, rosa, "dashboard")
	run(t, rosa, chromedp.Click(quickActions+` .tile-action[data-command="case.open"]`, chromedp.ByQuery))
	eventually(t, rosa, "search focused", `document.activeElement && document.activeElement.id === 'search'`, 2*time.Second)

	// The examiner may not file or take payments.
	daniel := browser(t, base, danielID)
	eventually(t, daniel, "examiner's quick actions", `!!document.querySelector('`+quickActions+` .tile-action')`, 5*time.Second)
	if got := actionButtons(t, daniel); got != "Open case, Ctrl+O,Review filings,Hearing calendar" {
		t.Fatalf("examiner's quick actions: %s", got)
	}
}

// Cases has New filing beside its search box, for the roles that may file.
func TestCasesBarHasNewFiling(t *testing.T) {
	base := site(t, true)
	btn := `#view-cases .commandbar .cmd-btn[data-command="filing.new"]`
	rosa := browser(t, base, rosaID)
	openView(t, rosa, "cases")
	var shown bool
	run(t, rosa, chromedp.Evaluate(`(() => { const b = document.querySelector('`+btn+`'); return !!b && !b.hasAttribute('hidden') && b.getAttribute('aria-disabled') === 'false' && b.getBoundingClientRect().width > 0; })()`, &shown))
	if !shown {
		t.Fatal("the clerk has no New filing in the Cases bar")
	}
	axeScan(t, rosa, "cases bar", "#view-cases .commandbar")
	var ok bool
	run(t, rosa, chromedp.Evaluate(`window.__opened = []; window.open = (u) => { window.__opened.push(u); return null; }; true`, &ok),
		chromedp.Focus(btn, chromedp.ByQuery), chromedp.KeyEvent("\r"))
	eventually(t, rosa, "forms page opened", `window.__opened[0] === 'forms/'`, 2*time.Second)

	daniel := browser(t, base, danielID)
	openView(t, daniel, "cases")
	run(t, daniel, chromedp.Evaluate(`(() => { const b = document.querySelector('`+btn+`'); return !!b && !b.hasAttribute('hidden'); })()`, &shown))
	if shown {
		t.Fatal("the examiner sees New filing")
	}
}
