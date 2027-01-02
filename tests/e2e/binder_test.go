package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"

	"openxcms/internal/binder"
)

// binderSite builds the binder as cmd/binder does and serves it as static
// files at /docs/, as the development host's web server does.
func binderSite(t *testing.T) *httptest.Server {
	t.Helper()
	return binderSiteFrom(t, root, filepath.Join(root, "docs/binder.json"))
}

// binderSiteFrom builds and serves the binder of another catalog.
func binderSiteFrom(t *testing.T, root, catalog string) *httptest.Server {
	t.Helper()
	site, err := binder.Load(root, catalog)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := site.Build(out); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/docs/", http.StripPrefix("/docs/", http.FileServer(http.Dir(out))))
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)
	return hs
}

// binderBrowser starts a browser of its own: its own profile and storage.
// A height, if given, sizes its window, such as one tall enough to drag a
// group from the bottom of the page to the top.
func binderBrowser(t *testing.T, height ...int) context.Context {
	t.Helper()
	h := 900
	if len(height) > 0 {
		h = height[0]
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browserPath(t)), chromedp.NoSandbox, chromedp.WindowSize(1440, h))
	alloc, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancelCtx := chromedp.NewContext(alloc)
	ctx, cancelTimeout := context.WithTimeout(ctx, 60*time.Second)
	t.Cleanup(func() { cancelTimeout(); cancelCtx(); cancelAlloc() })
	return ctx
}

