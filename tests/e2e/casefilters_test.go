package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestCaseListFilters(t *testing.T) {
	for _, mode := range []string{"live", "preview"} {
		t.Run(mode, func(t *testing.T) {
			var base, id, date, county, judge, status, list string
			if mode == "preview" {
				dir := t.TempDir()
				cmd := exec.Command("go", "run", "./cmd/uigen", "-spec", "ui/specs/clerk.ui.yaml", "-out", filepath.Join(dir, "workspace"), "-preview", "ui/preview/clerk.preview.json")
				cmd.Dir = root
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("generate preview: %s, %v", output, err)
				}
				server := httptest.NewServer(http.FileServer(http.Dir(dir)))
				t.Cleanup(server.Close)
				base, id, date, county, judge, status, list = server.URL, "c-31", "2026-01-15", "Alder", "Hon. P. Lindqvist", "Under supervision", "reports-overdue"
			} else {
				base = site(t, true)
				for _, c := range data.Cases[300:] {
					if c.Practice == "probate" {
						id, date, county, judge, status, list = c.ID, c.Opened.Format(time.DateOnly), c.County, c.Judge, c.State, "pr"
						break
					}
				}
			}
			ctx := browser(t, base, rosaID)
			openFirstRow(t, ctx, "cases")
			const form = "#pane-cases-filters .list-filters"
			const clear = form + " button[type=reset]"
			const rows = "#pane-cases-list .row"
			const detail = "#pane-cases-reading .detail-title"
			wait := func(what, expr string) { eventually(t, ctx, what, expr, 5*time.Second) }
			wait("clear initially hidden", fmt.Sprintf("document.querySelector(%q).hidden", clear))
			set := func(name, value string) {
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => { const field = document.querySelector(%q).elements.namedItem(%q);
					field.value = %q; field.dispatchEvent(new Event('change', {bubbles:true})); })()`, form, name, value), nil))
			}
			set("filedFrom", date)
			set("filedTo", date)
			set("judge", judge)
			set("county", county)
			set("status", status)
			target := fmt.Sprintf("%s[data-id=%q]", rows, id)
			wait("older case found and previous selection cleared", fmt.Sprintf("!!document.querySelector(%q) && !document.querySelector(%q) && !document.querySelector(%q).hidden", target, detail, clear))
			nav := fmt.Sprintf("#pane-cases-filters .nav-item[data-id=%q]", list)
			run(t, ctx, chromedp.Click(nav, chromedp.ByQuery))
			wait("filters applied to selected list and count", fmt.Sprintf("!!document.querySelector(%q) && Number(document.querySelector(%q)?.textContent) === document.querySelectorAll(%q).length", target, nav+" .count", rows))
			axeScan(t, ctx, "active case filters", form)
			run(t, ctx, chromedp.Click(target, chromedp.ByQuery), chromedp.WaitVisible(detail, chromedp.ByQuery))
			set("filedFrom", "2099-01-01")
			wait("empty results", `document.querySelector('#pane-cases-list .empty')?.textContent === 'No matches for these filters' && !document.querySelector('#pane-cases-reading .detail-title') && document.querySelector('#pane-cases-filters [aria-selected=true] .count')?.textContent === '0'`)

			run(t, ctx, chromedp.Focus(clear, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
			wait("cleared with keyboard on same list", fmt.Sprintf(`document.querySelector(%q).hidden && [...new FormData(document.querySelector(%q)).values()].every(v => !v)
				&& document.activeElement.name === 'filedFrom' && document.querySelector(%q).getAttribute('aria-selected') === 'true' && document.querySelectorAll(%q).length > 0`, clear, form, nav, rows))
		})
	}
}
