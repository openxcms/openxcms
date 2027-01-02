package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/devdata"
)

// publicCase is a recent public case with parties and hearings.
func publicCase(t *testing.T) *devdata.PublicCase {
	t.Helper()
	for _, c := range data.Public(devdata.DefaultPublicPolicy).Cases {
		if len(c.Hearings) > 0 && len(c.Parties) > 1 {
			return c
		}
	}
	t.Fatal("no public case with hearings")
	return nil
}

func jsString(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestPortalSearchSuggestionsAndRecords(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.Navigate(base+"/workspace/portal/"),
		chromedp.WaitVisible(`body.home #q`, chromedp.ByQuery),
	)
	axeScan(t, ctx, "portal home", "body")
	// The court's name is centered with the box; OPEN x CMS is only in the footer.
	var layout string
	run(t, ctx, chromedp.Evaluate(`(() => {
	  const n = document.getElementById('portal-name').getBoundingClientRect(), q = document.getElementById('q').getBoundingClientRect();
	  const mid = innerWidth / 2;
	  return [Math.abs(n.left + n.width / 2 - mid) < 20, Math.abs(q.left + q.width / 2 - mid) < 60, n.top > 100,
	    document.activeElement.id, document.querySelector('header').textContent.includes('OPEN x CMS'),
	    document.querySelector('footer').textContent.includes('OPEN x CMS')].join(',');
	})()`, &layout))
	if layout != "true,true,true,q,false,true" {
		t.Fatalf("home layout: %s", layout)
	}

	// Suggestions on every keypress; arrows choose, Enter opens the record full page.
	c := publicCase(t)
	run(t, ctx, chromedp.SendKeys(`#q`, c.Number[:7], chromedp.ByQuery))
	eventually(t, ctx, "suggestions", `!document.getElementById('suggest').hidden && document.querySelectorAll('#suggest [role=option]').length > 0`, 3*time.Second)
	run(t, ctx, chromedp.SendKeys(`#q`, c.Number[7:], chromedp.ByQuery))
	eventually(t, ctx, "the case first", `document.getElementById('suggest').dataset.query === '`+c.Number+`' && (document.querySelector('#suggest [role=option] .s-sub') || {}).textContent?.startsWith('`+c.Number+`')`, 3*time.Second)
	axeScan(t, ctx, "portal suggestions", "header")
	run(t, ctx, chromedp.KeyEvent(kb.ArrowDown))
	eventually(t, ctx, "first option active", `document.getElementById('q').getAttribute('aria-activedescendant') === 'suggest-0'`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent("\r"))
	eventually(t, ctx, "case page", `location.search === '?case=`+c.ID+`' && document.body.classList.contains('top') && (document.getElementById('record-title') || {}).textContent === `+jsString(c.Caption), 5*time.Second)
	axeScan(t, ctx, "portal case", "body")
	// The search box moved to the top.
	var top float64
	run(t, ctx, chromedp.Evaluate(`document.getElementById('q').getBoundingClientRect().top`, &top))
	if top > 60 {
		t.Fatalf("search box at %v on a record page", top)
	}

	// From the case to a party and back to a hearing.
	run(t, ctx, chromedp.Click(`.record table a[href*="?party="]`, chromedp.ByQuery))
	eventually(t, ctx, "party page", `location.search.startsWith('?party=') && document.querySelectorAll('.record tbody tr').length > 0`, 5*time.Second)
	axeScan(t, ctx, "portal party", "main")
	run(t, ctx, chromedp.Click(`.record tbody a[href*="?case="]`, chromedp.ByQuery))
	eventually(t, ctx, "case page again", `location.search.startsWith('?case=') && !!document.querySelector('.record h2')`, 5*time.Second)
	if len(c.Hearings) > 0 {
		run(t, ctx, chromedp.Navigate(base+"/workspace/portal/?case="+c.ID))
		eventually(t, ctx, "hearing link", `!!document.querySelector('a[href*="?hearing="]')`, 5*time.Second)
		run(t, ctx, chromedp.Click(`a[href*="?hearing="]`, chromedp.ByQuery))
		eventually(t, ctx, "hearing page", `location.search.startsWith('?hearing=') && document.querySelector('.facts').textContent.includes('Courtroom')`, 5*time.Second)
		axeScan(t, ctx, "portal hearing", "main")
	}
}

func TestPortalResultsAndProtectiveOrder(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.Navigate(base+"/workspace/portal/"),
		chromedp.WaitVisible(`body.home #q`, chromedp.ByQuery),
		chromedp.SendKeys(`#q`, "garcia", chromedp.ByQuery),
		chromedp.Click(`#search-form button[type=submit]`, chromedp.ByQuery),
	)
	eventually(t, ctx, "results page", `location.search === '?q=garcia' && document.querySelectorAll('.result').length > 5 && document.getElementById('q').value === 'garcia'`, 5*time.Second)
	axeScan(t, ctx, "portal results", "body")

	// A restricted case is not found, and nothing says it exists.
	var family string
	for _, c := range data.Cases {
		if c.Practice == "family" {
			family = c.Number
			break
		}
	}
	run(t, ctx, chromedp.Navigate(base+"/workspace/portal/?q="+family))
	eventually(t, ctx, "no results", `document.querySelectorAll('.result').length === 0 && document.querySelector('main').textContent.includes('No public records match')`, 5*time.Second)
	var text string
	run(t, ctx, chromedp.Text(`main`, &text, chromedp.ByQuery))
	for _, c := range data.Cases {
		if c.Number == family && strings.Contains(text, c.Caption) {
			t.Fatalf("restricted case shown: %s", text)
		}
	}

	// A protective order shows its status only.
	o := data.ProtectiveOrders[0]
	run(t, ctx, chromedp.Navigate(base+"/workspace/portal/"), chromedp.WaitVisible(`body.home #q`, chromedp.ByQuery), chromedp.SendKeys(`#q`, o.Number, chromedp.ByQuery))
	eventually(t, ctx, "order suggested", `(document.querySelector('#suggest .s-title') || {}).textContent === '`+o.Number+`'`, 3*time.Second)
	run(t, ctx, chromedp.Click(`#suggest [role=option]`, chromedp.ByQuery))
	eventually(t, ctx, "order page", `location.search === '?po=`+o.Number+`' && document.querySelector('.record .notice') !== null`, 5*time.Second)
	run(t, ctx, chromedp.Text(`main`, &text, chromedp.ByQuery))
	for _, c := range data.Cases {
		if c.ID == o.CaseID {
			for _, leak := range []string{c.Number, c.Caption} {
				if strings.Contains(text, leak) {
					t.Fatalf("protective order page shows %q", leak)
				}
			}
		}
	}
	axeScan(t, ctx, "portal protective order", "main")

	// An unknown record says so.
	run(t, ctx, chromedp.Navigate(base+"/workspace/portal/?case=no-such-case"))
	eventually(t, ctx, "not found", `(document.getElementById('record-title') || {}).textContent === 'Record not found'`, 5*time.Second)
}

