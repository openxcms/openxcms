package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const reportPane = `#pane-reports-report`

// TestReportsDashboardAndListing: the Reports view lists the reports by
// group; each opens as a dashboard of figures and charts, switches to a
// listing from the keyboard, keeps that choice for the report, opens a
// case from a listing row, downloads its rows, and passes axe both ways.
func TestReportsDashboardAndListing(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "reports")

	eventually(t, ctx, "eighteen reports in six groups", `document.querySelectorAll('#pane-reports-catalog .nav-item').length === 18 && document.querySelectorAll('#pane-reports-catalog .nav-group').length === 6`, 5*time.Second)
	eventually(t, ctx, "the first report's dashboard", `document.querySelector('`+reportPane+` .detail-title')?.textContent === 'Active caseload' && document.querySelectorAll('`+reportPane+` .report-stat').length === 4 && document.querySelectorAll('`+reportPane+` .report-chart').length === 3`, 5*time.Second)
	var stat string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('`+reportPane+` .report-stat').getAttribute('aria-label')`, &stat))
	if !strings.HasPrefix(stat, "Active cases: ") || strings.HasSuffix(stat, "—") {
		t.Fatalf("first figure %q", stat)
	}
	var bar string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('`+reportPane+` .report-chart [role=listitem]').getAttribute('aria-label')`, &bar))
	if !strings.HasPrefix(bar, "Guardianship and conservatorship: ") {
		t.Errorf("a chart's first bar reads %q", bar)
	}
	axeScan(t, ctx, "Reports dashboard", "#view-reports")

	// The tabs: Arrow Right moves to Listing and shows the rows.
	run(t, ctx, chromedp.Focus(reportPane+` [role=tab][aria-selected=true]`, chromedp.ByQuery), chromedp.KeyEvent(kb.ArrowRight))
	eventually(t, ctx, "the listing", `document.activeElement.dataset.mode === 'listing' && document.activeElement.getAttribute('aria-selected') === 'true' && document.querySelectorAll('`+reportPane+` [role=table] [role=row]').length > 10`, 5*time.Second)
	var count string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('`+reportPane+` .report-count').textContent`, &count))
	if !strings.HasPrefix(count, "Showing 100 of ") {
		t.Errorf("listing count %q", count)
	}
	axeScan(t, ctx, "Reports listing", "#view-reports")

	// Another report opens as a dashboard; the caseload keeps its listing.
	run(t, ctx, clickCommand(`#pane-reports-catalog .nav-item[data-id="clearance"]`))
	eventually(t, ctx, "clearance dashboard", `document.querySelector('`+reportPane+` .detail-title')?.textContent === 'Clearance rate' && !!document.querySelector('`+reportPane+` [data-mode=dashboard][aria-selected=true]') && document.querySelectorAll('`+reportPane+` .chart-legend').length === 2`, 5*time.Second)
	axeScan(t, ctx, "Clearance rate dashboard", "#view-reports")
	run(t, ctx, clickCommand(`#pane-reports-catalog .nav-item[data-id="caseload"]`))
	eventually(t, ctx, "caseload listing kept", `!!document.querySelector('`+reportPane+` [data-mode=listing][aria-selected=true]') && document.querySelectorAll('`+reportPane+` .record-link').length > 0`, 5*time.Second)

	// Download: every row, not only the 100 shown.
	var total float64
	run(t, ctx, chromedp.Evaluate(`fetch('/workspace/api/v1/reports/caseload').then(r => r.json()).then(d => d.total)`, &total, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	run(t, ctx, clickCommand(reportPane+` .report-download`))
	eventually(t, ctx, "download toast", toastHas(fmt.Sprintf("Downloaded %s rows", commas(int(total)))), 5*time.Second)

	// A row's case number opens the case in Cases.
	var number, caption string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('`+reportPane+` .record-link').getAttribute('aria-label')`, &number))
	run(t, ctx, chromedp.Evaluate(`fetch('/workspace/api/v1/reports/caseload').then(r => r.json()).then(d => d.rows.find(r => r.caseNumber === `+fmt.Sprintf("%q", number)+`).caption)`, &caption, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	followLink(t, ctx, "pane-reports-report", number)
	shows(t, ctx, "cases", caption)
}

func TestNationalAndOversightReports(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	openView(t, ctx, "reports")
	for _, tc := range []struct{ id, title, listing string }{
		{"caseFlow", "Case flow by practice", "By month and practice"},
		{"filingCohorts", "Filing cohorts", "By filing month and practice"},
		{"hearingOutcomes", "Hearing outcomes", "By hearing month and practice"},
		{"hearingDemand", "Six-week hearing demand", "By week and practice"},
		{"nodsCases", "NODS case register", "NODS case register"},
		{"cspCaseload", "CSP classifications", "CSP classifications"},
		{"oversight", "Reporting deadlines", "Open duties, earliest due first"},
		{"filingReviews", "Filing reviews", "Filings awaiting action, oldest first"},
	} {
		item := `#pane-reports-catalog .nav-item[data-id="` + tc.id + `"]`
		run(t, ctx, chromedp.WaitVisible(item, chromedp.ByQuery), chromedp.Focus(item, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
		eventually(t, ctx, tc.title, `document.querySelector('`+reportPane+` .detail-title')?.textContent === '`+tc.title+`' && document.querySelectorAll('`+reportPane+` .report-stat').length===4`, 5*time.Second)
		axeScan(t, ctx, tc.title, "#view-reports")
		run(t, ctx, chromedp.Focus(reportPane+` [role=tab][aria-selected=true]`, chromedp.ByQuery), chromedp.KeyEvent(kb.ArrowRight))
		eventually(t, ctx, tc.listing, `document.querySelector('`+reportPane+` .section-title')?.textContent === '`+tc.listing+`'`, 5*time.Second)
		if tc.id == "nodsCases" || tc.id == "cspCaseload" {
			eventually(t, ctx, "case rows", `document.querySelectorAll('`+reportPane+` .record-link').length > 0`, 5*time.Second)
		}
		axeScan(t, ctx, tc.title+" listing", "#view-reports")
	}
}

// commas writes n with thousands separators, as the page's English numbers do.
func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// TestReportsFollowTheRole: a fiscal clerk's role has no Reports view, so
// the rail and View menu do not offer it and a link to it opens the start view.
func TestReportsFollowTheRole(t *testing.T) {
	const luciaID = "4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66"
	base := site(t, true)
	ctx := browser(t, base, luciaID)
	var rail, menu []string
	run(t, ctx,
		chromedp.Evaluate(`[...document.querySelectorAll('.rail-top .rail-item:not([hidden])')].map(n => n.dataset.view)`, &rail),
		chromedp.Evaluate(`[...document.querySelectorAll('#menu-view .menu-item:not([hidden])')].map(n => n.dataset.command)`, &menu))
	if strings.Contains(strings.Join(rail, ","), "reports") || strings.Contains(strings.Join(menu, ","), "go.reports") || strings.Contains(strings.Join(menu, ","), "report.binder") {
		t.Fatalf("fiscal clerk is offered reports: rail %v, menu %v", rail, menu)
	}
	run(t, ctx, chromedp.Navigate(base+"/workspace/#view=reports"))
	eventually(t, ctx, "start view instead of reports", `document.getElementById('view-reports').hidden`, 3*time.Second)
}
