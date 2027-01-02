package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const gcPacket = "GC-PETITION-PACKET"

// fillPacket answers every visible field of a packet that is still empty,
// as a filer would, and picks the first option of each choice.
const fillPacket = `(() => {
  const sec = document.getElementById('packet-%s');
  const seen = new Set();
  sec.querySelectorAll('input[data-field], textarea[data-field]').forEach(c => {
    if (c.closest('[hidden]')) return;
    if (c.type === 'radio' || c.type === 'checkbox') {
      const key = c.closest('[role=radiogroup],[role=group]') ? c.name : c.id;
      if (!seen.has(key)) { seen.add(key); c.checked = true; c.dispatchEvent(new Event('change', { bubbles: true })); }
      return;
    }
    if (c.value) return;
    const v = { date: '1950-02-03', number: '2', money: '85000', email: 'filer@example.test', tel: '555-0100' }[c.dataset.type] || 'Fictional ' + c.dataset.field;
    c.value = v;
    c.dispatchEvent(new Event('input', { bubbles: true }));
  });
})()`

// formsPage opens the court forms page in a browser signed in as userID.
func formsPage(t *testing.T, base, userID string) context.Context {
	t.Helper()
	ctx := browser(t, base, userID)
	run(t, ctx,
		chromedp.Navigate(base+"/workspace/forms/"),
		chromedp.WaitVisible(`#picker .packet-card`, chromedp.ByQuery),
	)
	return ctx
}

func TestFormFieldHelp(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	const trigger = "#p0-GC-PETITION-help-respondent_name"
	run(t, ctx,
		chromedp.Click(`a[href="#packet=`+gcPacket+`"]`, chromedp.ByQuery),
		chromedp.Click(trigger, chromedp.ByQuery),
		chromedp.WaitVisible("#field-help[open]", chromedp.ByQuery),
	)
	var help string
	run(t, ctx, chromedp.Text("#field-help-text", &help, chromedp.ByQuery))
	if !strings.Contains(help, "adult this petition concerns") {
		t.Fatalf("unexpected field explanation %q", help)
	}
	axeScan(t, ctx, "open field help", "#field-help")
	run(t, ctx, chromedp.KeyEvent(kb.Escape))
	eventually(t, ctx, "help closed and focus returned", `!document.querySelector('#field-help').open && document.activeElement.id === 'p0-GC-PETITION-help-respondent_name'`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent(kb.Enter), chromedp.WaitVisible("#field-help[open]", chromedp.ByQuery),
		chromedp.Click("#field-help button", chromedp.ByQuery),
		chromedp.WaitNotPresent("#field-help[open]", chromedp.ByQuery))
}