// The documentation binder, a static site, opens without signing in, shows
// the project's documents in groups, searches them, and opens one rendered
// and read-only, with no View/Text tabs and its search box left of its path.
func TestBinderOpensDocumentsWithoutSignIn(t *testing.T) {
	hs := binderSite(t)
	ctx := binderBrowser(t)

	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.tile`, chromedp.ByQuery))
	eventually(t, ctx, "document titles loaded", `[...document.querySelectorAll('.tile')].some(n => n.textContent.includes('Guardian & Conservatorship requirements'))`, 5*time.Second)
	var groups []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#groups .frame')].map(n => n.getAttribute('aria-label'))`, &groups))
	for _, want := range []string{"Start here", "Requirements", "Architecture decisions", "Binder"} {
		if !strings.Contains(strings.Join(groups, "|"), want) {
			t.Errorf("binder is missing the %s group", want)
		}
	}
	var signIn bool
	run(t, ctx, chromedp.Evaluate(`!!document.querySelector('input[type=password], form[action*="login"], form[action*="logout"]') || document.body.textContent.includes('Sign out')`, &signIn))
	if signIn {
		t.Fatal("the binder asks to sign in or out")
	}
	axeScan(t, ctx, "binder", "main")

	eventually(t, ctx, "data binder link", `document.querySelector('a.tile[href="../data/"] strong')?.textContent==="Data"`, 3*time.Second)

	// Configuration is one tile, a link to the configuration area.
	var config string
	run(t, ctx, chromedp.Evaluate(`(() => { const f = document.querySelector('#groups .frame[aria-label="Configuration"]'), tiles = f ? [...f.querySelectorAll('.tile')] : [];
		return tiles.map(n => n.localName + ' ' + n.getAttribute('href') + ' ' + n.querySelector('strong').textContent).join('|'); })()`, &config))
	if config != "a ../config/ Configuration" {
		t.Errorf("the Configuration group holds %q", config)
	}

	// Search narrows the tiles; opening one renders its Markdown read-only.
	run(t, ctx, chromedp.SendKeys(`#search`, "conservatorship", chromedp.ByQuery))
	eventually(t, ctx, "search narrows", `document.querySelectorAll('.tile').length > 0 && document.querySelectorAll('.tile').length < 10`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.tile')].find(n => n.textContent.includes('Guardian & Conservatorship requirements')).click()`, nil))
	eventually(t, ctx, "rendered document", `!document.getElementById('json-module').hidden && document.querySelector('#json-view').textContent.includes('GC-22')`, 5*time.Second)
	var state struct {
		ReadOnly, NoSave, NoTabs, Heading, SearchLeft bool
		Placeholder                                   string
	}
	run(t, ctx, chromedp.Evaluate(`(() => { const s = document.getElementById('json-search').getBoundingClientRect(), p = document.getElementById('json-path').getBoundingClientRect();
		return { ReadOnly: document.getElementById('json-text').readOnly, NoSave: !document.getElementById('json-save'),
		NoTabs: !document.querySelector('[role=tab]'), Heading: !!document.querySelector('#json-view h1, #json-view h2'),
		SearchLeft: s.right <= p.left && Math.abs((s.top + s.bottom) - (p.top + p.bottom)) < 8, Placeholder: document.getElementById('json-search').placeholder }; })()`, &state))
	if !state.ReadOnly || !state.NoSave || !state.NoTabs || !state.Heading || !state.SearchLeft || state.Placeholder != "Search document…" {
		t.Fatalf("document view %+v", state)
	}
	// Searching the document marks a match in the rendered view.
	run(t, ctx, chromedp.SendKeys(`#json-search`, "GC-22", chromedp.ByQuery))
	eventually(t, ctx, "a match in the view", `!document.getElementById('json-view').hidden && !!document.querySelector('#json-view .json-match, #json-view mark')`, 3*time.Second)
	axeScan(t, ctx, "binder document", "#json-module")

	// Follow the monitoring review from the pilot requirements by keyboard.
	const review = `#json-view a[href="#docs/research/guardianship-monitoring.md"]`
	run(t, ctx, chromedp.Focus(review, chromedp.ByQuery), chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(`#json-view a[href="#docs/adr/0018-annotation-databases.md"]`, chromedp.ByQuery))
	axeScan(t, ctx, "guardianship monitoring review", "#json-module")

	// Reach the NODS worksheet from the review and search the JSON tree.
	const nods = `#json-view a[href="#docs/research/nods.md"]`
	const worksheet = `#json-view a[href="#docs/research/nods-probate.json"]`
	run(t, ctx, chromedp.Focus(nods, chromedp.ByQuery), chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(worksheet, chromedp.ByQuery))
	axeScan(t, ctx, "NODS review", "#json-module")
	run(t, ctx, chromedp.Focus(worksheet, chromedp.ByQuery), chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(`#json-view .json-node`, chromedp.ByQuery),
		chromedp.SendKeys(`#json-search`, "Bond order", chromedp.ByQuery))
	eventually(t, ctx, "matching probate group", `document.querySelector('#json-view .json-match')?.textContent.includes('Bond order and filed proof')`, 3*time.Second)
	axeScan(t, ctx, "NODS probate worksheet", "#json-module")

	// A link to another document opens it in the binder, resolved against
	// the linking document's folder: the ADR index links to 0005-….md.
	run(t, ctx, chromedp.Evaluate(`document.getElementById('search').value = ''; document.getElementById('search').dispatchEvent(new Event('input'))`, nil))
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.tile')].find(n => n.textContent.includes('Architecture decision records')).click()`, nil))
	eventually(t, ctx, "ADR index", `[...document.querySelectorAll('#json-view a')].some(a => a.textContent === '0005')`, 5*time.Second)
	var href string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#json-view a')].find(a => a.textContent === '0005').getAttribute('href')`, &href))
	if href != "#docs/adr/0005-outbox-delivered-through-queue-database.md" {
		t.Fatalf("0005 links to %q", href)
	}
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#json-view a')].find(a => a.textContent === '0005').click()`, nil))
	eventually(t, ctx, "ADR 0005 opened", `document.getElementById('json-path').value === 'docs/adr/0005-outbox-delivered-through-queue-database.md' && document.querySelector('#json-view h1').textContent.includes('outbox')`, 5*time.Second)
	// A relative link to a file the binder does not serve is text, not a 404.
	var dead int
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#json-view a')].filter(a => { const h = a.getAttribute('href'); return !/^(https?:|mailto:|#)/.test(h); }).length`, &dead))
	if dead != 0 {
		t.Fatalf("%d links in ADR 0005 lead outside the binder", dead)
	}

	// The architecture page, an HTML tile in Start here, shows both of its
	// diagrams inline, each with a title for its text alternative, and the
	// overview draws more than one replica.
	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.tile`, chromedp.ByQuery))
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.tile')].find(n => n.textContent.includes('Architecture at a glance')).click()`, nil))
	eventually(t, ctx, "architecture diagrams", `document.querySelectorAll('#json-view figure svg').length === 2 && document.querySelector('#json-view h1').textContent === 'Architecture at a glance'`, 5*time.Second)
	var drawn struct {
		Titled, Replicas, Styles, Width int
	}
	run(t, ctx, chromedp.Evaluate(`({
		Titled: [...document.querySelectorAll('#json-view figure svg')].filter(s => s.querySelector('title')?.textContent && s.getAttribute('aria-labelledby')).length,
		Replicas: [...document.querySelectorAll('#json-view figure svg text')].filter(t => /replica/i.test(t.textContent)).length,
		Styles: document.querySelectorAll('#json-view style, #json-view script, #json-view [style], #json-view [class]:not(.json-match):not(.md-unlinked)').length,
		Width: Math.round(document.querySelector('#json-view figure svg').getBoundingClientRect().width),
	})`, &drawn))
	if drawn.Titled != 2 || drawn.Replicas < 4 || drawn.Styles != 0 || drawn.Width == 0 {
		t.Fatalf("architecture page drawn as %+v", drawn)
	}
	axeScan(t, ctx, "binder HTML", "#json-module")
	// Its links open other documents in the binder, as Markdown links do.
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#json-view a')].find(a => a.textContent === 'ADR 0037').click()`, nil))
	eventually(t, ctx, "ADR 0037 opened", `document.getElementById('json-path').value === 'docs/adr/0037-specialized-read-replicas.md'`, 5*time.Second)
}

