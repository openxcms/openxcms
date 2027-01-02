package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// setLayout switches the open packet to a layout with its own button.
func setLayout(t *testing.T, ctx context.Context, packet, layout string) {
	t.Helper()
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => { if (document.documentElement.dataset.formLayout !== %q) document.querySelector('#packet-%s .layout-toggle').click(); })()`, layout, packet), nil))
	eventually(t, ctx, layout+" layout", fmt.Sprintf(`document.documentElement.dataset.formLayout === %q`, layout), 2*time.Second)
}

// TestEveryFormIsAccessible opens every packet, on the filing page and the
// order page, with its optional forms and its errors showing, and scans it
// in both layouts and both themes.
func TestEveryFormIsAccessible(t *testing.T) {
	base := site(t, true)
	for _, tc := range []struct{ path, user string }{{"/workspace/forms/", rosaID}, {"/workspace/orders/", danielID}} {
		ctx := browser(t, base, tc.user)
		run(t, ctx, chromedp.Navigate(base+tc.path), chromedp.WaitVisible(`#picker .packet-card`, chromedp.ByQuery))
		axeScan(t, ctx, tc.path+" picker", "html")
		var packets []string
		// The scan walks the whole document, hidden packets too, so only the
		// packet being scanned is attached.
		run(t, ctx, chromedp.Evaluate(`(() => { window.packets = new Map([...document.querySelectorAll('.packet')].map(p => [p.dataset.packet, p])); window.packets.forEach(p => p.remove()); return [...window.packets.keys()]; })()`, &packets))
		if len(packets) < 20 {
			t.Fatalf("%s offers only %d packets", tc.path, len(packets))
		}
		for i, p := range packets {
			run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => { document.querySelector('.packet')?.remove(); document.getElementById('receipt').before(window.packets.get(%q)); location.hash = '#packet=%s'; })()`, p, p), nil))
			eventually(t, ctx, p+" open", fmt.Sprintf(`!document.getElementById('packet-%s').hidden`, p), 3*time.Second)
			run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => { const s = document.getElementById('packet-%s'); s.querySelectorAll('[data-include]').forEach(b => { if (!b.checked) b.click(); }); s.querySelector('.submit').click(); })()`, p), nil))
			// Alternate the theme, so each packet meets one per layout.
			for j, layout := range []string{"page", "simple"} {
				setLayout(t, ctx, p, layout)
				theme := []string{"dark", "light"}[(i+j)%2]
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`window.natcmsTheme.set(%q)`, theme), nil))
				axeScan(t, ctx, p+" in the "+layout+" layout, "+theme, "html")
				// Every control is on screen, once, and named.
				// Its edge is drawn (WCAG 1.4.11), which axe does not measure.
				var edgeless int
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`[...document.querySelectorAll('#packet-%s .form :is(input:not([type=checkbox], [type=radio]), textarea)')].filter(c => { const s = getComputedStyle(c); return parseFloat(s.borderBottomWidth) < 1 || s.borderBottomStyle !== 'solid'; }).length`, p), &edgeless))
				if edgeless > 0 {
					t.Errorf("%s, %s layout: %d fields without an edge", p, layout, edgeless)
				}
				var bad []string
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`[...document.querySelectorAll('#packet-%s .form:not([hidden]) :is(input, textarea, .field-help)')].filter(c => {
				  const ref = c.getAttribute('aria-labelledby');
				  const name = ref ? document.getElementById(ref)?.textContent : c.getAttribute('aria-label') || c.closest('label')?.textContent;
				  return !c.getClientRects().length || !(name || '').trim() || (ref && !document.getElementById(ref).getClientRects().length);
				}).map(c => c.id)`, p), &bad))
				if len(bad) > 0 {
					t.Errorf("%s, %s layout: hidden or unnamed controls %v", p, layout, bad)
				}
			}
		}
	}
}

// TestFormsReflow: at 320 CSS pixels (400% zoom), and with the text spacing
// WCAG 1.4.12 allows a reader to set, a packet is one readable column with
// nothing cut off and no sideways scrolling.
func TestFormsReflow(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	noSideways := `document.documentElement.scrollWidth <= document.documentElement.clientWidth`
	run(t, ctx, emulation.SetDeviceMetricsOverride(320, 640, 1, false))
	eventually(t, ctx, "the picker fits", noSideways, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`location.hash = '#packet=`+gcPacket+`'`, nil))
	eventually(t, ctx, "the simple layout", `document.documentElement.dataset.formLayout === 'simple' && document.querySelector('#packet-`+gcPacket+` .layout-toggle').hidden`, 3*time.Second)
	eventually(t, ctx, "the packet's name in the title", `document.title.startsWith(document.querySelector('#packet-`+gcPacket+` h1').textContent)`, 2*time.Second)
	run(t, ctx,
		chromedp.Click(`#packet-`+gcPacket+` .submit`, chromedp.ByQuery),
		chromedp.Evaluate(`document.head.append(Object.assign(document.createElement('style'), { textContent: '* { line-height: 1.5 !important; letter-spacing: .12em !important; word-spacing: .16em !important; } p { margin-bottom: 2em !important; }' }))`, nil))
	eventually(t, ctx, "the packet fits", noSideways, 2*time.Second)
	var small []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#packet-`+gcPacket+` .form:not([hidden]) :is(input, textarea)')].filter(c => parseFloat(getComputedStyle(c).fontSize) < 16 && !['radio', 'checkbox'].includes(c.type)).map(c => c.id)`, &small))
	if len(small) > 0 {
		t.Errorf("small text in %v", small)
	}
	axeScan(t, ctx, "a narrow packet", "html")

	// Between narrow and wide, a page is drawn at its full size.
	run(t, ctx, emulation.SetDeviceMetricsOverride(960, 640, 1, false))
	eventually(t, ctx, "a full-size page", `document.querySelector('#packet-`+gcPacket+` .paper').getBoundingClientRect().width >= 855`, 2*time.Second)
}

