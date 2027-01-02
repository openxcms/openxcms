package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// outside lists what a view shows past the window's side edges, or cuts off
// at the edge of its own drawing.
const outside = `(() => {
  const W = document.documentElement.clientWidth, out = [];
  if (document.documentElement.scrollWidth > W) out.push('page is ' + document.documentElement.scrollWidth + ' wide');
  for (const n of document.querySelectorAll('.app :is(text, input, button, select, a, .hit, .section-card)')) {
    if (!n.getClientRects().length || n.closest('.sr-only') || !n.checkVisibility()) continue;
    const r = n.getBoundingClientRect();
    if (!r.width || !r.height) continue;
    if (r.left < -1 || r.right > W + 1) out.push((n.getAttribute('class') || n.tagName) + ' "' + n.textContent.slice(0, 30) + '" at ' + Math.round(r.left) + '-' + Math.round(r.right));
    const s = n.closest('svg')?.getBoundingClientRect();
    if (s && (r.right > s.right + 1 || r.bottom > s.bottom + 1)) out.push((n.getAttribute('class') || n.tagName) + ' "' + n.textContent.slice(0, 30) + '" cut by its drawing');
  }
  return [...new Set(out)].slice(0, 12);
})()`

func resize(t *testing.T, ctx context.Context, w, h int64) {
	t.Helper()
	run(t, ctx, emulation.SetDeviceMetricsOverride(w, h, 1, false))
	eventually(t, ctx, "resized", fmt.Sprintf(`window.innerWidth === %d`, w), 2*time.Second)
	run(t, ctx, chromedp.Sleep(150*time.Millisecond))
}

func shot(t *testing.T, ctx context.Context, name string) {
	dir := os.Getenv("OPENXCMS_SHOTS") // to look at the pages by eye
	if dir == "" {
		return
	}
	var png []byte
	run(t, ctx, chromedp.FullScreenshot(&png, 100))
	_ = os.WriteFile(filepath.Join(dir, name+".png"), png, 0o600)
}

