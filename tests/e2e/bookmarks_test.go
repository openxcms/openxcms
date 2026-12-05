package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// bookmarkButton is the Bookmark button among a record's actions.
func bookmarkButton(pane string) string {
	return `#` + pane + ` .detail-actions [data-command="record.bookmark"]`
}

// wantBookmark waits for a record's Bookmark button to show on or off: an
// outlined ribbon, not pressed, or a filled ribbon, pressed.
func wantBookmark(t *testing.T, ctx context.Context, pane string, on bool) {
	t.Helper()
	icon := "#i-bookmark"
	if on {
		icon = "#i-bookmarkFilled"
	}
	eventually(t, ctx, fmt.Sprintf("%s bookmark %t", pane, on), fmt.Sprintf(`(() => { const n = document.querySelector('%s');
		return !!n && n.getAttribute('aria-pressed') === '%t' && n.querySelector('use').getAttribute('href') === '%s'; })()`, bookmarkButton(pane), on, icon), 3*time.Second)
}

// openFirstRow opens a view and selects its list's first row, returning its
// id, once the record's actions are drawn.
func openFirstRow(t *testing.T, ctx context.Context, view string) string {
	t.Helper()
	openView(t, ctx, view)
	sel := fmt.Sprintf(`#pane-%s-list .row`, view)
	run(t, ctx, chromedp.WaitVisible(sel, chromedp.ByQuery))
	var id string
	run(t, ctx, chromedp.AttributeValue(sel, "data-id", &id, nil, chromedp.ByQuery), chromedp.Click(sel, chromedp.ByQuery))
	eventually(t, ctx, view+" detail", fmt.Sprintf(`!!document.querySelector('#pane-%s-reading .detail-actions .cmd-btn')`, view), 5*time.Second)
	return id
}

// bookmarkTile reads the Bookmarks tile: each line as "heading" or
// "  item" (indented under its heading).
const bookmarkTile = `(() => { const tile = document.querySelector('.tile[aria-label="Bookmarks"]'); if (!tile) return null;
	return [...tile.querySelectorAll('.tile-group, .tile-row, .empty')].map(n => n.classList.contains('tile-group') ? n.textContent
		: n.classList.contains('empty') ? '(' + n.textContent + ')'
		: (n.getAttribute('transform').startsWith('translate(16,') ? '  ' : '') + n.querySelector('.tile-primary').textContent); })()`

func tileLines(t *testing.T, ctx context.Context) string {
	t.Helper()
	var lines []string
	run(t, ctx, chromedp.Evaluate(bookmarkTile, &lines))
	return strings.Join(lines, "\n")
}

