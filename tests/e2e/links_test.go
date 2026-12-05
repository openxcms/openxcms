package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// followLink clicks the record link in a pane whose text is label.
func followLink(t *testing.T, ctx context.Context, pane, label string) {
	t.Helper()
	sel := fmt.Sprintf(`[...document.querySelectorAll('#%s .record-link')].find(n => n.getAttribute('aria-label') === %q)`, pane, label)
	eventually(t, ctx, "link "+label, "!!"+sel, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(sel+`.dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
}

// shows waits until a view is open with title as its detail's title.
func shows(t *testing.T, ctx context.Context, view, title string) {
	t.Helper()
	eventually(t, ctx, view+" shows "+title, fmt.Sprintf(`!document.getElementById('view-%s').hidden && document.querySelector('#pane-%s-reading .detail-title')?.textContent === %q`, view, view, title), 5*time.Second)
}

// A record's detail links to its related records: a case to its parties and
// hearings, a party to its cases, and a hearing, task, or account to its case.
func TestDetailLinksOpenRelatedRecords(t *testing.T) {
	base := site(t, true)
	rosa := browser(t, base, rosaID)
	c := judgeChangeCase(t)

	// Case → party → back to the case, by keyboard.
	openCase(t, rosa, c)
	party := ""
	for _, p := range data.Parties {
		if p.ID == c.Parties[0].PartyID {
			party = p.Name()
		}
	}
	followLink(t, rosa, "pane-cases-reading", party)
	shows(t, rosa, "parties", party)
	axeScan(t, rosa, "party detail with case links", "#pane-parties-reading")
	sel := fmt.Sprintf(`[...document.querySelectorAll('#pane-parties-reading .record-link')].find(n => n.getAttribute('aria-label') === %q)`, c.Caption)
	eventually(t, rosa, "case link", "!!"+sel, 5*time.Second)
	run(t, rosa, chromedp.Evaluate(sel+`.focus()`, nil), chromedp.KeyEvent("\r"))
	shows(t, rosa, "cases", c.Caption)

	// Hearing → its case → back to the hearing.
	openView(t, rosa, "hearings")
	run(t, rosa, chromedp.Click(`#view-hearings .row[data-id="h-7"]`, chromedp.ByQuery))
	shows(t, rosa, "hearings", "Conservatorship of Ines Vartanian")
	followLink(t, rosa, "pane-hearings-reading", "Conservatorship of Ines Vartanian")
	shows(t, rosa, "cases", "Conservatorship of Ines Vartanian")
	followLink(t, rosa, "pane-cases-reading", "Petition for appointment")
	shows(t, rosa, "hearings", "Conservatorship of Ines Vartanian")

	// Task and account → their case.
	openView(t, rosa, "queues")
	run(t, rosa, chromedp.Click(`#view-queues .row[data-id="t-103"]`, chromedp.ByQuery))
	followLink(t, rosa, "pane-queues-reading", "GC-2026-000881")
	shows(t, rosa, "cases", "Conservatorship of Harold Byrne")
	openView(t, rosa, "payments")
	run(t, rosa, chromedp.Click(`#view-payments .row[data-id="a-3"]`, chromedp.ByQuery))
	followLink(t, rosa, "pane-payments-reading", "GC-2026-000881")
	shows(t, rosa, "cases", "Conservatorship of Harold Byrne")

	// A task whose case has no record shows its number as plain text.
	openView(t, rosa, "queues")
	run(t, rosa, chromedp.Click(`#view-queues .row[data-id="t-102"]`, chromedp.ByQuery))
	eventually(t, rosa, "t-102 detail", `document.querySelector('#pane-queues-reading .detail-title')?.textContent === 'Guardianship of Tomas Reyes-Lind'`, 5*time.Second)
	var links int
	run(t, rosa, chromedp.Evaluate(`document.querySelectorAll('#pane-queues-reading .record-link').length`, &links))
	if links != 0 {
		t.Fatalf("t-102 has %d record links, want none", links)
	}
}

// A bookmarked case or party shows a filled ribbon at the right of its row
// in the list, and loses it when the bookmark is removed.
func TestBookmarkedRowsShowTheRibbon(t *testing.T) {
	base := site(t, true)
	rosa := browser(t, base, rosaID)
	for _, view := range []string{"cases", "parties"} {
		id := openFirstRow(t, rosa, view)
		ribbon := fmt.Sprintf(`!!document.querySelector('#pane-%s-list .row[data-id="%s"] use[href="#i-bookmarkFilled"]')`, view, id)
		others := fmt.Sprintf(`document.querySelectorAll('#pane-%s-list .row use[href="#i-bookmarkFilled"]').length`, view)
		eventually(t, rosa, view+" row without a ribbon", "!"+ribbon, 3*time.Second)
		run(t, rosa, clickCommand(bookmarkButton("pane-"+view+"-reading")))
		eventually(t, rosa, view+" row with a ribbon", ribbon+" && "+others+" === 1", 3*time.Second)
		var label string
		run(t, rosa, chromedp.Evaluate(fmt.Sprintf(`document.querySelector('#pane-%s-list .row[data-id="%s"]').getAttribute('aria-label')`, view, id), &label))
		if !strings.Contains(label, "Bookmarked") {
			t.Fatalf("%s row label %q does not say Bookmarked", view, label)
		}
		axeScan(t, rosa, view+" list with a bookmarked row", "#pane-"+view+"-list")
		// It persists across a reload, and goes when the bookmark is removed.
		run(t, rosa, chromedp.Reload())
		openFirstRow(t, rosa, view)
		eventually(t, rosa, view+" ribbon after reload", ribbon, 3*time.Second)
		run(t, rosa, clickCommand(bookmarkButton("pane-"+view+"-reading")))
		eventually(t, rosa, view+" ribbon removed", "!"+ribbon, 3*time.Second)
	}
}
