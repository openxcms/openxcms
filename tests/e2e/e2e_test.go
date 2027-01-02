// Package e2e drives the generated UI in a headless browser against the
// development server. Tests run only when OPENXCMS_ENV=DEV, and skip when no
// Chrome or Chromium is found. Set OPENXCMS_CHROME to the browser binary if it
// is not on PATH.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"openxcms/internal/devdata"
	"openxcms/internal/devserver"
	"openxcms/internal/forms"
	"openxcms/internal/testenv"
	"openxcms/internal/uigen"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const (
	rosaID   = "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11"
	danielID = "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22"
	root     = "../.."
)

var data = devdata.Generate(7, 3000)

func browserPath(t *testing.T) string {
	if p := os.Getenv("OPENXCMS_CHROME"); p != "" {
		return p
	}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "headless_shell"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	t.Skip("no Chrome or Chromium found; set OPENXCMS_CHROME to run end-to-end tests")
	return ""
}

// site generates the UI and serves it with the development server under /natcms.
func site(t *testing.T, dev bool) string {
	t.Helper()
	return siteWithFormFinder(t, dev, nil)
}

func siteWithFormFinder(t *testing.T, dev bool, finder http.Handler) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("go", "run", "./cmd/uigen", "-spec", "ui/specs/clerk.ui.yaml", "-out", dir,
		"-api-base", "/workspace", "-home-href", "/", "-assets", "ui/assets", "-roles", "ui/roles/clerk.roles.json", fmt.Sprintf("-dev=%t", dev))
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate UI: %v\n%s", err, output)
	}
	// The court forms page, served under the workspace as on the development host.
	cmd = exec.Command("go", "run", "./cmd/formgen", "-out", filepath.Join(dir, "forms"), "-api-base", "/workspace", "-home-href", "/")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate forms page: %v\n%s", err, output)
	}
	// The judges' order page (ADR 0032), served under the workspace.
	cmd = exec.Command("go", "run", "./cmd/formgen", "-orders", "-out", filepath.Join(dir, "orders"), "-api-base", "/workspace", "-home-href", "/")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate order page: %v\n%s", err, output)
	}
	// The public portal, served under the workspace as on the development host.
	cmd = exec.Command("go", "run", "./cmd/portalgen", "-out", filepath.Join(dir, "portal"), "-api-base", "/workspace", "-home-href", "/try/")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate portal: %v\n%s", err, output)
	}
	// The demo start page, served at /try/ as on the development host.
	demoDir := t.TempDir()
	cmd = exec.Command("go", "run", "./cmd/demogen", "-out", demoDir, "-home-href", "/")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate demo: %v\n%s", err, output)
	}
	// The home page, served at the site root as on the development host.
	homeDir := t.TempDir()
	cmd = exec.Command("go", "run", "./cmd/splashgen", "-out", homeDir, "-try-href", "/try/", "-docs-href", "/docs/")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate home page: %v\n%s", err, output)
	}
	lib, err := forms.Load(filepath.Join(root, "definitions/forms"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "ui/preview/clerk.preview.json"))
	if err != nil {
		t.Fatal(err)
	}
	var preview map[string]json.RawMessage
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	spec, err := uigen.Load(filepath.Join(root, "ui/specs/clerk.ui.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	roles, err := uigen.LoadRoles(filepath.Join(root, "ui/roles/clerk.roles.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := devserver.New(devserver.Config{Base: "/workspace", Preview: preview, Web: dir, Data: data, Forms: lib, FormFinder: finder, Spec: spec, Roles: roles})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/try/", http.StripPrefix("/try", http.FileServer(http.Dir(demoDir))))
	home := http.FileServer(http.Dir(homeDir))
	mux.Handle("GET /{$}", home)
	mux.Handle("GET /splash.css", home)
	mux.Handle("/", srv.Handler())
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)
	return hs.URL
}

// browser starts a separate browser (its own cookies), signed in as userID.
func browser(t *testing.T, base, userID string, preload ...string) context.Context {
	t.Helper()
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browserPath(t)), chromedp.NoSandbox, chromedp.WindowSize(1440, 900))
	alloc, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancelCtx := chromedp.NewContext(alloc)
	ctx, cancelTimeout := context.WithTimeout(ctx, 3*time.Minute)
	t.Cleanup(func() { cancelTimeout(); cancelCtx(); cancelAlloc() })
	host := strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://")
	host = strings.Split(host, ":")[0]
	for _, script := range preload {
		run(t, ctx, chromedp.ActionFunc(func(ctx context.Context) error {
			_, err := page.AddScriptToEvaluateOnNewDocument(script).Do(ctx)
			return err
		}))
	}
	run(t, ctx,
		network.Enable(),
		chromedp.ActionFunc(func(ctx context.Context) error {
			return network.SetCookie("natcms_dev_user", userID).WithDomain(host).WithPath("/workspace/").Do(ctx)
		}),
		chromedp.Navigate(base+"/workspace/"),
		// The role's start page: the dashboard, the hearing calendar for a
		// judge or courtroom clerk, Cases for a court investigator, or
		// Payments for a fiscal clerk.
		chromedp.WaitVisible(`#view-dashboard .tile-row, #view-hearings .pane svg > g, #view-cases .pane svg > g, #view-payments .pane svg > g, #view-users .pane svg > g`, chromedp.ByQuery),
	)
	return ctx
}

