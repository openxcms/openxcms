package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// flashWatch counts the highlights added inside a pane from now on.
func flashWatch(pane string) string {
	return fmt.Sprintf(`(() => { window.__flashes = 0; new MutationObserver(ms => ms.forEach(m => m.addedNodes.forEach(n => {
		if (n.classList && n.classList.contains('flash') && n.closest('#%s')) window.__flashes++;
	}))).observe(document.body, { subtree: true, childList: true }); return true; })()`, pane)
}

// A case open on one user's screen updates when another user dockets an
// entry on it (ADR 0019): the new docket row shows, highlighted, the change
// is announced, and the highlight goes away. The author's own screen updates
// without a highlight.
func TestOpenRecordUpdatesAndFlashes(t *testing.T) {
	base := site(t, true)
	rosa, daniel := browser(t, base, rosaID), browser(t, base, danielID)
	c := judgeChangeCase(t)
	openCase(t, daniel, c)
	openCase(t, rosa, c)
	var ok bool
	row := fmt.Sprintf(`#pane-cases-list .row[data-id=%q]`, c.ID)
	eventually(t, daniel, "the case is in Daniel's list", "!!document.querySelector('"+row+"')", 3*time.Second)
	run(t, daniel, chromedp.Evaluate(flashWatch("pane-cases-reading"), &ok),
		chromedp.Evaluate(`window.__rowFlashes = 0; new MutationObserver(ms => ms.forEach(m => m.addedNodes.forEach(n => {
			if (n.classList && n.classList.contains('flash') && n.closest('`+row+`')) window.__rowFlashes++;
		}))).observe(document.body, { subtree: true, childList: true }); true`, &ok))
	run(t, rosa, chromedp.Evaluate(flashWatch("pane-cases-reading"), &ok))

	entry := "Status report received (fictional live update)."
	run(t, rosa, clickCommand(casesBar+`[data-command="docket.addEntry"]`), chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery))
	run(t, rosa,
		chromedp.SendKeys(`.dialog-form textarea`, entry, chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery),
	)
	eventually(t, rosa, "the author sees the entry", paneHas(reading, entry), 5*time.Second)

	// Daniel did nothing, and sees the entry with a highlight on its row.
	eventually(t, daniel, "Daniel sees the entry", paneHas(reading, entry), 3*time.Second)
	eventually(t, daniel, "the new row is highlighted", `window.__flashes > 0 && !!document.querySelector('#pane-cases-reading .flash')`, 2*time.Second)
	eventually(t, daniel, "the list row is highlighted", `window.__rowFlashes > 0`, 2*time.Second)
	eventually(t, daniel, "the change is announced", `document.getElementById('live-updates')?.textContent === 'Updated by another user'`, 2*time.Second)
	axeScan(t, daniel, "case detail while highlighted", "#pane-cases-reading")
	eventually(t, daniel, "the highlight goes away", `!document.querySelector('#pane-cases-reading .flash')`, 4*time.Second)

	var own int
	run(t, rosa, chromedp.Evaluate(`window.__flashes`, &own))
	if own != 0 {
		t.Fatalf("the author's own change was highlighted %d times", own)
	}
}