// TestWorkspaceReflows: at 200% zoom and at 320 pixels (WCAG 1.4.4, 1.4.10)
// every view shows one pane at a time with nothing cut off, choosing an item
// opens the next pane, and a button leads back to it.
func TestWorkspaceReflows(t *testing.T) {
	base := site(t, true)
	const marenID = "2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb" // the system administrator
	seen := map[string]bool{}
	for _, u := range [][2]string{{"clerk", rosaID}, {"judge", danielID}, {"admin", marenID}} {
		who := u[0]
		ctx := browser(t, base, u[1])
		var views []string
		run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.rail-item[role="tab"]:not([hidden])')].map(n => n.dataset.view)`, &views))
		for _, size := range [][2]int64{{720, 450}, {320, 256}} {
			resize(t, ctx, size[0], size[1])
			for _, v := range views {
				if key := fmt.Sprint(v, size[0]); seen[key] && v != "week" { // the judge's week has hearings
					continue
				} else {
					seen[key] = true
				}
				name := fmt.Sprintf("%s %s at %d", who, v, size[0])
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector('.rail-item[data-view=%q]').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, v), nil))
				for step := 0; ; step++ {
					eventually(t, ctx, name+" drawn", fmt.Sprintf(`!!document.querySelector('#view-%s .pane.current svg.pane-svg').childElementCount && !document.querySelector('#view-%s .pane.current').textContent.includes('Loading')`, v, v), 4*time.Second)
					run(t, ctx, chromedp.Sleep(150*time.Millisecond))
					var bad []string
					run(t, ctx, chromedp.Evaluate(outside, &bad))
					if len(bad) > 0 {
						t.Errorf("%s, step %d: %v", name, step, bad)
					}
					if v == "dashboard" {
						var short []string
						run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.tile-primary')].filter(n => n.querySelector('title')).map(n => n.firstChild.textContent).filter(s => s.length < 20)`, &short))
						if len(short) > 0 {
							t.Errorf("%s: titles cut short: %v", name, short)
						}
					}
					shot(t, ctx, fmt.Sprintf("%s-%d-%d", v, size[0], step))
					axeScan(t, ctx, name, "html")
					var next string
					run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
					  const pane = document.querySelector('#view-%s .pane.current'), item = pane.querySelector('[data-id]:is([role=treeitem], [role=option])');
					  if (!item) return '';
					  item.dispatchEvent(new MouseEvent('click', { bubbles: true }));
					  const now = document.querySelector('#view-%s .pane.current');
					  return now === pane ? 'stuck' : document.activeElement === now ? 'opened' : 'opened without focus';
					})()`, v, v), &next))
					if next == "" {
						break
					}
					if next != "opened" {
						t.Fatalf("%s, step %d: choosing an item: %s", name, step, next)
					}
				}
				var back string
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
				  const b = document.querySelector('#view-%s .pane-back');
				  if (!b || b.hidden) return document.querySelector('#view-%s .pane.current') === document.querySelector('#view-%s .pane') ? '' : 'no way back';
				  const pane = document.querySelector('#view-%s .pane.current');
				  if (!b.textContent.startsWith('Back to ')) return b.textContent;
				  b.querySelector('button').click();
				  return document.querySelector('#view-%s .pane.current') === pane ? 'still there' : document.activeElement.dataset.id ? '' : 'focus lost';
				})()`, v, v, v, v, v), &back))
				if back != "" {
					t.Errorf("%s: back: %s", name, back)
				}
			}
			// Menus and dialogs taller than the window scroll with the page.
			run(t, ctx,
				chromedp.Evaluate(`document.querySelector('.menu-title:not([hidden])').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil),
				chromedp.Sleep(100*time.Millisecond))
			var hidden bool
			run(t, ctx, chromedp.Evaluate(`(() => { const last = [...document.querySelectorAll('.menu-popup:not([hidden]) .menu-item:not([hidden])')].pop(); last.focus(); const r = last.getBoundingClientRect(); return r.bottom > window.innerHeight + 1 || r.top < 0 || r.right > window.innerWidth; })()`, &hidden))
			if hidden {
				t.Errorf("%s at %d: the menu's last item cannot be reached", who, size[0])
			}
			shot(t, ctx, fmt.Sprintf("menu-%s-%d", who, size[0]))
			run(t, ctx, chromedp.KeyEvent(kb.Escape))
		}
		// Wide again, the panes are side by side.
		resize(t, ctx, 1440, 900)
		var ok bool
		run(t, ctx, chromedp.Evaluate(`getComputedStyle(document.body).overflow === 'hidden' && [...document.querySelectorAll('.view:not([hidden]) .pane')].every(p => p.getClientRects().length) && !document.querySelector('.view:not([hidden]) .pane-back:not([hidden])')`, &ok))
		if !ok {
			t.Errorf("%s: the wide layout did not come back", who)
		}
	}
}

// TestWorkspaceHeadings: every view has one main heading, and its panes,
// sections, and tiles have headings under it (WCAG 1.3.1).
func TestWorkspaceHeadings(t *testing.T) {
	ctx := browser(t, site(t, true), rosaID)
	headings := func() (out []string) {
		run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.view:not([hidden]) :is(h1, h2, h3, [role=heading])')].filter(n => n.checkVisibility() && n.textContent.trim()).map(n => (n.getAttribute('aria-level') || n.tagName[1]) + ' ' + n.textContent.trim())`, &out))
		return out
	}
	has := func(list []string, want string) bool {
		for _, h := range list {
			if h == want {
				return true
			}
		}
		return false
	}
	got := headings()
	for _, want := range []string{"1 Dashboard", "2 My queues", "2 Quick actions"} {
		if !has(got, want) {
			t.Errorf("the dashboard has no heading %q: %v", want, got)
		}
	}
	openView(t, ctx, "cases")
	run(t, ctx, chromedp.WaitVisible(`#pane-cases-list .row`, chromedp.ByQuery), chromedp.Click(`#pane-cases-list .row`, chromedp.ByQuery), chromedp.WaitVisible(`#view-cases .detail-title`, chromedp.ByQuery))
	got = headings()
	levels := map[byte]int{}
	for i, h := range got {
		levels[h[0]]++
		if i > 0 && h[0] > got[i-1][0]+1 {
			t.Errorf("a level is skipped before %q: %v", h, got)
		}
	}
	if levels['1'] != 1 || levels['2'] < 3 || levels['3'] < 3 {
		t.Errorf("a case's headings: %v", got)
	}
	axeScan(t, ctx, "a case with headings", "html")
}