// openView switches to a view from the rail and waits for its list or first pane.
func openView(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	run(t, ctx,
		chromedp.Click(`.rail-item[data-rail-id="`+id+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#view-`+id+` .pane svg > g`, chromedp.ByQuery),
	)
}

func run(t *testing.T, ctx context.Context, actions ...chromedp.Action) {
	t.Helper()
	if err := chromedp.Run(ctx, actions...); err != nil {
		t.Fatal(err)
	}
}

// eventually polls a JavaScript expression until it returns true.
// clickCommand clicks a command button once it is drawn. It clicks through
// the page, because a pane redraw may replace the button between a lookup
// and a mouse click.
func clickCommand(sel string) chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		js := fmt.Sprintf(`(() => { const n = document.querySelector(%q); if (!n) return false; n.dispatchEvent(new MouseEvent('click', { bubbles: true })); return true; })()`, sel)
		for deadline := time.Now().Add(5 * time.Second); ; {
			var ok bool
			if err := chromedp.Evaluate(js, &ok).Do(ctx); err != nil {
				return err
			}
			if ok {
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("no %s", sel)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

func eventually(t *testing.T, ctx context.Context, what, js string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		var ok bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(js, &ok)); err == nil && ok {
			return
		}
		if time.Now().After(deadline) {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`(() => { const v = [...document.querySelectorAll('.view')].find(v => !v.hidden); const titles = [...document.querySelectorAll('.detail-title')].map(n => n.parentNode.closest('.pane').id + ': ' + n.textContent); return 'visible view: ' + (v && v.id) + ' | titles: ' + titles.join(' ; ') + (window.workspaceState ? ' | ' + workspaceState() : ''); })()`, &state))
			t.Fatalf("%s: not true within %v: %s\npage: %s", what, within, js, state)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func avatarHref(t *testing.T, ctx context.Context) string {
	var href string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.menubar-user .avatar-img').getAttribute('href') || ''`, &href))
	return href
}

func TestUserSwitcherInDevBuild(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	eventually(t, ctx, "Rosa's picture loads", `!document.querySelector('.menubar-user .avatar-img').hasAttribute('hidden')`, 5*time.Second)
	if h := avatarHref(t, ctx); !strings.HasSuffix(h, "rosa-okafor.svg") {
		t.Fatalf("avatar %q", h)
	}
	var size string
	run(t, ctx, chromedp.Evaluate(`(() => { const r = document.querySelector('.menubar-user .avatar-img').getBoundingClientRect(); return r.width + 'x' + r.height; })()`, &size))
	if size != "28x28" {
		t.Fatalf("avatar is %s, want 28x28", size)
	}
	run(t, ctx,
		chromedp.Click(`.menubar-user`, chromedp.ByQuery),
		chromedp.WaitVisible(`#user-menu .user-option[data-user-id="`+danielID+`"]`, chromedp.ByQuery),
		chromedp.Click(`#user-menu .user-option[data-user-id="`+danielID+`"]`, chromedp.ByQuery),
	)
	// The page reloads signed in as Daniel.
	eventually(t, ctx, "signed in as Daniel", `(document.querySelector('.menubar-user .avatar-img').getAttribute('href') || '').endsWith('daniel-whitfield.svg')`, 5*time.Second)
	var label string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.menubar-user').getAttribute('aria-label')`, &label))
	if label != "Signed in as Daniel Whitfield" {
		t.Fatalf("aria-label %q", label)
	}
}

func TestNoUserSwitcherInProductionBuild(t *testing.T) {
	base := site(t, false)
	ctx := browser(t, base, rosaID)
	var role string
	var menus int
	run(t, ctx,
		chromedp.Evaluate(`document.querySelector('.menubar-user').getAttribute('role')`, &role),
		chromedp.Click(`.menubar-user`, chromedp.ByQuery),
		chromedp.Sleep(200*time.Millisecond),
		chromedp.Evaluate(`document.querySelectorAll('#user-menu').length`, &menus),
	)
	if role != "img" || menus != 0 {
		t.Fatalf("production build: role %q, user menus %d", role, menus)
	}
}

func TestSearchOnEveryKeypress(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	c := data.Cases[17]
	query := c.Number
	// Type one key at a time; results must follow each keypress.
	for i := 1; i <= len(query); i++ {
		run(t, ctx, chromedp.SendKeys(`#search`, query[i-1:i], chromedp.ByID))
		if i == 4 {
			eventually(t, ctx, "results after 4 keys", `document.querySelectorAll('.lookup-row').length > 0`, 2*time.Second)
		}
	}
	eventually(t, ctx, "exact case first", fmt.Sprintf(`(() => { const r = document.querySelector('.lookup-row .lookup-subtitle'); return !!r && (r.textContent + (r.querySelector('title') ? r.querySelector('title').textContent : '')).includes(%q); })()`, c.Number), 2*time.Second)
	run(t, ctx, chromedp.SendKeys(`#search`, "\r", chromedp.ByID))
	eventually(t, ctx, "case opens in Cases", fmt.Sprintf(`!document.getElementById('view-cases').hidden && [...document.querySelectorAll('#pane-cases-reading .detail-title')].some(n => (n.textContent + (n.querySelector('title') ? n.querySelector('title').textContent : '')).includes(%q))`, c.Caption), 5*time.Second)

	// A party search opens the Parties view.
	var party devdata.Party
	for _, p := range data.Parties {
		if len(data.CasesOf(p.ID)) > 0 {
			party = p
			break
		}
	}
	run(t, ctx, chromedp.SendKeys(`#search`, party.GivenName+" "+party.Family, chromedp.ByID))
	eventually(t, ctx, "party result", `[...document.querySelectorAll('.lookup-kind')].some(n => n.textContent === 'Party')`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`(() => { const rows = [...document.querySelectorAll('.lookup-row')]; const i = rows.findIndex(r => r.querySelector('.lookup-kind').textContent === 'Party'); rows[i].dispatchEvent(new PointerEvent('pointerdown', { bubbles: true })); })()`, nil))
	eventually(t, ctx, "party opens in Parties", `!document.getElementById('view-parties').hidden && !!document.querySelector('#pane-parties-reading .detail-title')`, 5*time.Second)
}

func TestMessagesReferencesAndNotesAreInstant(t *testing.T) {
	base := site(t, true)
	rosa, daniel := browser(t, base, rosaID), browser(t, base, danielID)
	for _, ctx := range []context.Context{rosa, daniel} {
		run(t, ctx, chromedp.Click(`.rail-item[data-rail-id="messages"]`, chromedp.ByQuery), chromedp.WaitVisible(`#pane-messages-conversations .nav-item`, chromedp.ByQuery))
	}
	run(t, rosa, chromedp.Click(`#pane-messages-conversations .nav-item[data-id="u-`+danielID+`"]`, chromedp.ByQuery))
	run(t, daniel, chromedp.Click(`#pane-messages-conversations .nav-item[data-id="u-`+rosaID+`"]`, chromedp.ByQuery))

	// Rosa attaches a case found by number, then sends.
	c := data.WithoutConfidential().Cases[3]
	run(t, rosa,
		chromedp.WaitVisible(`#pane-messages-thread .compose-input:not([disabled])`, chromedp.ByQuery),
		chromedp.Click(`[data-attach]`, chromedp.ByQuery),
		chromedp.WaitVisible(`.attach-input`, chromedp.ByQuery),
		chromedp.SendKeys(`.attach-input`, c.Number, chromedp.ByQuery),
	)
	eventually(t, rosa, "attach results", `document.querySelectorAll('.lookup-row').length > 0`, 3*time.Second)
	run(t, rosa, chromedp.SendKeys(`.attach-input`, "\r", chromedp.ByQuery))
	eventually(t, rosa, "pending reference chip", `document.querySelectorAll('.compose-refs .ref-chip').length === 1`, 2*time.Second)
	const input = "#pane-messages-thread .compose-input"
	run(t, rosa, chromedp.SendKeys(input, "Please look at this case", chromedp.ByQuery),
		chromedp.Click(`#pane-messages-conversations .nav-item[data-id^="g-"]`, chromedp.ByQuery))
	eventually(t, rosa, "other conversation has its own draft", `document.querySelector('#pane-messages-thread .compose-input').value === '' && !document.querySelector('.compose-refs .ref-chip')`, 2*time.Second)
	run(t, rosa, chromedp.Click(`#pane-messages-conversations .nav-item[data-id="u-`+danielID+`"]`, chromedp.ByQuery))
	eventually(t, rosa, "draft text and reference restored", `document.querySelector('#pane-messages-thread .compose-input').value === 'Please look at this case' && !!document.querySelector('.compose-refs .ref-chip')`, 2*time.Second)
	sent := time.Now()
	run(t, rosa, chromedp.SendKeys(input, "\r", chromedp.ByQuery))

	// Daniel sees it without reloading.
	eventually(t, daniel, "message appears for Daniel", `[...document.querySelectorAll('#pane-messages-thread .msg-text')].some(n => n.textContent.includes('Please look at this case'))`, 3*time.Second)
	t.Logf("message visible to the other user after %v", time.Since(sent).Round(time.Millisecond))
	eventually(t, daniel, "reference chip", `document.querySelectorAll('#pane-messages-thread .ref-chip').length === 1`, 2*time.Second)
	run(t, daniel, chromedp.Click(`#pane-messages-thread .ref-chip`, chromedp.ByQuery))
	eventually(t, daniel, "reference opens the case", fmt.Sprintf(`!document.getElementById('view-cases').hidden && [...document.querySelectorAll('#pane-cases-reading .detail-title')].some(n => (n.textContent + (n.querySelector('title') ? n.querySelector('title').textContent : '')).includes(%q))`, c.Caption), 5*time.Second)

	// Rosa adds a note to the same case; Daniel's unread badge rises instantly.
	badge := `(() => { const b = document.querySelector('.rail-item[data-rail-id="messages"] .badge-count text'); return b ? Number(b.textContent) : 0; })()`
	run(t, daniel, chromedp.Click(`.rail-item[data-rail-id="messages"]`, chromedp.ByQuery))
	var before int
	run(t, daniel, chromedp.Sleep(300*time.Millisecond), chromedp.Evaluate(badge, &before))
	run(t, rosa,
		chromedp.SendKeys(`#search`, c.Number, chromedp.ByID),
	)
	eventually(t, rosa, "search result", `document.querySelectorAll('.lookup-row').length > 0`, 3*time.Second)
	run(t, rosa,
		chromedp.SendKeys(`#search`, "\r", chromedp.ByID),
		chromedp.WaitVisible(`#pane-cases-reading .compose-input:not([disabled])`, chromedp.ByQuery),
		chromedp.SendKeys(`#pane-cases-reading .compose-input`, "Called the conservator\r", chromedp.ByQuery),
	)
	eventually(t, rosa, "note shows on the case", `[...document.querySelectorAll('#pane-cases-reading .msg-text')].some(n => n.textContent.includes('Called the conservator'))`, 3*time.Second)
	eventually(t, daniel, "Daniel's badge counts the note", fmt.Sprintf(`%s === %d`, badge, before+1), 3*time.Second)
}

func TestCommandOutcomeDelivery(t *testing.T) {
	base := site(t, true)
	for _, mode := range []string{"event-first", "acceptance-first", "disconnect", "reconcile"} {
		t.Run(mode, func(t *testing.T) {
			// Control delivery order at the browser boundary. Both transports
			// still talk to the devserver, including the recovery GET.
			hook := fmt.Sprintf(`
				const mode = %q;
				let releaseAcceptance;
				const eventSeen = new Promise(resolve => releaseAcceptance = resolve);
				window.statusReads = 0;
				window.WebSocket = class extends WebSocket {
				  constructor(...args) {
				    super(...args);
				    window.eventsSocket = this;
				    this.addEventListener('message', e => {
				      if (JSON.parse(e.data).type !== 'commandOutcome') return;
				      releaseAcceptance();
				      if (mode === 'event-first') return;
				      e.stopImmediatePropagation();
				      if (mode === 'reconcile') {
				        const event = { ...JSON.parse(e.data), outcome: 'reconciliationPending' };
				        this.onmessage({ data: JSON.stringify(event) });
				      } else if (mode === 'disconnect') this.close();
				      else window.deliver = () => this.onmessage(e);
				    });
				  }
				};
				const originalFetch = window.fetch.bind(window);
				window.fetch = async (url, options) => {
				  if (url.includes('/commands/')) window.statusReads++;
				  const response = await originalFetch(url, options);
				  if (options?.method === 'POST' && url.endsWith('/commands')) {
				    const body = await response.clone().json();
				    window.distinctIDs = body.commandId !== JSON.parse(options.body).requestId;
				    if (mode === 'event-first') await eventSeen;
				    window.accepted = true;
				  }
				  return response;
				};
			`, mode)
			ctx := browser(t, base, rosaID, hook)
			eventually(t, ctx, "events socket is open", `window.eventsSocket?.readyState === 1`, 3*time.Second)
			openView(t, ctx, "queues")
			run(t, ctx,
				chromedp.Click(`#view-queues .row[data-id="t-101"]`, chromedp.ByQuery),
				clickCommand(`#pane-queues-reading .detail-actions [data-command="task.assignToMe"]`),
			)
			eventually(t, ctx, "HTTP acceptance with server ID", `window.accepted && window.distinctIDs`, 3*time.Second)
			if mode == "reconcile" {
				eventually(t, ctx, "uncertain status keeps retry ID", `document.body.textContent.includes("Court staff must verify") && Object.keys(sessionStorage).some(k=> k.startsWith("natcms.workspace.request."))`, 3*time.Second)
				return
			}
			if mode == "acceptance-first" {
				eventually(t, ctx, "command pending before its outcome", `!!window.deliver && !document.querySelector('.status-pending').hasAttribute('hidden')`, time.Second)
				run(t, ctx, chromedp.Evaluate(`window.deliver()`, nil))
			}
			eventually(t, ctx, "command completed", `document.querySelector('.status-pending').hasAttribute('hidden') && document.getElementById('toasts').textContent.includes('Assign to me: done')`, 4*time.Second)
			var reads int
			run(t, ctx, chromedp.Evaluate("window.statusReads", &reads))
			if (reads > 0) != (mode == "disconnect") {
				t.Fatalf("%d status reads in %s", reads, mode)
			}
		})
	}
}

func TestLostCommandAcceptance(t *testing.T) {
	base := site(t, true)
	const hook = `
		const realFetch = window.fetch.bind(window);
		window.acceptedCount = Number(sessionStorage.acceptedCount || 0);
		window.fetch = async (url, options) => {
		  const response = await realFetch(url, options);
		  if (options?.method === 'POST' && url.endsWith('/commands') && response.status === 202) {
		    sessionStorage.acceptedCount = ++window.acceptedCount;
		    window.lastSubmission = JSON.parse(options.body);
		    window.lastCommandID = (await response.clone().json()).commandId;
		    if (window.loseAcceptance) {
		      window.loseAcceptance = false;
		      throw new TypeError('simulated lost acceptance');
		    }
		  }
		  return response;
		};`
	for _, mode := range []string{"retry", "reload", "session change"} {
		t.Run(mode, func(t *testing.T) {
			ctx := browser(t, base, rosaID, hook)
			const input = "#pane-messages-thread .compose-input"
			openThread := func() {
				openView(t, ctx, "messages")
				run(t, ctx, chromedp.Click(`#pane-messages-conversations .nav-item[data-id="u-`+danielID+`"]`, chromedp.ByQuery),
					chromedp.WaitVisible(input+":not([disabled])", chromedp.ByQuery))
			}
			openThread()
			body := "Fictional message for " + mode
			submit := chromedp.SendKeys(input, body+"\r", chromedp.ByQuery)
			run(t, ctx, chromedp.Evaluate("window.loseAcceptance = true", nil), submit)
			eventually(t, ctx, "unknown outcome", `document.querySelector('.dialog')?.textContent.includes('outcome of Send is unknown')`, 3*time.Second)
			var original, commandID string
			run(t, ctx, chromedp.Evaluate("window.lastSubmission.requestId", &original), chromedp.Evaluate("window.lastCommandID", &commandID))
			if original == "" || commandID == "" {
				t.Fatal("lost submission had an empty request or command ID")
			}
			switch mode {
			case "session change":
				// Another tab can switch the session while this dialog is open.
				run(t, ctx, chromedp.Evaluate(`fetch('/workspace/api/v1/dev/session', {
					method: 'POST', headers: {'Content-Type':'application/json'},
					body: JSON.stringify({userId: `+fmt.Sprintf("%q", danielID)+`})
				}).then(r => r.ok)`, nil, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }),
					chromedp.SendKeys(".dialog .btn.primary", "\r", chromedp.ByQuery))
				eventually(t, ctx, "workspace reloaded as the new user without resubmitting", `document.querySelector('.menubar-user')?.getAttribute('aria-label')?.includes('Daniel Whitfield') && window.acceptedCount === 1`, 4*time.Second)
				return
			case "retry":
				axeScan(t, ctx, "unknown command outcome", ".dialog")
				run(t, ctx, chromedp.SendKeys(".dialog .btn.primary", "\r", chromedp.ByQuery))
			case "reload":
				run(t, ctx, chromedp.Reload(), chromedp.WaitVisible("#view-dashboard .tile-row", chromedp.ByQuery))
				openThread()
				// A separate message can complete while the original is unresolved.
				run(t, ctx, chromedp.SendKeys(input, "Separate fictional message\r", chromedp.ByQuery))
				eventually(t, ctx, "different input has its own ID", fmt.Sprintf(`window.lastSubmission?.requestId && window.lastSubmission.requestId !== %q && document.querySelector('.status-pending').hasAttribute('hidden')`, original), 4*time.Second)
				run(t, ctx, submit)
			}
			settled := `window.acceptedCount >= 2 && !document.querySelector('.dialog') && document.querySelector('.status-pending').hasAttribute('hidden')`
			count := fmt.Sprintf(`[...document.querySelectorAll('#pane-messages-thread .msg-text')].filter(n => n.textContent.includes(%q)).length`, body)
			eventually(t, ctx, "original request completed once", fmt.Sprintf(`%s && window.lastSubmission?.requestId === %q && window.lastCommandID === %q && %s === 1`, settled, original, commandID, count), 5*time.Second)
			// Repeating the same action after its outcome is a new command.
			run(t, ctx, submit)
			eventually(t, ctx, "intentional repeat completed", fmt.Sprintf(`%s && window.lastSubmission.requestId !== %q && %s === 2`, settled, original, count), 5*time.Second)
		})
	}
}