// A clerk bookmarks a case, a party, and a hearing from their actions. Each
// Bookmark button's ribbon turns from outlined to filled. The dashboard's
// Bookmarks tile lists them under a heading for each kind, indented; they
// persist, open their record, and are the clerk's own.
func TestBookmarksFromDetailsToDashboard(t *testing.T) {
	base := site(t, true)
	rosa := browser(t, base, rosaID)
	c := judgeChangeCase(t)

	// Case details: off, then on with a click.
	openCase(t, rosa, c)
	wantBookmark(t, rosa, "pane-cases-reading", false)
	axeScan(t, rosa, "case detail with its bookmark", "#pane-cases-reading")
	const titleTop = `document.querySelector('#pane-cases-reading .detail-title').getBoundingClientRect().top`
	var before, after float64
	run(t, rosa, chromedp.Evaluate(titleTop, &before), clickCommand(bookmarkButton("pane-cases-reading")))
	wantBookmark(t, rosa, "pane-cases-reading", true)
	if run(t, rosa, chromedp.Evaluate(titleTop, &after)); after != before {
		t.Fatalf("the detail scrolled when the bookmark turned on: title from %v to %v", before, after)
	}

	// Party details, from the keyboard; hearing details.
	openFirstRow(t, rosa, "parties")
	wantBookmark(t, rosa, "pane-parties-reading", false)
	run(t, rosa, chromedp.Evaluate(`document.querySelector('`+bookmarkButton("pane-parties-reading")+`').focus()`, nil), chromedp.KeyEvent(" "))
	wantBookmark(t, rosa, "pane-parties-reading", true)
	var focused bool
	run(t, rosa, chromedp.Evaluate(`document.activeElement?.dataset?.command === 'record.bookmark'`, &focused))
	if !focused {
		t.Fatal("the Bookmark button lost focus when it turned on")
	}
	hearing := openFirstRow(t, rosa, "hearings")
	run(t, rosa, clickCommand(bookmarkButton("pane-hearings-reading")))
	wantBookmark(t, rosa, "pane-hearings-reading", true)

	// The dashboard groups them by kind, items indented under each heading.
	openView(t, rosa, "dashboard")
	eventually(t, rosa, "three bookmarks", `(`+bookmarkTile+`)?.filter(l => l.startsWith('  ')).length === 3`, 3*time.Second)
	lines := tileLines(t, rosa)
	want := "Case\n  " + c.Number + " · " + c.Caption + "\nParty\n  "
	if !strings.HasPrefix(lines, want) || !strings.Contains(lines, "\nHearing\n  ") {
		t.Fatalf("Bookmarks tile:\n%s", lines)
	}
	axeScan(t, rosa, "dashboard with bookmarks", "#view-dashboard")

	// They persist: a new page load shows them, and the case is still marked.
	run(t, rosa, chromedp.Reload(), chromedp.WaitVisible(`#view-dashboard .tile-row`, chromedp.ByQuery))
	eventually(t, rosa, "bookmarks after reload", `(`+bookmarkTile+`)?.filter(l => l.startsWith('  ')).length === 3`, 3*time.Second)

	// A bookmark opens its record; the hearing's toggle is on there.
	run(t, rosa, chromedp.Evaluate(`[...document.querySelectorAll('.tile[aria-label="Bookmarks"] .tile-row')].pop().dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, rosa, "hearing opened", fmt.Sprintf(`!document.getElementById('view-hearings').hidden && document.querySelector('#pane-hearings-list .row[aria-selected="true"]')?.dataset.id === %q`, hearing), 5*time.Second)
	wantBookmark(t, rosa, "pane-hearings-reading", true)

	// Turning one off removes it from the tile.
	run(t, rosa, clickCommand(bookmarkButton("pane-hearings-reading")))
	wantBookmark(t, rosa, "pane-hearings-reading", false)
	openView(t, rosa, "dashboard")
	eventually(t, rosa, "hearing removed", `(`+bookmarkTile+`)?.filter(l => l.startsWith('  ')).length === 2`, 3*time.Second)
	if lines := tileLines(t, rosa); strings.Contains(lines, "Hearing") {
		t.Fatalf("Bookmarks tile after removal:\n%s", lines)
	}

	// Another user's dashboard has none of them.
	daniel := browser(t, base, danielID)
	eventually(t, daniel, "Daniel's empty Bookmarks tile", `(`+bookmarkTile+`)?.join() === '(No bookmarks yet)'`, 3*time.Second)
	openCase(t, daniel, c)
	wantBookmark(t, daniel, "pane-cases-reading", false)
}

// The Bookmark button sits right after Flag in a record's actions. A click
// turns the bookmark on (a filled ribbon, pressed) and a second click turns
// it off; so do Enter and Space, and the button keeps focus.
func TestBookmarkButtonBesideFlag(t *testing.T) {
	base := site(t, true)
	rosa := browser(t, base, rosaID)
	c := judgeChangeCase(t)
	openCase(t, rosa, c)
	const pane = "pane-cases-reading"
	button := bookmarkButton(pane)
	wantBookmark(t, rosa, pane, false)
	var afterFlag bool
	run(t, rosa, chromedp.Evaluate(`document.querySelector('`+button+`').previousElementSibling?.dataset.command === 'flag.case'`, &afterFlag))
	if !afterFlag {
		t.Fatal("Bookmark does not follow Flag")
	}

	run(t, rosa, clickCommand(button))
	wantBookmark(t, rosa, pane, true)
	axeScan(t, rosa, "case detail with the Bookmark button pressed", "#view-cases")
	run(t, rosa, clickCommand(button))
	wantBookmark(t, rosa, pane, false)

	focus := chromedp.Evaluate(`document.querySelector('`+button+`').focus()`, nil)
	run(t, rosa, focus, chromedp.KeyEvent("\r"))
	wantBookmark(t, rosa, pane, true)
	run(t, rosa, focus, chromedp.KeyEvent(" "))
	wantBookmark(t, rosa, pane, false)
	var focused bool
	run(t, rosa, chromedp.Evaluate(`document.activeElement?.dataset?.command === 'record.bookmark'`, &focused))
	if !focused {
		t.Fatal("the Bookmark button lost focus")
	}
}
