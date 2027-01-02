package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// Orders and money in the workspace (ADR 0031, ADR 0032): who is offered
// Sign an order and Enter order; the order page a judge opens from a case,
// with its signing statement tied to the button and an accessibility scan;
// and the clerk's payment dialog with labeled fields. The stand-in refuses
// both on its example cases; the write path's behavior is
// tests/integration/money_test.go.
func TestSignOrderPageAndPaymentDialog(t *testing.T) {
	base := site(t, true)
	judge := browser(t, base, celiaID)
	clerk := browser(t, base, rosaID)
	if !menuHas(t, judge, "case", "order.sign") || menuHas(t, judge, "case", "order.enter") {
		t.Error("a judge signs orders and does not enter them")
	}
	if menuHas(t, clerk, "case", "order.sign") || !menuHas(t, clerk, "case", "order.enter") || !menuHas(t, clerk, "case", "service.record") {
		t.Error("a clerk enters orders and records service, and does not sign")
	}

	// The order page, as Sign an order opens it for a case.
	const caseID = "0d6f1a2b-3c4d-4e5f-8a9b-0c1d2e3f4a5b" // fictional
	run(t, judge, chromedp.Navigate(base+"/workspace/orders/#packet=GC-ORDER-PACKET&case.id="+caseID+"&case.number=GC-2027-000001"),
		chromedp.WaitVisible(`#packet-GC-ORDER-PACKET`, chromedp.ByQuery))
	var filingPacketShown, describedBy bool
	run(t, judge,
		chromedp.Evaluate(`!!document.querySelector('#packet-GC-PETITION-PACKET')`, &filingPacketShown),
		chromedp.Evaluate(`(() => { const b = document.querySelector('#packet-GC-ORDER-PACKET button.submit'); const id = b && b.getAttribute('aria-describedby'); return !!id && id.split(' ').some(i => (document.getElementById(i) || {}).classList?.contains('sign-note')); })()`, &describedBy))
	if filingPacketShown {
		t.Error("the order page offers a filing packet")
	}
	if !describedBy {
		t.Error("the signing statement is not tied to the sign button")
	}
	// The stand-in has no draft for its example; the page says so and stays usable.
	eventually(t, judge, "the draft message", `document.querySelector('#packet-GC-ORDER-PACKET').textContent.includes('draft could not be loaded')`, 3*time.Second)
	axeScan(t, judge, "order page", "#packet-GC-ORDER-PACKET")

	// An order on a motion is stamped with the ruling, which is required.
	run(t, judge, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/workspace/orders/#packet=RULING-ORDER-PACKET&case.id="+caseID+"&case.number=GC-2027-000001"),
		chromedp.WaitVisible(`#stamp-RULING-ORDER-PACKET`, chromedp.ByQuery))
	run(t, judge, chromedp.Evaluate(`document.querySelector('#packet-RULING-ORDER-PACKET button.submit').click()`, nil))
	eventually(t, judge, "a ruling is asked for", `document.querySelector('#packet-RULING-ORDER-PACKET .errors').textContent.includes('Choose the ruling')`, 3*time.Second)
	axeScan(t, judge, "ruling order page", "#packet-RULING-ORDER-PACKET")

	// The clerk's payment dialog, including its field labels, on an account with a balance.
	openView(t, clerk, "payments")
	eventually(t, clerk, "accounts listed", `!!document.querySelector('#pane-payments-list .row[data-id="a-3"]')`, 3*time.Second)
	run(t, clerk, chromedp.Click(`#pane-payments-list .row[data-id="a-3"]`, chromedp.ByQuery))
	eventually(t, clerk, "account open", `document.querySelector('#pane-payments-reading').textContent.includes('Ledger')`, 3*time.Second)
	run(t, clerk,
		clickCommand(`#pane-payments-reading [data-command="fee.waive"]`),
		chromedp.WaitVisible(`.dialog-form input[name="amount"]`, chromedp.ByQuery))
	axeScan(t, clerk, "waiver dialog", ".dialog")
	run(t, clerk, chromedp.KeyEvent(kb.Escape))
	eventually(t, clerk, "waiver dialog closed", `!document.querySelector('.dialog-form')`, 2*time.Second)
	run(t, clerk,
		clickCommand(`#pane-payments-reading [data-command="payment.record"]`),
		chromedp.WaitVisible(`.dialog-form`, chromedp.ByQuery))
	var labeled bool
	var names string
	run(t, clerk,
		chromedp.Evaluate(`[...document.querySelectorAll('.dialog-form input, .dialog-form select, .dialog-form textarea')].every(n => n.labels && n.labels.length === 1 && n.labels[0].textContent.trim() !== '')`, &labeled),
		chromedp.Evaluate(`[...document.querySelectorAll('.dialog-form [name]')].map(n => n.name).join(',')`, &names))
	if !labeled {
		t.Error("a payment field has no label")
	}
	for _, n := range []string{"amount", "method", "checkNumber", "payerName"} {
		if !strings.Contains(names, n) {
			t.Errorf("the payment dialog has no %s field (%s)", n, names)
		}
	}
	if strings.Contains(strings.ToLower(names), "card") {
		t.Error("the payment dialog asks for card data")
	}
	axeScan(t, clerk, "payment dialog", ".dialog")
	run(t, clerk,
		chromedp.SendKeys(`.dialog-form [name="amount"]`, "10.00", chromedp.ByQuery),
		chromedp.SetValue(`.dialog-form [name="method"]`, "cash", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery))
	eventually(t, clerk, "the stand-in's refusal", fmt.Sprintf(`document.body.textContent.includes(%q)`, "do not keep a ledger"), 3*time.Second)
}