func TestFilePacketAndIssueCourtDocuments(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	axeScan(t, ctx, "forms picker", "body")

	// Start the guardianship packet from its card.
	run(t, ctx,
		chromedp.Click(`a[href="#packet=`+gcPacket+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#packet-`+gcPacket+` .paper`, chromedp.ByQuery),
	)
	// The respondent's name typed on the petition fills the citation too.
	pet, cit := "#p0-GC-PETITION-respondent_name", "#p0-GC-CITATION-respondent_name"
	run(t, ctx, chromedp.SendKeys(pet, "Avery Q. Testperson", chromedp.ByQuery))
	eventually(t, ctx, "shared answer", fmt.Sprintf(`document.querySelector(%q).value === 'Avery Q. Testperson'`, cit), 2*time.Second)

	// Submitting with required answers missing lists them; a link focuses the field.
	run(t, ctx, chromedp.Click(`#packet-`+gcPacket+` .submit`, chromedp.ByQuery))
	eventually(t, ctx, "error summary", `(() => { const e = document.querySelector('#packet-`+gcPacket+` .errors'); return !e.hidden && e.querySelectorAll('a').length > 3 && document.activeElement === e; })()`, 2*time.Second)
	run(t, ctx, chromedp.Click(`#packet-`+gcPacket+` .errors a`, chromedp.ByQuery))
	eventually(t, ctx, "focused field", `document.activeElement.matches('[data-field]') && document.activeElement.getAttribute('aria-invalid') === 'true'`, 2*time.Second)

	// Include the optional fee waiver request, answer everything, and submit.
	run(t, ctx, chromedp.Click(`#packet-`+gcPacket+` input[data-include="FW-WAIVER"]`, chromedp.ByQuery))
	axeScan(t, ctx, "guardianship packet", "#packet-"+gcPacket)
	run(t, ctx,
		chromedp.Evaluate(fmt.Sprintf(fillPacket, gcPacket), nil),
		chromedp.Click(`#packet-`+gcPacket+` .submit`, chromedp.ByQuery),
	)
	eventually(t, ctx, "receipt", `!document.getElementById('receipt').hidden && document.querySelector('#receipt .receipt-number').textContent.startsWith('WEB-')`, 5*time.Second)
	var receipt string
	run(t, ctx, chromedp.Text(`#receipt`, &receipt, chromedp.ByQuery))
	for _, want := range []string{"Guardianship of Avery Q. Testperson", "GC-PETITION", "GC-CITATION", "FW-WAIVER"} {
		if !strings.Contains(receipt, want) {
			t.Errorf("receipt is missing %q:\n%s", want, receipt)
		}
	}
	axeScan(t, ctx, "receipt", "#receipt")

	// The clerk finds the filing at the top of intake and issues the court's documents.
	clerk := browser(t, base, rosaID)
	openView(t, clerk, "queues")
	eventually(t, clerk, "filing in intake", `!!document.querySelector('#view-queues .row[data-id="w-1"]')`, 3*time.Second)
	run(t, clerk, chromedp.Click(`#view-queues .row[data-id="w-1"]`, chromedp.ByQuery))
	eventually(t, clerk, "filed documents", `document.querySelector('#pane-queues-reading').textContent.includes('Petition for Appointment of Guardian or Conservator')`, 3*time.Second)
	run(t, clerk, clickCommand(`#pane-queues-reading .detail-actions .cmd-btn[data-command="filing.issue"]`))
	eventually(t, clerk, "issued order", `document.querySelector('#pane-queues-reading').textContent.includes('Order Appointing Guardian or Conservator')`, 5*time.Second)
	eventually(t, clerk, "issue disabled", `document.querySelector('#pane-queues-reading .detail-actions .cmd-btn[data-command="filing.issue"]')?.getAttribute('aria-disabled') === 'true'`, 3*time.Second)

	// Each document is a link to its SVG; the issued order carries the new case number (GC-<year>-900001).
	var docs []string
	run(t, clerk, chromedp.Evaluate(`[...document.querySelectorAll('#pane-queues-reading a.cell-link')].map(a => a.getAttribute('href')).filter(h => !h.endsWith('/file'))`, &docs))
	if len(docs) != 6 || docs[4] != "/workspace/api/v1/filings/f1/items/5" {
		t.Fatalf("document links %v", docs)
	}
	var order string
	run(t, clerk, chromedp.Evaluate(`fetch('`+docs[4]+`').then(r => r.text())`, &order, awaitPromise))
	// No presiding officer was assigned before issuance (ADR 0035).
	for _, want := range []string{"<svg", "-900001", "Avery Q. Testperson", "To be assigned"} {
		if !strings.Contains(order, want) {
			t.Errorf("issued order is missing %q", want)
		}
	}
}

// A packet's forms are read when it is opened (ADR 0066). A read that fails
// says so and can be tried again, one that arrives late does not take the
// filer away from the page they have moved on to, and none is read twice.
func TestPacketsOpenWhenAskedFor(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	run(t, ctx, chromedp.Evaluate(`(() => {
  const real = window.fetch;
  window.reads = []; window.broken = true; window.held = [];
  window.fetch = async (url, o) => {
    if (!String(url).startsWith('packet-')) return real(url, o);
    window.reads.push(String(url).split('.')[0]);
    if (window.broken === true) throw new TypeError('offline');
    if (window.broken === 'missing') return new Response('<p>no such file</p>');
    if (window.broken === 'slow') await new Promise(done => window.held.push(done));
    return real(url, o);
  };
  location.hash = '#packet=FW-WAIVER-PACKET';
})()`, nil))
	const failed = `!document.querySelector('#opening').hidden && document.querySelector('#opening [role=status]').textContent.startsWith('The packet could not be opened.') && document.activeElement === document.querySelector('#opening button') && document.querySelector('#picker').hidden`
	eventually(t, ctx, "a failed read says so", failed, 3*time.Second)
	axeScan(t, ctx, "a packet that did not open", "body")
	run(t, ctx, chromedp.Evaluate(`window.broken = 'missing'`, nil), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "an answer that is not the packet is refused", `window.reads.length === 2 && `+failed, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`window.broken = false`, nil), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "trying again opens it", `document.activeElement.id === 'packet-FW-WAIVER-PACKET-title' && document.querySelector('#opening').hidden && document.title.includes('·')`, 3*time.Second)

	// The filer opens another, then goes back before it arrives.
	run(t, ctx, chromedp.Evaluate(`window.broken = 'slow'; location.hash = '#packet=`+gcPacket+`'`, nil))
	eventually(t, ctx, "waiting", `window.held.length === 1 && document.querySelector('#opening [role=status]').textContent === 'Opening the packet…'`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`location.hash = '#packet=FW-WAIVER-PACKET'`, nil))
	eventually(t, ctx, "back at the first", `document.getElementById('packet-FW-WAIVER-PACKET').hidden === false`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`window.held.forEach(done => done())`, nil))
	eventually(t, ctx, "the late one stays hidden", `document.getElementById('packet-`+gcPacket+`')?.hidden === true && document.getElementById('packet-FW-WAIVER-PACKET').hidden === false`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`location.hash = '#packet=`+gcPacket+`'`, nil))
	eventually(t, ctx, "and opens without another read", `document.getElementById('packet-`+gcPacket+`').hidden === false && window.reads.length === 4`, 3*time.Second)
}

