package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// A filer attaches PDFs to a packet. Each is uploaded and verified by the
// court before Submit will file the packet: one still uploading or one that
// failed stops it, named in the error summary. The clerk then sees the
// attachment with the forms, and each form is drawn from its .form document
// with the filing's transaction ID at its foot (ADR 0020).
func TestAttachmentsAreVerifiedBeforeFiling(t *testing.T) {
	base := site(t, true)
	dir := t.TempDir()
	pdf := filepath.Join(dir, "Physician declaration.pdf")
	fake := filepath.Join(dir, "not really.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n% fictional declaration for tests\n%%EOF\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("<html>a page with a .pdf name</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := formsPage(t, base, rosaID)
	sec := "#packet-" + gcPacket
	att := "#attach-" + gcPacket
	run(t, ctx,
		chromedp.Click(`a[href="#packet=`+gcPacket+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(sec+` .paper`, chromedp.ByQuery),
		chromedp.Evaluate(fmt.Sprintf(fillPacket, gcPacket), nil),
	)
	state := func(name string) string {
		return fmt.Sprintf(`[...document.querySelectorAll('%s .attachment')].find(li => li.querySelector('.att-name').textContent === %q)`, att, name)
	}

	// Hold uploads until the test lets them go, to see Submit wait for one.
	var ok bool
	run(t, ctx, chromedp.Evaluate(`(() => {
		const send = XMLHttpRequest.prototype.send;
		window.__held = [];
		window.__release = () => { window.__hold = false; window.__held.splice(0).forEach(f => f()); };
		window.__hold = true;
		XMLHttpRequest.prototype.send = function (b) { if (window.__hold) window.__held.push(() => send.call(this, b)); else send.call(this, b); };
		return true; })()`, &ok))
	run(t, ctx, chromedp.SetUploadFiles(att+` .attach-input`, []string{pdf, fake}, chromedp.ByQuery))
	eventually(t, ctx, "the fake is refused here", state("not really.pdf")+`?.dataset.state === 'failed' && `+state("not really.pdf")+`.textContent.includes('only PDF files can be attached')`, 3*time.Second)
	var retryFake bool
	run(t, ctx, chromedp.Evaluate(state("not really.pdf")+`.querySelector('.att-retry').offsetParent !== null`, &retryFake))
	if retryFake {
		t.Error("Retry is offered for a file that is not a PDF")
	}
	eventually(t, ctx, "the PDF is uploading", state("Physician declaration.pdf")+`?.dataset.state === 'uploading'`, 3*time.Second)
	var desc string
	run(t, ctx, chromedp.Evaluate(state("Physician declaration.pdf")+`.querySelector('.att-title').value`, &desc))
	if desc != "Physician declaration" {
		t.Errorf("description %q, want the file name without .pdf", desc)
	}

	// Submit names both problems, with links, and files nothing.
	run(t, ctx, chromedp.Click(sec+` .submit`, chromedp.ByQuery))
	eventually(t, ctx, "summary names the attachments", `(() => { const t = document.querySelector('`+sec+` .errors').textContent;
		return t.includes('Physician declaration.pdf is still uploading') && t.includes('not really.pdf was not received. Retry or remove it.'); })()`, 3*time.Second)
	axeScan(t, ctx, "attachments while uploading and failed", att)

	// The upload finishes and is verified; the failed one is removed by keyboard.
	run(t, ctx, chromedp.Evaluate(`window.__release(); true`, &ok))
	eventually(t, ctx, "verified", state("Physician declaration.pdf")+`?.dataset.state === 'verified' && `+state("Physician declaration.pdf")+`.textContent.includes('Received and verified by the court')`, 5*time.Second)
	eventually(t, ctx, "announced", `document.querySelector('`+att+` .attach-status').textContent.includes('Physician declaration.pdf: Received and verified')`, 2*time.Second)
	run(t, ctx, chromedp.Focus(state("not really.pdf")+`.querySelector('.att-remove')`, chromedp.ByJSPath), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "removed", `!`+state("not really.pdf")+` && document.querySelectorAll('`+att+` .attachment').length === 1`, 2*time.Second)
	run(t, ctx,
		chromedp.SetValue(state("Physician declaration.pdf")+`.querySelector('.att-title')`, "", chromedp.ByJSPath),
		chromedp.SendKeys(state("Physician declaration.pdf")+`.querySelector('.att-title')`, "Physician's declaration", chromedp.ByJSPath),
	)
	axeScan(t, ctx, "attachments verified", att)
	var retries int
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('`+att+` .att-retry')].filter(b => b.offsetParent).length`, &retries))
	if retries != 0 {
		t.Errorf("%d Retry buttons shown with nothing to retry", retries)
	}

	run(t, ctx, chromedp.Click(sec+` .submit`, chromedp.ByQuery))
	eventually(t, ctx, "receipt", `!document.getElementById('receipt').hidden && document.querySelector('#receipt .receipt-number').textContent.startsWith('WEB-')`, 5*time.Second)
	var receipt string
	run(t, ctx, chromedp.Text(`#receipt`, &receipt, chromedp.ByQuery))
	if !strings.Contains(receipt, "Physician's declaration") {
		t.Errorf("receipt does not list the attachment:\n%s", receipt)
	}

	// The clerk sees it among the filing's items, with its file.
	clerk := browser(t, base, rosaID)
	openView(t, clerk, "queues")
	eventually(t, clerk, "filing in intake", `!!document.querySelector('#view-queues .row[data-id="w-1"]')`, 3*time.Second)
	run(t, clerk, chromedp.Click(`#view-queues .row[data-id="w-1"]`, chromedp.ByQuery))
	eventually(t, clerk, "attachment listed", `(() => { const t = document.querySelector('#pane-queues-reading').textContent;
		return t.includes("Physician's declaration") && t.includes('Physician declaration.pdf') && t.includes('GC-PETITION.form'); })()`, 3*time.Second)
	axeScan(t, clerk, "filing with an attachment", "#pane-queues-reading")
	var links []string
	run(t, clerk, chromedp.Evaluate(`[...document.querySelectorAll('#pane-queues-reading a.cell-link')].map(a => a.getAttribute('href'))`, &links))
	var petition, form string
	run(t, clerk,
		chromedp.Evaluate(`fetch('`+links[0]+`').then(r => r.text())`, &petition, awaitPromise),
		chromedp.Evaluate(`fetch('`+links[1]+`').then(r => r.text())`, &form, awaitPromise),
	)
	if !strings.HasSuffix(links[1], "/file") || !strings.Contains(form, `"name": "GC-PETITION"`) || !strings.Contains(form, `"transactionId"`) {
		t.Fatalf("the petition's file is not its .form document: %s %.200s", links[1], form)
	}
	tx := form[strings.Index(form, `"transactionId": "`)+18:]
	tx = tx[:strings.Index(tx, `"`)]
	if !strings.Contains(petition, "<svg") || !strings.Contains(petition, "Transaction ID: "+tx) {
		t.Errorf("the petition is not drawn with transaction %s", tx)
	}
}