// TestRefusalsStay: a refusal is shown in full until the user dismisses it,
// with the keyboard too (WCAG 2.2.1).
func TestRefusalsStay(t *testing.T) {
	reason := "The petition cannot be accepted yet because its verification is unsigned and the proposed guardian's background check has not been received by the court"
	ctx := browser(t, site(t, true), rosaID, `(() => {
	  const real = window.fetch;
	  window.fetch = (u, o) => String(u).endsWith('/api/v1/commands') && o?.method === 'POST'
	    ? Promise.resolve(new Response(JSON.stringify({ commandId: 'c-1' }), { status: 202 }))
	    : String(u).endsWith('/api/v1/commands/c-1')
	      ? Promise.resolve(new Response(JSON.stringify({ type: 'commandOutcome', commandId: 'c-1', outcome: 'rejected', reason: `+fmt.Sprintf("%q", reason)+` }), { status: 200 }))
	      : real(u, o);
	})()`)
	openView(t, ctx, "queues")
	run(t, ctx, chromedp.WaitVisible(`#pane-queues-list .row`, chromedp.ByQuery), chromedp.Click(`#pane-queues-list .row`, chromedp.ByQuery))
	eventually(t, ctx, "a command", `!!document.querySelector('#view-queues [data-command="task.assignToMe"]:not([aria-disabled="true"])')`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#view-queues [data-command="task.assignToMe"]').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, ctx, "the refusal", toastHas(reason), 6*time.Second)
	run(t, ctx, chromedp.Sleep(6*time.Second))
	eventually(t, ctx, "the refusal is still there, whole", toastHas(reason)+` && !document.querySelector('.toast.kept').textContent.includes('…')`, time.Second)
	eventually(t, ctx, "progress has passed", `document.querySelectorAll('.toast').length === 1`, 4*time.Second)
	axeScan(t, ctx, "a kept message", "html")
	shot(t, ctx, "refusal")
	run(t, ctx,
		chromedp.Evaluate(`document.querySelector('#pane-queues-list .row').focus(); document.querySelector('.toast-close').focus()`, nil),
		chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "dismissed, with focus back", `!document.querySelector('.toast.kept') && document.activeElement.classList.contains('row')`, time.Second)
}

// sessionScript plays a server whose session is about to end.
const sessionScript = `(() => {
  const real = window.fetch;
  window.play = window.play || { endsIn: 90, extendable: true, status: 200, asks: 0, extended: 0 };
  window.fetch = (u, o) => {
    if (!String(u).endsWith('/api/v1/auth/session')) {
      if (window.play.status === 401 && String(u).endsWith('/api/v1/me')) return Promise.resolve(new Response(JSON.stringify({ error: 'x', signIn: '/try/' }), { status: 401 }));
      return real(u, o);
    }
    window.play.asks++;
    if (o?.method === 'POST') { window.play.extended++; window.play.endsIn = 1800; }
    return Promise.resolve(new Response(JSON.stringify({ endsIn: window.play.endsIn, extendable: window.play.extendable }), { status: window.play.status }));
  };
})()`

// TestSessionWarning: before the session ends the user is asked, and can
// stay signed in with one key (WCAG 2.2.1); once it has ended the page is
// covered.
func TestSessionWarning(t *testing.T) {
	ctx := browser(t, site(t, true), rosaID, sessionScript)
	eventually(t, ctx, "the warning, focused", `document.querySelector('.session-dialog')?.open && document.activeElement.textContent === 'Stay signed in' && /signed out at \d+:\d\d/.test(document.querySelector('#session-text').textContent)`, 4*time.Second)
	axeScan(t, ctx, "the session warning", "html")
	shot(t, ctx, "session-warning")
	run(t, ctx, chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "still signed in", `window.play.extended === 1 && !document.querySelector('.session-dialog')`, 2*time.Second)

	run(t, ctx, chromedp.Evaluate(`window.play.status = 401; document.dispatchEvent(new Event('visibilitychange'))`, nil))
	eventually(t, ctx, "signed out", `document.querySelector('.session-dialog.ended')?.open && document.activeElement.textContent === 'Sign in again'`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent(kb.Escape))
	eventually(t, ctx, "the page stays covered", `document.querySelector('.session-dialog.ended')?.open`, time.Second)
	shot(t, ctx, "session-ended")
}

// TestFormDraftSurvivesSessionEnd: a session that runs out leaves the
// filer's answers in the tab, for the same person to come back to.
func TestFormDraftSurvivesSessionEnd(t *testing.T) {
	base := site(t, true)
	ctx := formsPage(t, base, rosaID)
	run(t, ctx, chromedp.Evaluate(`location.hash = '#packet=`+gcPacket+`'`, nil), chromedp.WaitVisible(`#packet-`+gcPacket+` .form input[type=text]`, chromedp.ByQuery))
	run(t, ctx,
		chromedp.Evaluate(`(() => { const i = document.querySelector('#packet-`+gcPacket+` .form input[type=text]'); i.value = 'Fictional answer'; i.dispatchEvent(new Event('input', { bubbles: true })); window.fieldId = i.id; })()`, nil))
	var id string
	run(t, ctx, chromedp.Evaluate(`window.fieldId`, &id))
	eventually(t, ctx, "a kept draft", `Object.values(sessionStorage).some(v => v.includes('Fictional answer'))`, 2*time.Second)
	run(t, ctx,
		chromedp.Evaluate(sessionScript+`; window.play.status = 401; window.dispatchEvent(new Event('focus'))`, nil))
	eventually(t, ctx, "sent to sign in", `location.pathname === '/try/'`, 4*time.Second)
	run(t, ctx, chromedp.Navigate(base+"/workspace/forms/#packet="+gcPacket))
	eventually(t, ctx, "the draft is back", fmt.Sprintf(`document.getElementById(%q)?.value === 'Fictional answer'`, id), 4*time.Second)
}

// TestStatusBarText: wrapping the status bar at any width, down to one that
// splits words, never changes what it says.
func TestStatusBarText(t *testing.T) {
	ctx := browser(t, site(t, true), rosaID)
	texts := `[...document.querySelectorAll('.status-item:not([hidden]) text')].map(n => n.textContent).join('|')`
	var want string
	run(t, ctx, chromedp.Evaluate(texts, &want))
	if !strings.Contains(want, "Replica lag 42 ms") {
		t.Fatalf("status bar: %q", want)
	}
	for _, w := range []int64{720, 60, 320, 1440} {
		resize(t, ctx, w, 700)
		var got string
		run(t, ctx, chromedp.Evaluate(texts, &got))
		if got != want {
			t.Errorf("at %d the status bar says %q, not %q", w, got, want)
		}
	}
	shot(t, ctx, "status-1440")
	resize(t, ctx, 320, 640)
	shot(t, ctx, "status-320")
}

// TestDialogsInANarrowWindow: a dialog taller than the window can be
// scrolled to its buttons, and nothing in it is cut off.
func TestDialogsInANarrowWindow(t *testing.T) {
	ctx := browser(t, site(t, true), rosaID)
	openView(t, ctx, "cases")
	run(t, ctx, chromedp.WaitVisible(`#pane-cases-list .row`, chromedp.ByQuery), chromedp.Click(`#pane-cases-list .row`, chromedp.ByQuery), chromedp.WaitVisible(`#view-cases .detail-title`, chromedp.ByQuery))
	for _, size := range [][2]int64{{720, 450}, {320, 256}} {
		resize(t, ctx, size[0], size[1])
		// Zooming keeps the pane in use: here the list, whose row has focus.
		run(t, ctx, chromedp.Evaluate(`(() => { const r = document.querySelector('#pane-cases-list.current .row[aria-selected="true"]'); if (r) r.dispatchEvent(new MouseEvent('click', { bubbles: true })); })()`, nil))
		eventually(t, ctx, "the case", `!!document.querySelector('#view-cases .pane.current .detail-title')`, 2*time.Second)
		for _, id := range []string{"docket.addEntry", "order.enter", "flag.case"} {
			name := fmt.Sprintf("%s at %d", id, size[0])
			run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector('#view-cases .detail-actions [data-command=%q]').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, id), nil))
			eventually(t, ctx, name+" open", `!!document.querySelector('.dialog .btn')`, 3*time.Second)
			run(t, ctx, chromedp.Sleep(100*time.Millisecond))
			var bad []string
			run(t, ctx, chromedp.Evaluate(`(() => {
			  const out = [], W = document.documentElement.clientWidth;
			  if (document.documentElement.scrollWidth > W) out.push('scrolls sideways');
			  for (const n of document.querySelectorAll('.dialog :is(.dialog-card, .btn, .detail-title, .dialog-form :is(input, select, textarea, label))')) {
			    n.scrollIntoView({ block: 'nearest' });
			    const r = n.getBoundingClientRect(), card = document.querySelector('.dialog-card').getBoundingClientRect();
			    if (!r.width) continue;
			    if (r.left < card.left - 1 || r.right > card.right + 1) out.push(n.getAttribute('class') || n.tagName);
			    if (!n.matches('.dialog-card') && (r.top < -1 || r.bottom > window.innerHeight + 1) && r.height < window.innerHeight) out.push('out of reach: ' + (n.textContent || n.tagName));
			  }
			  return out;
			})()`, &bad))
			if len(bad) > 0 {
				t.Errorf("%s: %v", name, bad)
			}
			axeScan(t, ctx, name, "html")
			shot(t, ctx, fmt.Sprintf("dialog-%s-%d", id, size[0]))
			run(t, ctx, chromedp.KeyEvent(kb.Escape))
			eventually(t, ctx, name+" closed", `!document.querySelector('.dialog')`, time.Second)
		}
	}
}

