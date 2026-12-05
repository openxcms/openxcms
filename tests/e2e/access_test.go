package e2e

import (
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// Break-glass access and sealing in the Case menu (ADR 0028): who is
// offered them, the break-glass dialog's labeled, keyboard-usable fields
// with an accessibility scan, and the stand-in's refusal on its example
// cases (the write path's behavior is tests/integration/access_test.go).
func TestBreakGlassDialog(t *testing.T) {
	base := site(t, true)
	daniel := browser(t, base, danielID)
	judge := browser(t, base, celiaID)
	if !menuHas(t, daniel, "case", "access.breakGlass") || menuHas(t, daniel, "case", "case.seal") {
		t.Error("an examiner may ask for break-glass access but not seal")
	}
	if !menuHas(t, judge, "case", "case.seal") || !menuHas(t, judge, "case", "case.unseal") || menuHas(t, judge, "case", "case.expunge") {
		t.Error("a judge seals and unseals, and does not expunge")
	}
	run(t, daniel,
		clickCommand(`.menu-title[data-menu="case"]`),
		clickCommand(`#menu-case .menu-item[data-command="access.breakGlass"]`),
		chromedp.WaitVisible(`.dialog-form input[type="text"]`, chromedp.ByQuery),
	)
	eventually(t, daniel, "the case number has focus", `document.activeElement && document.activeElement.matches('.dialog-form input[type="text"]')`, 2*time.Second)
	var labeled bool
	run(t, daniel, chromedp.Evaluate(`[...document.querySelectorAll('.dialog-form input, .dialog-form textarea')].every(n => n.labels && n.labels.length === 1 && n.labels[0].textContent.trim() !== '')`, &labeled))
	if !labeled {
		t.Error("a break-glass field has no label")
	}
	axeScan(t, daniel, "break-glass dialog", ".dialog")
	run(t, daniel,
		chromedp.SendKeys(`.dialog-form input[type="text"]`, "GC-CONS-ESTATE-2027-000001", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog-form textarea`, "Fictional: covering the emergency calendar.", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery),
	)
	eventually(t, daniel, "dialog closed", `!document.querySelector('.dialog-form')`, 2*time.Second)
}