// The release plan and the detailed review checklist are separate tiles.
// Follow the links in both directions without leaving the binder.
func TestBinderRoadmapAndBacklog(t *testing.T) {
	hs := binderSite(t)
	ctx := binderBrowser(t)
	const roadmap = `.tile[data-title="Roadmap"]`
	const backlog = `#json-view a[href="#docs/engineering-backlog.md"]`
	const back = `#json-view a[href="#docs/roadmap.md"]`
	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"),
		chromedp.WaitVisible(roadmap, chromedp.ByQuery),
		chromedp.Focus(roadmap, chromedp.ByQuery), chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(backlog, chromedp.ByQuery))
	axeScan(t, ctx, "roadmap", "#json-module")
	run(t, ctx, chromedp.Focus(backlog, chromedp.ByQuery), chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(back, chromedp.ByQuery))
	axeScan(t, ctx, "engineering backlog", "#json-module")
	run(t, ctx, chromedp.Focus(back, chromedp.ByQuery), chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(backlog, chromedp.ByQuery))
}

// An HTML page is drawn, never run: its scripts, handlers, styles, forms,
// frames, and outside url() references do not reach the binder.
func TestBinderDrawsHTMLSafely(t *testing.T) {
	dir := t.TempDir()
	page := `<!DOCTYPE html><html><head><title>x</title><style>body{display:none}</style><script>window.ran=1</script></head>
<body><h1>Hostile page</h1>
<p onclick="window.ran=2" style="display:none">Kept text <a href="javascript:window.ran=3">bad link</a> <a href="other.md">Other</a> <a href="https://example.org/">web</a></p>
<img src=x onerror="window.ran=4"><iframe src="https://example.org/"></iframe><form action="https://example.org/"><input name=q></form>
<svg viewBox="0 0 10 10" role="img" aria-labelledby="h-t"><title id="h-t">Drawing</title><script>window.ran=5</script>
<rect width="10" height="10" fill="url(https://example.org/x.svg#p)" onload="window.ran=6"/><path d="M0 0L5 5" marker-end="url(#h-m)"/></svg>
</body></html>`
	for name, body := range map[string]string{
		"hostile.html": page,
		"other.md":     "# Other\n",
		"catalog.json": `{"groups":[{"label":"G","tiles":[{"title":"Hostile","type":"HTML","filename":"hostile.html"},{"title":"Other","type":"Markdown","filename":"other.md"}]}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hs := binderSiteFrom(t, dir, filepath.Join(dir, "catalog.json"))
	ctx := binderBrowser(t)
	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.tile`, chromedp.ByQuery))
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.tile')].find(n => n.textContent.includes('Hostile')).click()`, nil))
	eventually(t, ctx, "page drawn", `document.querySelector('#json-view h1')?.textContent === 'Hostile page'`, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#json-view p').click(); document.querySelector('#json-view svg path')?.dispatchEvent(new Event('load'))`, nil))
	var got struct {
		Ran                                   any
		Text, Visible                         bool
		Banned, BadFill, Marker, Links, Plain int
	}
	run(t, ctx, chromedp.Evaluate(`({
		Ran: window.ran ?? null,
		Text: document.querySelector('#json-view p').textContent.includes('Kept text'),
		Visible: document.querySelector('#json-view').offsetHeight > 0 && getComputedStyle(document.body).display !== 'none',
		Banned: document.querySelectorAll('#json-view script, #json-view style, #json-view img, #json-view iframe, #json-view form, #json-view input, #json-view [style], #json-view [onclick], #json-view [onload], #json-view [onerror]').length,
		BadFill: document.querySelectorAll('#json-view rect[fill]').length,
		Marker: document.querySelectorAll('#json-view path[marker-end="url(#h-m)"]').length,
		Links: [...document.querySelectorAll('#json-view a')].map(a => a.getAttribute('href')).filter(h => h === '#other.md' || h === 'https://example.org/').length,
		Plain: [...document.querySelectorAll('#json-view .md-unlinked')].filter(n => n.textContent === 'bad link').length,
	})`, &got))
	if got.Ran != nil || !got.Text || !got.Visible || got.Banned != 0 || got.BadFill != 0 || got.Marker != 1 || got.Links != 2 || got.Plain != 1 {
		t.Fatalf("hostile page drawn as %+v", got)
	}
}