func TestFormsKeyboardAndDrafts(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	run(t, ctx, chromedp.Navigate(base+"/workspace/forms/#packet=FW-WAIVER-PACKET"))
	eventually(t, ctx, "packet open", `document.getElementById('packet-FW-WAIVER-PACKET')?.hidden === false`, 3*time.Second)
	// Tab from the form title reaches the first answer.
	run(t, ctx,
		chromedp.Focus(`#packet-FW-WAIVER-PACKET .form-title`, chromedp.ByQuery),
		chromedp.KeyEvent("\t"),
	)
	eventually(t, ctx, "first field focused", `document.activeElement.matches('#packet-FW-WAIVER-PACKET [data-field]')`, 2*time.Second)
	// Enter in a one-line answer does not submit the packet.
	run(t, ctx, chromedp.KeyEvent("Fictional Filer"), chromedp.KeyEvent("\r"))
	var errorsHidden bool
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#packet-FW-WAIVER-PACKET .errors').hidden`, &errorsHidden))
	if !errorsHidden {
		t.Fatal("Enter in a field submitted the packet")
	}
	// The answer is kept as a draft across a reload.
	var field string
	run(t, ctx, chromedp.Evaluate(`document.activeElement.id`, &field), chromedp.Reload())
	eventually(t, ctx, "draft restored", fmt.Sprintf(`(document.getElementById(%q) || {}).value === 'Fictional Filer'`, field), 3*time.Second)
}

func awaitPromise(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }

// TestFormsFollowTheWorkspaceTheme: the forms page starts in the workspace's
// dark theme, follows the theme the user chose in the workspace, switches
// with its own toggle, and passes the accessibility scan, contrast included,
// with a packet open in each theme.
func TestFormsFollowTheWorkspaceTheme(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	theme := `document.documentElement.dataset.theme`
	paper := `getComputedStyle(document.querySelector('#packet-` + gcPacket + ` .paper .sheet')).fill`
	run(t, ctx,
		chromedp.Click(`a[href="#packet=`+gcPacket+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#packet-`+gcPacket+` .paper`, chromedp.ByQuery),
	)
	eventually(t, ctx, "dark paper", theme+` === 'dark' && `+paper+` === 'rgb(31, 32, 38)' && document.querySelector('#theme-toggle').textContent === 'Light theme'`, 2*time.Second)
	axeScan(t, ctx, "packet in the dark theme", "#packet-"+gcPacket)

	run(t, ctx, chromedp.Click(`#theme-toggle`, chromedp.ByQuery))
	eventually(t, ctx, "light paper", theme+` === 'light' && `+paper+` === 'rgb(255, 255, 255)' && localStorage.getItem('openxcms.theme') === 'light' && document.querySelector('#theme-toggle').textContent === 'Dark theme'`, 2*time.Second)
	axeScan(t, ctx, "packet in the light theme", "#packet-"+gcPacket)

	// The workspace's choice (the same key) applies when the page loads.
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(`#packet-`+gcPacket+` .paper`, chromedp.ByQuery))
	eventually(t, ctx, "light theme kept", theme+` === 'light'`, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`localStorage.setItem('openxcms.theme', 'dark')`, nil), chromedp.Reload(),
		chromedp.WaitVisible(`#packet-`+gcPacket+` .paper`, chromedp.ByQuery))
	eventually(t, ctx, "the workspace's dark theme", theme+` === 'dark' && `+paper+` === 'rgb(31, 32, 38)'`, 2*time.Second)
}