func TestPortalAdvancedSearch(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.Navigate(base+"/workspace/portal/"),
		chromedp.WaitVisible(`body.home .advanced-link`, chromedp.ByQuery),
		chromedp.Click(`.advanced-link`, chromedp.ByQuery),
	)
	eventually(t, ctx, "advanced page", `location.pathname === '/workspace/portal/advanced/' && document.querySelectorAll('#a-county option').length > 5`, 5*time.Second)
	var types string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#a-type option')].map(o => o.textContent).join(',')`, &types))
	if types != "Case,Party,Hearing,PO #" {
		t.Fatalf("search by: %s", types)
	}
	axeScan(t, ctx, "advanced search", "body")

	// Nothing entered: an error, not a search.
	run(t, ctx, chromedp.Click(`#advanced-form button[type=submit]`, chromedp.ByQuery))
	eventually(t, ctx, "criteria error", `!document.getElementById('a-error').hidden && location.search === ''`, 2*time.Second)

	// Cases filed in Harrow County in 2025, by keyboard where it matters.
	run(t, ctx,
		chromedp.SetValue(`#a-from`, "2025-01-01", chromedp.ByQuery),
		chromedp.SetValue(`#a-to`, "2025-12-31", chromedp.ByQuery),
		chromedp.SetValue(`#a-county`, "Harrow", chromedp.ByQuery),
		chromedp.Focus(`#a-q`, chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
	)
	eventually(t, ctx, "results", `location.search.includes('county=Harrow') && !location.search.includes('q=') && document.querySelectorAll('main tbody tr').length > 0`, 5*time.Second)
	var rows []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('main tbody tr')].map(r => r.cells[4].textContent + '|' + r.cells[5].textContent)`, &rows))
	for _, r := range rows {
		if !strings.HasSuffix(r, "|Harrow County") || !strings.Contains(r, "2025") {
			t.Fatalf("row outside the filters: %s", r)
		}
	}
	// The form keeps the search; the results link to full records.
	var county string
	run(t, ctx, chromedp.Evaluate(`document.getElementById('a-county').value`, &county))
	if county != "Harrow" {
		t.Fatalf("county %q after search", county)
	}
	axeScan(t, ctx, "advanced results", "body")
	run(t, ctx, chromedp.Click(`main tbody a`, chromedp.ByQuery))
	eventually(t, ctx, "case from advanced search", `location.pathname === '/workspace/portal/' && location.search.startsWith('?case=') && !!document.getElementById('record-title')`, 5*time.Second)

	// PO # searches protective orders.
	run(t, ctx, chromedp.Navigate(base+"/workspace/portal/advanced/?type=po&q="+data.ProtectiveOrders[0].Number))
	eventually(t, ctx, "order found", `document.querySelector('main tbody tr td') && document.querySelector('main tbody tr td').textContent === '`+data.ProtectiveOrders[0].Number+`'`, 5*time.Second)
}

// A case with a hearing ahead leads with the next date and a calendar file.
func TestPortalNextCourtDate(t *testing.T) {
	base := site(t, true)
	var c *devdata.PublicCase
	var at time.Time
	for _, x := range data.Public(devdata.DefaultPublicPolicy).Cases {
		for _, h := range x.Hearings {
			start, err := time.Parse(time.RFC3339, h.Start)
			if err == nil && h.Status == "Scheduled" && start.After(time.Now().Add(time.Hour)) && (c == nil || x == c && start.Before(at)) {
				c, at = x, start
			}
		}
	}
	if c == nil {
		t.Skip("no public case with a hearing ahead")
	}
	ctx := browser(t, base, rosaID)
	run(t, ctx, chromedp.Navigate(base+"/workspace/portal/?case="+c.ID))
	eventually(t, ctx, "the next date", `!!document.querySelector('.next-date a[download="court-date.ics"]')`, 5*time.Second)
	var ics string
	run(t, ctx, chromedp.Evaluate(`decodeURIComponent(document.querySelector('.next-date a').href.split(',').slice(1).join(','))`, &ics))
	for _, want := range []string{"BEGIN:VEVENT\r\n", "DTSTART:" + at.UTC().Format("20060102T150405Z") + "\r\n", c.Number, "END:VCALENDAR\r\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("calendar file lacks %q:\n%s", want, ics)
		}
	}
	axeScan(t, ctx, "portal case with a next date", "body")
	shot(t, ctx, "portal-next")
}