func TestMessageComposerAccessibility(t *testing.T) {
	path := os.Getenv("OPENXCMS_AXE")
	if path == "" {
		t.Skip("set OPENXCMS_AXE to axe.min.js for the browser accessibility scan")
	}
	js, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := browser(t, site(t, true), rosaID)
	run(t, ctx, chromedp.Click(`.rail-item[data-rail-id="messages"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#pane-messages-thread .msg-text`, chromedp.ByQuery),
		chromedp.Evaluate(string(js), nil))
	var failures []string
	run(t, ctx, chromedp.Evaluate(axeFailures(`document`), &failures, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	if len(failures) > 0 {
		t.Fatal(failures)
	}
}

// TestFlagFromQueue flags a task from its actions, first to a chosen
// user, then to everyone, and checks the other user's unread badge and the
// flag on the task.
func TestFlagFromQueue(t *testing.T) {
	base := site(t, true)
	rosa, daniel := browser(t, base, rosaID), browser(t, base, danielID)
	badge := `(() => { const b = document.querySelector('.rail-item[data-rail-id="messages"] .badge-count text'); return b ? Number(b.textContent) : 0; })()`
	var before int
	run(t, daniel, chromedp.Sleep(300*time.Millisecond), chromedp.Evaluate(badge, &before))

	// Flag sits right after Return among the task's actions, then Bookmark.
	openView(t, rosa, "queues")
	run(t, rosa, chromedp.Click(`.row[data-id="t-103"]`, chromedp.ByQuery))
	eventually(t, rosa, "task actions", `!!document.querySelector('#pane-queues-reading .detail-actions .cmd-btn')`, 5*time.Second)
	var order []string
	run(t, rosa, chromedp.Evaluate(`[...document.querySelectorAll('#pane-queues-reading .detail-actions .cmd-btn')].map(b => b.dataset.command)`, &order))
	i := 0
	for i < len(order) && order[i] != "filing.return" {
		i++
	}
	if i+2 >= len(order) || order[i+1] != "flag.task" || order[i+2] != "record.bookmark" {
		t.Fatalf("task actions %v: Flag should follow Return, and Bookmark Flag", order)
	}
	flagBtn := `#pane-queues-reading .detail-actions .cmd-btn[data-command="flag.task"]`
	eventually(t, rosa, "Flag enabled", `document.querySelector('`+flagBtn+`').getAttribute('aria-disabled') === 'false'`, 2*time.Second)

	run(t, rosa, chromedp.Click(flagBtn, chromedp.ByQuery), chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery))
	eventually(t, rosa, "Flag waits for a message", `document.querySelector('.dialog .btn.primary').getAttribute('aria-disabled') === 'true'`, time.Second)
	if path := os.Getenv("OPENXCMS_AXE"); path != "" {
		js, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var failures []string
		run(t, rosa, chromedp.Evaluate(string(js), nil), chromedp.Evaluate(axeFailures(`document.querySelector('.dialog')`), &failures, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
		if len(failures) > 0 {
			t.Fatalf("flag dialog accessibility: %v", failures)
		}
	}
	run(t, rosa,
		chromedp.SendKeys(`.dialog-form textarea`, "Fee waiver is missing from this filing.", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog-form input[type="search"]`, "Dan", chromedp.ByQuery),
	)
	eventually(t, rosa, "recipient results", `[...document.querySelectorAll('.lookup-row .lookup-title')].some(n => n.textContent === 'Daniel Whitfield')`, 3*time.Second)
	run(t, rosa, chromedp.SendKeys(`.dialog-form input[type="search"]`, "\r", chromedp.ByQuery))
	eventually(t, rosa, "recipient chip", `[...document.querySelectorAll('.dialog-form .chip')].some(n => n.textContent.startsWith('Daniel Whitfield'))`, 2*time.Second)
	run(t, rosa, chromedp.Click(`.dialog .btn.primary`, chromedp.ByQuery))
	eventually(t, rosa, "dialog closes", `!document.querySelector('.dialog')`, 2*time.Second)

	eventually(t, daniel, "Daniel's badge counts the flag", fmt.Sprintf(`%s === %d`, badge, before+1), 3*time.Second)
	eventually(t, rosa, "flag shows on the task", `[...document.querySelectorAll('#pane-queues-reading .msg-tag')].some(n => n.textContent.includes('Flagged to Daniel Whitfield'))`, 3*time.Second)

	// No recipients: flagged to everyone.
	run(t, rosa, chromedp.Click(flagBtn, chromedp.ByQuery), chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery),
		chromedp.SendKeys(`.dialog-form textarea`, "Hearing needs an interpreter.", chromedp.ByQuery),
		chromedp.Click(`.dialog .btn.primary`, chromedp.ByQuery))
	eventually(t, daniel, "a flag to everyone reaches Daniel", fmt.Sprintf(`%s === %d`, badge, before+2), 3*time.Second)

	// Daniel opens the task: both flags, tagged, and the badge goes back down.
	openView(t, daniel, "queues")
	run(t, daniel, chromedp.Click(`.row[data-id="t-103"]`, chromedp.ByQuery))
	eventually(t, daniel, "both flags on the task", `[...document.querySelectorAll('#pane-queues-reading .msg-tag')].map(n => n.textContent).join('|') === ' · Flagged to Daniel Whitfield| · Flagged to everyone'`, 3*time.Second)
	eventually(t, daniel, "badge back down", fmt.Sprintf(`%s === %d`, badge, before), 3*time.Second)
}

// axeOptions runs the WCAG 2.1 A and AA rules. From 4.14.1, the version CI
// uses, they include that a control's name holds the words it shows (2.5.3).
const axeOptions = `{runOnly:{type:'tag',values:['wcag2a','wcag2aa','wcag21a','wcag21aa']}}`

// axeFailures lists what fails under a root element. axe-core leaves out the
// words of a control that are scrolled out of sight, so a row half below the
// edge of its pane seems to show other words than its name: a control that
// fails that rule is judged again once it is scrolled into view.
func axeFailures(root string) string {
	return `(async () => {
  const options = ` + axeOptions + `, out = [];
  for (const v of (await axe.run(` + root + `, options)).violations) {
    let nodes = v.nodes;
    if (v.id === 'label-content-name-mismatch') {
      nodes = [];
      for (const n of v.nodes) {
        const control = document.querySelector(n.target[0]);
        control.scrollIntoView({ block: 'center' });
        if ((await axe.run(control, { runOnly: [v.id] })).violations.length) nodes.push(n);
      }
    }
    if (nodes.length) out.push(v.id + ' ' + nodes.map(n => n.target).join(', '));
  }
  return out;
})()`
}

// axeScan runs the axe-core WCAG 2.1 A and AA rules on an element when
// OPENXCMS_AXE points at axe.min.js.
func axeScan(t *testing.T, ctx context.Context, what, selector string) {
	t.Helper()
	path := os.Getenv("OPENXCMS_AXE")
	if path == "" {
		return
	}
	js, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var failures []string
	run(t, ctx, chromedp.Evaluate(string(js), nil), chromedp.Evaluate(axeFailures(`document.querySelector(`+fmt.Sprintf("%q", selector)+`)`), &failures, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	if len(failures) > 0 {
		t.Fatalf("%s accessibility: %v", what, failures)
	}
}

// judgeChangeCase finds a case both users can see whose generated history
// reassigns its judge.
func judgeChangeCase(t *testing.T) devdata.Case {
	for _, c := range data.Cases {
		states := devdata.PracticeStates(c.Practice)
		if !c.Confidential && devdata.Hash(c.ID)%3 == 0 && len(states) > 0 && c.State != states[0] {
			return c
		}
	}
	t.Fatal("no case with a judge reassignment")
	return devdata.Case{}
}

// openCase opens a case in the Cases view by searching for its number.
func openCase(t *testing.T, ctx context.Context, c devdata.Case) {
	t.Helper()
	run(t, ctx, chromedp.SendKeys(`#search`, c.Number, chromedp.ByID))
	eventually(t, ctx, "search result", `document.querySelectorAll('.lookup-row').length > 0`, 3*time.Second)
	run(t, ctx, chromedp.SendKeys(`#search`, "\r", chromedp.ByID))
	eventually(t, ctx, "case open", fmt.Sprintf(`!document.getElementById('view-cases').hidden && [...document.querySelectorAll('#pane-cases-reading .detail-title')].some(n => (n.textContent + (n.querySelector('title') ? n.querySelector('title').textContent : '')).includes(%q))`, c.Caption), 5*time.Second)
}

// fieldText reads the value shown for a field label in the case detail.
func fieldText(label string) string {
	return fmt.Sprintf(`(() => { const l = [...document.querySelectorAll('#pane-cases-reading .field-label')].find(n => n.textContent === %q); if (!l) return ''; const v = [...l.parentNode.querySelectorAll('.field-value')].find(n => Math.abs(n.getBBox().y - l.getBBox().y) < 4 && n.getBBox().x > l.getBBox().x); return v ? v.textContent : ''; })()`, label)
}

func TestDashboardIsTheStartPage(t *testing.T) {
	base := site(t, true)
	rosa, daniel := browser(t, base, rosaID), browser(t, base, danielID)
	var titles []string
	run(t, rosa, chromedp.Evaluate(`[...document.querySelectorAll('#view-dashboard .tile-title')].map(n => n.textContent)`, &titles))
	want := []string{"Quick actions", "My queues", "Latest messages", "Flags", "Bookmarks", "Latest changes", "Latest annotations"}
	if strings.Join(titles, "|") != strings.Join(want, "|") {
		t.Fatalf("tiles %v, want %v", titles, want)
	}
	axeScan(t, rosa, "dashboard", "#view-dashboard")

	// A flag from Daniel appears on Rosa's dashboard without a reload.
	openView(t, daniel, "queues")
	run(t, daniel, chromedp.Click(`.row[data-id="t-103"]`, chromedp.ByQuery))
	eventually(t, daniel, "Flag enabled", `document.querySelector('#pane-queues-reading .detail-actions [data-command="flag.task"]')?.getAttribute('aria-disabled') === 'false'`, 5*time.Second)
	run(t, daniel,
		clickCommand(`#pane-queues-reading .detail-actions [data-command="flag.task"]`),
		chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery),
		chromedp.SendKeys(`.dialog-form textarea`, "Appraisal page missing.", chromedp.ByQuery),
		chromedp.Click(`.dialog .btn.primary`, chromedp.ByQuery))
	flagRow := `[...document.querySelectorAll('.tile[aria-label="Flags"] .tile-row')].find(n => n.getAttribute('aria-label').includes('Appraisal page missing.'))`
	eventually(t, rosa, "flag on Rosa's dashboard", "!!"+flagRow, 3*time.Second)
	run(t, rosa, chromedp.Evaluate(flagRow+`.dispatchEvent(new MouseEvent('click', { bubbles: true }))`, nil))
	eventually(t, rosa, "flag opens its task", `!document.getElementById('view-queues').hidden && [...document.querySelectorAll('#pane-queues-reading .msg-text')].some(n => n.textContent.includes('Appraisal page missing.'))`, 5*time.Second)

	// Tile titles open their view.
	openView(t, rosa, "dashboard")
	// The notice of the flag floats over the tile's title: close it first.
	run(t, rosa, chromedp.Evaluate(`document.querySelectorAll('.toast-card').forEach(c => c.parentNode.querySelector('[role="button"], button').dispatchEvent(new MouseEvent('click', { bubbles: true })))`, nil))
	eventually(t, rosa, "no notice", `!document.querySelector('.toast-card')`, 2*time.Second)
	run(t, rosa, chromedp.Click(`.tile[aria-label="Latest messages"] .tile-head`, chromedp.ByQuery))
	eventually(t, rosa, "messages view", `!document.getElementById('view-messages').hidden`, 2*time.Second)
}

func TestHistoryShowsTimeSlices(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, danielID)
	c := judgeChangeCase(t)
	openCase(t, ctx, c)
	var judge string
	run(t, ctx, chromedp.Evaluate(fieldText("Judge"), &judge))
	if judge != c.Judge {
		t.Fatalf("judge shown %q, want %q", judge, c.Judge)
	}
	run(t, ctx, chromedp.Click(`#pane-cases-reading [data-command="record.history"]`, chromedp.ByQuery), chromedp.WaitVisible(`.history-row`, chromedp.ByQuery))
	axeScan(t, ctx, "history dialog", ".dialog")
	var rows []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.history-row')].map(r => r.getAttribute('aria-label'))`, &rows))
	if len(rows) < 3 || !strings.Contains(rows[len(rows)-1], "Case opened") {
		t.Fatalf("history rows %v", rows)
	}
	// Choose the change just before the judge reassignment: the time slice shows the earlier judge.
	run(t, ctx, chromedp.Evaluate(`(() => { const rows = [...document.querySelectorAll('.history-row')]; const i = rows.findIndex(r => r.textContent.includes('Judge:')); rows[i + 1].click(); })()`, nil))
	eventually(t, ctx, "time-slice banner", `!!document.querySelector('#pane-cases-reading .asof-banner')`, 3*time.Second)
	eventually(t, ctx, "earlier judge", fieldText("Judge")+` !== `+fmt.Sprintf("%q", c.Judge)+` && `+fieldText("Judge")+` !== ''`, 3*time.Second)
	var banner, annotate string
	run(t, ctx,
		chromedp.Evaluate(`document.querySelector('#pane-cases-reading .asof-banner').textContent`, &banner),
		chromedp.Evaluate(`document.querySelector('#pane-cases-reading [data-command="record.annotate"]').getAttribute('aria-disabled')`, &annotate))
	if !strings.Contains(banner, "As it was on") || annotate != "true" {
		t.Fatalf("banner %q, annotate disabled %q", banner, annotate)
	}
	run(t, ctx, chromedp.Click(`#pane-cases-reading .asof-back`, chromedp.ByQuery))
	eventually(t, ctx, "back to current", `!document.querySelector('#pane-cases-reading .asof-banner') && `+fieldText("Judge")+` === `+fmt.Sprintf("%q", c.Judge), 3*time.Second)
}

func TestAnnotationsShowInYellowForEveryone(t *testing.T) {
	base := site(t, true)
	rosa, daniel := browser(t, base, rosaID), browser(t, base, danielID)
	c := judgeChangeCase(t)
	openCase(t, rosa, c)
	openCase(t, daniel, c)
	eventually(t, rosa, "Annotate enabled for a user with the right", `document.querySelector('#pane-cases-reading [data-command="record.annotate"]').getAttribute('aria-disabled') === 'false'`, 3*time.Second)
	run(t, rosa, chromedp.Click(`#pane-cases-reading [data-command="record.annotate"]`, chromedp.ByQuery), chromedp.WaitVisible(`.dialog-form input[type="text"]`, chromedp.ByQuery))
	if path := os.Getenv("OPENXCMS_AXE"); path != "" {
		js, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var failures []string
		run(t, rosa, chromedp.Evaluate(string(js), nil), chromedp.Evaluate(axeFailures(`document.querySelector('.dialog')`), &failures, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
		if len(failures) > 0 {
			t.Fatalf("annotate dialog accessibility: %v", failures)
		}
	}
	run(t, rosa,
		chromedp.Evaluate(`(() => { const f = [...document.querySelectorAll('.dialog-form .field')].find(n => n.querySelector('label').textContent === 'Judge'); const i = f.querySelector('input'); i.value = ''; i.focus(); })()`, nil),
		chromedp.SendKeys(`.dialog-form input:focus`, "Hon. Q. Annotated", chromedp.ByQuery),
		chromedp.Click(`.dialog .btn.primary`, chromedp.ByQuery))

	// Daniel sees it in place of the recorded judge, in yellow, without reloading.
	eventually(t, daniel, "annotated judge for Daniel", fieldText("Judge")+` === 'Hon. Q. Annotated' && !!document.querySelector('#pane-cases-reading .annotated .annotated-bg')`, 3*time.Second)
	var hover, fill string
	run(t, daniel,
		chromedp.Evaluate(`document.querySelector('#pane-cases-reading .annotated title').textContent`, &hover),
		chromedp.Evaluate(`getComputedStyle(document.querySelector('#pane-cases-reading .annotated-bg')).fill`, &fill))
	if !strings.HasPrefix(hover, "Annotated by Rosa Okafor") || !strings.Contains(hover, "Recorded value: "+c.Judge) {
		t.Fatalf("hover %q", hover)
	}
	if fill != "rgb(242, 180, 92)" { // the theme's warning yellow
		t.Fatalf("annotation fill %q", fill)
	}
	// The dashboard lists it.
	openView(t, daniel, "dashboard")
	eventually(t, daniel, "annotation on the dashboard", `[...document.querySelectorAll('.tile[aria-label="Latest annotations"] .tile-row')].some(n => n.getAttribute('aria-label').includes('Hon. Q. Annotated'))`, 3*time.Second)
}

func TestInlineLogo(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	for _, path := range []string{"/workspace/", "/workspace/forms/"} {
		var appearance string
		run(t, ctx, chromedp.Navigate(base+path), chromedp.Evaluate(`(() => {
			const mark = document.querySelector('a[href="/"] svg.product-logo[aria-hidden="true"]');
			const outline = mark?.querySelector('path.logo-outline');
			const core = mark?.querySelector('path.logo-core');
			if (!outline || !core) return 'missing inline logo in home link';
			const {width, height} = mark.viewBox.baseVal;
			const scale = mark.getScreenCTM();
			const {stroke, fillOpacity} = getComputedStyle(outline);
			return [Math.round(width * scale.a), Math.round(height * scale.d), stroke.startsWith('url(') ? 'gradient' : stroke, fillOpacity, getComputedStyle(core).fill].join(' ');
		})()`, &appearance))
		if appearance != "24 24 gradient 0.16 rgb(126, 224, 195)" {
			t.Errorf("%s logo appearance: %s", path, appearance)
		}
	}
}