// TestSimpleLayoutKeepsAnswersAndErrors: a switch of layout keeps answers,
// focus, and errors; an error is read with its field until it is fixed; the
// choice is remembered; print is always the court's pages.
func TestSimpleLayoutKeepsAnswersAndErrors(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	sec := `#packet-` + gcPacket
	name := `#p0-GC-PETITION-respondent_name`
	run(t, ctx,
		chromedp.Click(`a[href="#packet=`+gcPacket+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(sec+` .paper`, chromedp.ByQuery),
		chromedp.Click(sec+` .submit`, chromedp.ByQuery))
	described := func(sel string) string {
		return fmt.Sprintf(`(() => { const c = document.querySelector(%q); return c.getAttribute('aria-invalid') === 'true' && (c.getAttribute('aria-describedby') || '').split(' ').some(id => /is required/.test(document.getElementById(id)?.textContent)); })()`, sel)
	}
	kind := `[name="p0-GC-PETITION-appointment_type"]`
	eventually(t, ctx, "errors read with their fields", described(name)+` && `+described(kind), 2*time.Second)

	// Switch by keyboard; the errors move with the controls.
	run(t, ctx, chromedp.Focus(sec+` .layout-toggle`, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter), chromedp.WaitVisible(sec+` .simple `+name, chromedp.ByQuery))
	eventually(t, ctx, "errors kept", described(name)+` && `+described(kind)+` && !!document.querySelector('`+sec+` .simple [data-group="appointment_type"][data-invalid]')`, 2*time.Second)

	// An error's link leads to the field; an answer clears its error.
	run(t, ctx, chromedp.Click(sec+` .errors a`, chromedp.ByQuery))
	eventually(t, ctx, "the first error's field", `document.activeElement.closest('.simple') && document.activeElement.getAttribute('aria-invalid') === 'true'`, 2*time.Second)
	run(t, ctx, chromedp.SendKeys(name, "Avery Q. Testperson", chromedp.ByQuery), chromedp.Click(kind, chromedp.ByQuery))
	eventually(t, ctx, "errors cleared", `['`+name+`', '`+kind+`'].every(s => { const c = document.querySelector(s); return !c.hasAttribute('aria-invalid') && !/error/.test(c.getAttribute('aria-describedby') || ''); }) && !document.querySelector('`+sec+` [data-group="appointment_type"][data-invalid]')`, 2*time.Second)
	run(t, ctx, chromedp.Click(sec+` .simple .field-help`, chromedp.ByQuery), chromedp.WaitVisible(`#field-help[open]`, chromedp.ByQuery), chromedp.KeyEvent(kb.Escape))

	// Print shows the pages, with the answers, and then the column returns.
	run(t, ctx, chromedp.Focus(name, chromedp.ByQuery), chromedp.Evaluate(`window.dispatchEvent(new Event('beforeprint'))`, nil))
	eventually(t, ctx, "pages in print", `document.querySelector('.paper `+name+`')?.value === 'Avery Q. Testperson'`, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`window.dispatchEvent(new Event('afterprint'))`, nil))
	eventually(t, ctx, "the column and focus again", `document.querySelector('.simple `+name+`') === document.activeElement`, 2*time.Second)

	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(sec+` .simple `+name, chromedp.ByQuery))
	eventually(t, ctx, "the answer and the layout remembered", `document.querySelector('`+name+`').value === 'Avery Q. Testperson'`, 3*time.Second)

	// The whole packet can be filed from the simple layout.
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(fillPacket, gcPacket), nil), chromedp.Click(sec+` .submit`, chromedp.ByQuery))
	eventually(t, ctx, "receipt", `!document.getElementById('receipt').hidden && document.querySelector('#receipt .receipt-number').textContent.startsWith('WEB-')`, 5*time.Second)
}

// TestCompletedFormReadsAloud checks what a browser's accessibility tree
// says for a completed form's document: its headings and each option's state.
func TestCompletedFormReadsAloud(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx, chromedp.Navigate(base+"/try/forms/examples/CA-GC-310.svg"))
	var lang string
	run(t, ctx, chromedp.Evaluate(`document.documentElement.getAttribute('lang')`, &lang))
	if lang != "en" {
		t.Errorf("document language %q", lang)
	}
	var tree struct {
		Nodes []struct {
			Ignored bool
			Role    struct{ Value string }
			Name    struct{ Value string }
		}
	}
	run(t, ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		var raw json.RawMessage
		if err := chromedp.FromContext(ctx).Target.Execute(ctx, "Accessibility.getFullAXTree", nil, &raw); err != nil {
			return err
		}
		return json.Unmarshal(raw, &tree)
	}))
	got := map[string]bool{}
	for _, n := range tree.Nodes {
		if !n.Ignored {
			got[n.Role.Value+" "+n.Name.Value] = true
		}
	}
	for _, want := range []string{"heading Petition for Appointment of Probate Conservator", "heading 2. Appointment requested"} {
		if !got[want] {
			t.Errorf("the accessibility tree lacks %q", want)
		}
	}
	if !got["image Person: selected"] && !got["image Person: not selected"] && !got["img Person: selected"] && !got["img Person: not selected"] {
		t.Errorf("the option Person does not say whether it is selected: %v", got)
	}
}