// TestNamesHoldWhatIsShown: in every view of every kind of user, with an item
// chosen and each menu open, a control's name holds the words it shows, in
// their order (WCAG 2.5.3), so that a user can speak them to reach it. Text
// cut to fit is named whole.
func TestNamesHoldWhatIsShown(t *testing.T) {
	base := site(t, true)
	for _, u := range [][2]string{{"clerk", rosaID}, {"judge", celiaID}, {"admin", "2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb"}} {
		t.Run(u[0], func(t *testing.T) {
			ctx := browser(t, base, u[1])
			var views, menus []string
			run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.rail-item[role="tab"]:not([hidden])')].map(n => n.dataset.view)`, &views))
			for _, v := range views {
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector('.rail-item[data-view=%q]').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, v), nil))
				eventually(t, ctx, v+" drawn", fmt.Sprintf(`!!document.querySelector('#view-%s svg.pane-svg').childElementCount && !document.querySelector('#view-%s').textContent.includes('Loading')`, v, v), 5*time.Second)
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector('#view-%s .row[role=option]')?.dispatchEvent(new MouseEvent('click', { bubbles: true }))`, v), nil), chromedp.Sleep(250*time.Millisecond))
				axeScan(t, ctx, u[0]+" "+v, "body")
			}
			var cut []string
			run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('[aria-label] text > title')].map(n => [n.textContent, n.closest('[aria-label]')]).filter(([s, g]) => /^(button|option|link|treeitem|tab)$/.test(g.getAttribute('role')) && !g.getAttribute('aria-label').includes(s.trim())).map(([s]) => s)`, &cut))
			if len(cut) > 0 {
				t.Errorf("names without the whole of their cut text: %v", cut)
			}
			run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.menu-title:not([hidden])')].map(n => n.dataset.menu)`, &menus))
			if len(menus) == 0 {
				t.Fatal("no menus")
			}
			for _, m := range menus {
				run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector('.menu-title[data-menu=%q]').dispatchEvent(new MouseEvent('click', { bubbles: true }))`, m), nil))
				eventually(t, ctx, m+" menu", fmt.Sprintf(`!document.querySelector('#menu-%s').hidden`, m), 2*time.Second)
				axeScan(t, ctx, u[0]+" "+m+" menu", "#menu-"+m)
				run(t, ctx, chromedp.KeyEvent(kb.Escape))
			}
		})
	}
}