// drag presses at the center of an element and moves the mouse there in
// steps, as a hand does, then releases.
func drag(t *testing.T, ctx context.Context, selector string, dx, dy float64) {
	t.Helper()
	var box struct{ X, Y float64 }
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => { const r = document.querySelector(%q).getBoundingClientRect(); return { X: r.x + r.width / 2, Y: r.y + r.height / 2 }; })()`, selector), &box))
	actions := []chromedp.Action{chromedp.MouseEvent(input.MouseMoved, box.X, box.Y), chromedp.MouseEvent(input.MousePressed, box.X, box.Y, chromedp.ButtonLeft, chromedp.ClickCount(1))}
	for i := 1; i <= 12; i++ {
		f := float64(i) / 12
		actions = append(actions, chromedp.MouseEvent(input.MouseMoved, box.X+dx*f, box.Y+dy*f, chromedp.ButtonLeft), chromedp.Sleep(15*time.Millisecond))
	}
	actions = append(actions, chromedp.MouseEvent(input.MouseReleased, box.X+dx, box.Y+dy, chromedp.ButtonLeft, chromedp.ClickCount(1)))
	run(t, ctx, actions...)
}

// Groups move and resize with the mouse, as in the Q5 binder. The binder is
// static and read-only, so the arrangement is kept in this browser only: a
// reload shows it, and another browser sees the catalog's arrangement.
func TestBinderGroupsMoveAndResize(t *testing.T) {
	hs := binderSite(t)
	ctx := binderBrowser(t, 4000)
	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.frame .frame-grip`, chromedp.ByQuery))

	frame := func(label string) string { return fmt.Sprintf(`#groups .frame[aria-label=%q]`, label) }
	width := func(label string) float64 {
		var w float64
		run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector(%q).getBoundingClientRect().width`, frame(label)), &w))
		return w
	}
	top := `(() => { const tops = [...document.querySelectorAll('#groups .frame')].map(f => [f.getAttribute('aria-label'), f.getBoundingClientRect().top]);
		const b = tops.find(([l]) => l === 'Binder')[1]; return tops.every(([l, t]) => l === 'Binder' || b <= t + 1); })()`

	// Resize: the corner narrows Start here from two tile columns to one.
	before := width("Start here")
	var tile float64
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#groups .frame .tile').getBoundingClientRect().width`, &tile))
	// The handle is at the bottom of a tall group: bring it into the window first.
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`document.querySelector(%q).scrollIntoView({ block: 'center' })`, frame("Start here")+" .frame-resize"), nil))
	drag(t, ctx, frame("Start here")+" .frame-resize", -tile, 0)
	eventually(t, ctx, "narrower", fmt.Sprintf(`document.querySelector(%q).getBoundingClientRect().width < %f`, frame("Start here"), before-tile/2), 3*time.Second)

	// Move: Binder, last on the page, goes to the top left.
	var at struct{ X, Y float64 }
	run(t, ctx, chromedp.ScrollIntoView(frame("Binder"), chromedp.ByQuery))
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`(() => { const r = document.querySelector(%q).getBoundingClientRect(), g = document.querySelector('#groups').getBoundingClientRect(); return { X: g.x + 40 - r.x, Y: g.y + 4 - r.y }; })()`, frame("Binder")+" .frame-grip"), &at))
	drag(t, ctx, frame("Binder")+" .frame-grip", at.X, at.Y)
	eventually(t, ctx, "Binder on top", top, 3*time.Second)

	// Both are kept in this browser: a reload opens the binder arranged.
	saved := fmt.Sprintf(` && document.querySelector(%q).getBoundingClientRect().width < %f`, frame("Start here"), before-tile/2)
	var stored map[string]struct{ X, Y, Columns int }
	run(t, ctx, chromedp.Evaluate(`JSON.parse(localStorage.getItem('openxcms-binder-layout'))`, &stored))
	if stored["Start here"].Columns != 1 || stored["Binder"].Y != 0 {
		t.Fatalf("stored arrangement %+v", stored)
	}
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(`.frame .frame-grip`, chromedp.ByQuery))
	eventually(t, ctx, "arranged after a reload", top+saved, 3*time.Second)
	axeScan(t, ctx, "arranged binder", "main")

	// Another browser, with nothing stored, sees the catalog's arrangement.
	other := binderBrowser(t, 4000)
	run(t, other, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.frame .frame-grip`, chromedp.ByQuery))
	var otherWidth float64
	run(t, other, chromedp.Evaluate(fmt.Sprintf(`document.querySelector(%q).getBoundingClientRect().width`, frame("Start here")), &otherWidth))
	if otherWidth < before-tile/2 {
		t.Error("another browser sees this browser's arrangement")
	}
}

// Practice areas gathers the documents of each area of law. An area opens
// on its own, its references show the document they point to under their own
// description, and a link to a document the area holds stays in the area.
func TestBinderPracticeAreas(t *testing.T) {
	hs := binderSite(t)
	ctx := binderBrowser(t)
	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.tile`, chromedp.ByQuery))
	eventually(t, ctx, "six areas", `document.querySelectorAll('#groups .frame[aria-label="Practice areas"] .tile').length===6`, 5*time.Second)
	if dir := os.Getenv("OPENXCMS_SHOTS"); dir != "" {
		var b []byte
		run(t, ctx, chromedp.FullScreenshot(&b, 90))
		os.WriteFile(filepath.Join(dir, "home.jpg"), b, 0o644)
	}
	// By keyboard: an area is a button, and so is each of its documents.
	run(t, ctx, chromedp.Focus(`.tile[data-title="Criminal and Traffic Law"]`, chromedp.ByQuery), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "the area alone", `document.querySelectorAll('#groups .frame').length===1 && document.querySelector('#groups .frame').getAttribute('aria-label')==='Criminal and Traffic Law'`, 3*time.Second)
	eventually(t, ctx, "a reference's title and own description", `(() => { const n = document.querySelector('.tile[data-title="Criminal and traffic requirements"]'); return !!n && n.textContent.includes('typical life of a felony'); })()`, 3*time.Second)
	axeScan(t, ctx, "practice area", "main")
	if dir := os.Getenv("OPENXCMS_SHOTS"); dir != "" {
		var b []byte
		run(t, ctx, chromedp.FullScreenshot(&b, 90))
		os.WriteFile(filepath.Join(dir, "area.jpg"), b, 0o644)
	}
	// The footer covers no tile, and a narrow window does not scroll sideways.
	const clear = `(() => { const f = document.querySelector('#groups .frame'), foot = f.querySelector('footer').getBoundingClientRect(); return [...f.querySelectorAll('.tile')].every(n => n.getBoundingClientRect().bottom <= foot.top + 2); })()`
	eventually(t, ctx, "footer below the tiles", clear, 3*time.Second)
	run(t, ctx, chromedp.EmulateViewport(700, 900))
	eventually(t, ctx, "a narrow window fits", clear+` && document.documentElement.scrollWidth <= innerWidth`, 3*time.Second)
	run(t, ctx, chromedp.EmulateViewport(1440, 900))
	run(t, ctx, chromedp.Focus(`.tile[data-title="Criminal and traffic requirements"]`, chromedp.ByQuery), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "the document", `document.querySelector('#json-view').textContent.includes('CR-69') && document.querySelector('[aria-current=true]')?.textContent==='Criminal and traffic requirements'`, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.nav-tile')].find(n => n.textContent.startsWith('Requirement coverage')).click()`, nil))
	eventually(t, ctx, "coverage", `document.querySelector('#json-view').textContent.includes('CR-38')`, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#json-view a, #json-view button')].find(n => n.textContent==='criminal and traffic').click()`, nil))
	eventually(t, ctx, "a link stays in the area", `document.querySelector('[aria-current=true]')?.textContent==='Criminal and traffic requirements' && document.querySelectorAll('.nav-group.is-selected').length===0 && document.querySelector('.nav-group[aria-expanded=true] ~ .nav-tiles .nav-group[aria-expanded=true]')?.textContent==='Criminal and Traffic Law'`, 3*time.Second)
	// A definition of the area's own is shown as text.
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.nav-tile')].find(n => n.textContent==='Traffic citation case type').click()`, nil))
	eventually(t, ctx, "a case type definition", `document.querySelector('#json-text').value.includes('TR-CITATION') || document.querySelector('#json-view').textContent.includes('TR-CITATION')`, 5*time.Second)
	// Home shows every group again.
	run(t, ctx, chromedp.Click(`#nav-home`, chromedp.ByQuery))
	eventually(t, ctx, "home", `document.querySelectorAll('#groups .frame').length>5`, 3*time.Second)
}

// Sources has a page per source with the requirements that cite it. A group
// of more than ten tiles, such as this one, shows each as one line with only
// its title; a smaller group keeps its full tiles, and so does a search that
// leaves ten or fewer.
func TestBinderSourcesAndCollapsedTiles(t *testing.T) {
	hs := binderSite(t)
	ctx := binderBrowser(t)
	const sources = `document.querySelector('#groups .frame[aria-label="Sources"]')`
	run(t, ctx, chromedp.Navigate(hs.URL+"/docs/"), chromedp.WaitVisible(`.tile`, chromedp.ByQuery))
	// Whether each group is collapsed exactly when it has more than ten tiles,
	// and every collapsed title keeps to one line inside its tile.
	const shape = `[...document.querySelectorAll('#groups .frame')].every(f => { const tiles = [...f.querySelectorAll('.tile')], many = tiles.length > 10;
		return tiles.every(n => { const box = n.getBoundingClientRect(), text = n.querySelector('strong').getBoundingClientRect();
			return many ? box.height < 34 && text.height < 24 && text.left >= box.left && text.right <= box.right && getComputedStyle(n.querySelector('small')).display === 'none' && getComputedStyle(n.querySelector('.tile-icon')).display === 'none'
				: box.height > 100 && getComputedStyle(n.querySelector('small')).display !== 'none'; }); })`
	eventually(t, ctx, "large groups collapsed", sources+`?.querySelectorAll('.tile').length > 30 && `+shape, 5*time.Second)
	eventually(t, ctx, "the tooltip has the whole title", `[...document.querySelectorAll('.tile')].every(n => n.title.startsWith(n.querySelector('strong').textContent))`, time.Second)
	axeScan(t, ctx, "binder with collapsed groups", "body")

	// A phone shows two columns, and nothing runs off the page.
	run(t, ctx, chromedp.EmulateViewport(390, 900))
	eventually(t, ctx, "fits a phone", `[...document.querySelectorAll('#groups .tile')].every(n => n.getBoundingClientRect().right <= innerWidth) && `+shape, 3*time.Second)
	run(t, ctx, chromedp.EmulateViewport(1440, 900))
	eventually(t, ctx, "wide again", sources+`.getBoundingClientRect().width > 1000`, 3*time.Second)

	run(t, ctx, chromedp.SendKeys("#search", "garnishment", chromedp.ByQuery))
	eventually(t, ctx, "a short result is shown in full", `document.querySelectorAll('.tile[data-title="New Mexico: garnishment procedure"]').length===1 && `+shape, 3*time.Second)

	// By keyboard: the source opens, lists its requirement, and links to the
	// document the requirement is in.
	run(t, ctx, chromedp.Focus(`.tile[data-title="New Mexico: garnishment procedure"]`, chromedp.ByQuery), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "requirement listed", `document.querySelector('#json-view table')?.textContent.includes('CV-44')`, 5*time.Second)
	axeScan(t, ctx, "a source's page", "body")
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#json-view a')].find(n => n.textContent==='Civil requirements').click()`, nil))
	eventually(t, ctx, "requirement document opens", `document.querySelector('#json-view h1')?.textContent==='Civil requirements'`, 5*time.Second)
}
