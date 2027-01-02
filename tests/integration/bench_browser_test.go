package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/api"
)

// page drives a browser and says what it was doing when something fails.
type page struct {
	t   *testing.T
	ctx context.Context
}

func (p page) do(what string, actions ...chromedp.Action) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx, actions...); err != nil {
		p.t.Fatalf("%s: %v", what, err)
	}
}

// until waits for a JavaScript expression to be true.
func (p page) until(what, js string) {
	p.t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var ok bool
		p.do(what, chromedp.Evaluate(`!!(`+js+`)`, &ok))
		if ok {
			return
		}
		if time.Now().After(end) {
			var seen string
			p.do(what, chromedp.Evaluate(`(document.querySelector("dialog[open]") || document.querySelector("main") || document.body).innerText.slice(0, 1500) + "\nstatus: " + document.querySelector("#status")?.textContent + "\nfocus: " + document.activeElement.outerHTML.slice(0, 200)`, &seen))
			p.t.Fatalf("never: %s\n%s", what, seen)
		}
	}
}

// key presses Enter on the button or link with this text, by keyboard, in
// the open dialog if there is one.
func (p page) key(text string) {
	p.t.Helper()
	p.until("a control "+text, fmt.Sprintf(`(() => { const top = [...document.querySelectorAll("dialog[open]")].at(-1) || document;
		const b = [...top.querySelectorAll("button, a, summary")].find(x => (x.textContent.trim() === %[1]q || x.getAttribute("aria-label") === %[1]q) && x.offsetParent && !x.disabled); if (!b) return false; b.focus(); return document.activeElement === b; })()`, text))
	p.do("press "+text, chromedp.KeyEvent(kb.Enter))
}

func (p page) fill(name, value string) {
	p.t.Helper()
	p.until("fill "+name, fmt.Sprintf(`(() => { const d = [...document.querySelectorAll("dialog[open]")].at(-1), f = d && d.querySelector("[name=%s]"); if (!f) return false;
		if (f.type === "checkbox") { f.checked = %q === "true"; return true; } f.value = %q; f.dispatchEvent(new Event("change", {bubbles: true})); return f.value === %q; })()`, name, value, value, value))
}

func (p page) save(said string) {
	p.t.Helper()
	p.key("Save")
	p.until("saved", fmt.Sprintf(`!document.querySelector("dialog[open]") && document.querySelector("#status").textContent.includes(%q)`, said))
}

func (p page) heading(text string) {
	p.t.Helper()
	p.until("heading "+text, fmt.Sprintf(`document.querySelector("main h1")?.textContent.includes(%q)`, text))
}

func (p page) axe(what string) {
	p.t.Helper()
	file := os.Getenv("OPENXCMS_AXE")
	if file == "" {
		return
	}
	js, err := os.ReadFile(file)
	if err != nil {
		p.t.Fatal(err)
	}
	var out []string
	p.do("axe", chromedp.Evaluate(string(js), nil), chromedp.Evaluate(`axe.run(document.querySelector("dialog[open]") || document.body, { iframes: false, runOnly: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"] }).then(r => r.violations.map(v => v.id + ": " + v.nodes.slice(0, 3).map(n => n.html.slice(0, 160)).join(" | ")))`, &out,
		func(e *runtime.EvaluateParams) *runtime.EvaluateParams { return e.WithAwaitPromise(true) }))
	if len(out) > 0 {
		p.t.Errorf("%s: %s", what, strings.Join(out, "\n"))
	}
}

func (p page) shot(name string) {
	dir := os.Getenv("OPENXCMS_SHOTS")
	if dir == "" {
		return
	}
	var b []byte
	p.do("screenshot", chromedp.FullScreenshot(&b, 90))
	_ = os.WriteFile(filepath.Join(dir, name+".jpg"), b, 0o644)
}

// The bench as a judge uses it, by keyboard, over the real API, queue,
// processor, replica, and judges' database.
func TestBrowserJudgesBench(t *testing.T) {
	chrome := os.Getenv("OPENXCMS_CHROME")
	if chrome == "" {
		t.Skip("set OPENXCMS_CHROME for the browser write path")
	}
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	var clock atomic.Value
	clock.Store(pacific("2027-02-01 09:00"))
	wp.apiNow = func() time.Time { return clock.Load().(time.Time) }
	wp.proc.Now = wp.apiNow
	backend, _ := url.Parse(startAPI(t, wp))
	clerk := wp.client(t, backend.String(), rosaU)
	caseID, _ := accessCase(t, wp, wp.client(t, backend.String(), celia), clerk, wp.client(t, backend.String(), configManager))
	mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "bench-ui-hearing", "target": map[string]string{"list": caseID}})
	var starts time.Time
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT cs.starts_at FROM hearing h JOIN calendar_session cs USING (session_id) WHERE h.case_id = $1`, caseID).Scan(&starts); err != nil {
		t.Fatal(err)
	}
	on := starts.In(pacific("2027-02-01 09:00").Location()).Format(time.DateOnly)

	dir := t.TempDir()
	for _, args := range [][]string{{"./cmd/benchgen", "-out", dir + "/bench"}, {"./cmd/formgen", "-orders", "-out", dir + "/orders", "-api-base", "/workspace"}} {
		cmd := exec.Command("go", append([]string{"run"}, args...)...)
		cmd.Dir = "../.."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/workspace/api/", http.StripPrefix("/workspace", httputil.NewSingleHostReverseProxy(backend)))
	mux.Handle("/workspace/", http.StripPrefix("/workspace", http.FileServer(http.Dir(dir))))
	mux.HandleFunc("/as/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: api.DevCookie, Value: strings.TrimPrefix(r.URL.Path, "/as/"), Path: "/"})
	})
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)

	alloc, stop := chromedp.NewExecAllocator(wp.ctx, append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.WindowSize(1280, 900))...)
	t.Cleanup(stop)
	tab, closeTab := chromedp.NewContext(alloc, chromedp.WithErrorf(func(string, ...any) {})) // it does not know every browser event
	t.Cleanup(closeTab)
	if err := chromedp.Run(tab); err != nil { // the browser lives as long as this context
		t.Fatal(err)
	}
	chromedp.ListenTarget(tab, func(ev any) {
		if e, ok := ev.(*runtime.EventExceptionThrown); ok {
			t.Errorf("script error: %s", e.ExceptionDetails.Error())
		}
	})
	p := page{t, tab}
	p.do("sign in", chromedp.Navigate(hs.URL+"/as/"+celia), chromedp.Navigate(hs.URL+"/workspace/bench/?lang=en"))
	p.heading("February 1, 2027")
	p.axe("an empty day")

	// The day's calendar: marks by keyboard, kept, and a stable line number.
	p.do("the hearing's day", chromedp.Evaluate(`location.hash = "day=`+on+`"`, nil))
	p.until("the hearing", `document.querySelector("#checkedIn-1")`)
	p.axe("a day")
	p.do("check in", chromedp.Focus("#checkedIn-1", chromedp.ByQuery), chromedp.KeyEvent(" "))
	p.until("checked in is counted", `document.querySelector("#day-count").textContent.includes("1 checked in")`)
	p.do("a short note", chromedp.Focus("#note-1", chromedp.ByQuery), chromedp.KeyEvent("Fictional: interpreter"), chromedp.KeyEvent(kb.Enter))
	p.until("the note is kept", `document.querySelector("#status").textContent === "Saved."`)
	p.do("read it again", chromedp.Reload())
	p.until("the marks are kept", `document.querySelector("#checkedIn-1")?.checked && document.querySelector("#note-1").value === "Fictional: interpreter" && document.querySelector("td.line").textContent === "1"`)
	p.shot("bench-day")

	// What the judge keeps for themself.
	p.key("My tools")
	p.heading("My tools")
	p.key("Add: Phrase")
	p.axe("a form")
	p.do("an empty form", chromedp.KeyEvent(kb.Enter))
	p.until("what is missing is named", `document.activeElement.name === "name" && document.activeElement.getAttribute("aria-invalid") === "true"`)
	p.fill("name", "Continued")
	p.fill("body", "Fictional: {caseNumber} is continued.")
	p.save("Saved.")
	p.key("Add: Name")
	p.fill("name", "Test respondent_name")
	p.save("Saved.")
	p.key("Add: Time")
	p.fill("title", "Chambers")
	p.fill("startsOn", on)
	p.fill("startTime", "13:00")
	p.fill("endTime", "12:00")
	p.key("Save")
	p.until("an end before its start", `document.activeElement.name === "endTime" && document.querySelector("dialog").textContent.includes("This is before the start.")`)
	p.fill("endTime", "17:00")
	p.save("Saved.")
	p.key("Add: Link")
	p.fill("name", "State code")
	p.fill("url", "https://law.example.org/")
	p.save("Saved.")
	p.axe("my tools")
	p.key("Folders")
	p.heading("Folders")
	p.key("Add: Folder")
	p.fill("name", "Monday")
	p.save("Saved.")

	// The case: the record and the judge's papers beside each other.
	p.do("the case", chromedp.Evaluate(`location.hash = "case=`+caseID+`"`, nil))
	p.until("the case", `document.querySelector(".viewer select")`)
	p.until("a name to step aside for", `document.querySelector(".why")?.textContent.includes("Test respondent_name")`)
	p.until("the case is an open tab", `document.querySelector("#open a[aria-current]")`)
	p.axe("a case")
	p.key("Add: Note")
	p.fill("body", "Fictional: ask about the bond")
	p.do("put in a phrase", chromedp.Evaluate(`(() => { const s = document.querySelector("dialog select[aria-label='Put in a phrase']"); s.selectedIndex = 1; s.dispatchEvent(new Event("change")); })()`, nil))
	p.until("the phrase is filled in", `/Fictional: GC-\S+ is continued\./.test(document.querySelector("dialog [name=body]").value)`)
	p.save("Saved.")
	p.until("the note is private", `document.querySelector("#notes")?.textContent.includes("ask about the bond") && document.querySelector("#notes")?.textContent.includes("Private")`)
	p.key("Add to folder")
	p.save("Saved.")
	p.key("Watch")
	p.until("watching", `[...document.querySelectorAll("button")].some(b => b.textContent === "Stop watching")`)
	p.do("the docket's words", chromedp.Focus("#docket-find", chromedp.ByQuery), chromedp.KeyEvent("zzz"))
	p.until("no entry has them", `[...document.querySelectorAll("[role=status]")].some(n => n.textContent.startsWith("0 of "))`)

	// A document: pages, size, turn, a bookmark, and a highlight placed with
	// the arrow keys. It is read from the API once.
	p.do("open a document", chromedp.Evaluate(`(() => { const s = document.querySelector(".viewer select"); s.selectedIndex = 1; s.dispatchEvent(new Event("change")); })()`, nil))
	p.until("the document", `document.querySelector(".sheet iframe") && /^Page 1 of \d/.test(document.querySelector(".viewer [role=status]").textContent)`)
	for _, b := range []string{"Larger", "Smaller", "Turn", "Turn", "Turn", "Turn", "Fit"} {
		p.key(b)
	}
	p.key("Bookmark this page")
	p.save("Saved.")
	p.key("Highlight")
	p.until("the box has the focus", `document.activeElement.classList.contains("draw")`)
	p.do("move and keep it", chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.ArrowRight), chromedp.KeyEvent(kb.ArrowRight, chromedp.KeyModifiers(8)), chromedp.KeyEvent(kb.Enter))
	p.fill("body", "Fictional: compare with last year")
	p.save("Saved.")
	p.until("the highlight is on the page", `document.querySelectorAll(".over .mark").length === 1 && !document.querySelector(".draw") && document.querySelector("#notes")?.textContent.includes("compare with last year")`)
	// The same with a pointer, on a page turned upside down.
	p.key("Turn")
	p.key("Turn")
	p.key("Highlight")
	p.do("drag", chromedp.ActionFunc(func(ctx context.Context) error {
		var at []float64
		if err := chromedp.Evaluate(`(() => { const r = document.querySelector(".sheet").getBoundingClientRect(); return [r.left + 200, r.top + 200]; })()`, &at).Do(ctx); err != nil {
			return err
		}
		return chromedp.Evaluate(fmt.Sprintf(`(() => { const o = document.querySelector(".over"); o.setPointerCapture = () => {};
			for (const [n, x, y] of [["pointerdown", %[1]f, %[2]f], ["pointermove", %[1]f + 120, %[2]f + 30], ["pointerup", %[1]f + 120, %[2]f + 30]]) o.dispatchEvent(new PointerEvent(n, { bubbles: true, clientX: x, clientY: y, pointerId: 1 })); })()`, at[0], at[1]), nil).Do(ctx)
	}))
	p.fill("color", "pink")
	p.save("Saved.")
	p.until("both highlights, the second where it was drawn", `(() => { const m = document.querySelector(".over .mark.pink"); if (!m) return false; const r = m.getBoundingClientRect(), s = document.querySelector(".sheet").getBoundingClientRect(); return Math.abs(r.left - s.left - 200) < 3 && Math.abs(r.top - s.top - 200) < 3 && Math.abs(r.width - 120) < 4; })()`)
	p.axe("a document")
	p.shot("bench-case")

	// A matter taken under advisement, and the report.
	p.key("Add: Matter under advisement")
	p.fill("matter", "Fictional motion")
	p.fill("takenOn", "2026-11-15")
	p.fill("reason", "Fictional: waiting for the transcript")
	p.save("Saved.")
	p.do("a redraw keeps the focus on a section's link", chromedp.Evaluate(`document.querySelector("#nav a[href='#advisement']").focus(); drawShell()`, nil))
	p.until("the link still has the focus", `document.activeElement.getAttribute("href") === "#advisement"`)
	p.key("Under advisement")
	p.heading("Under advisement")
	p.until("it is in the report", `document.querySelector("section[aria-labelledby=report-title] table")?.textContent.includes("78 days")`)
	p.axe("under advisement")

	// An order kept on the bench from the order page, then signed there.
	p.do("the order page", chromedp.Navigate(hs.URL+"/workspace/orders/#packet="+signing+"&case.id="+caseID+"&case.number=X&bench="+celia), chromedp.WaitVisible("#packet-"+signing+" .keep button", chromedp.ByQuery))
	section := "#packet-" + signing
	p.do("keep it unfinished", chromedp.Focus(section+" .keep button", chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	p.until("it is kept, not ready", `document.querySelector("`+section+` .keep-status").textContent.includes("Answers still needed")`)
	p.do("fill it in", chromedp.Evaluate(`(() => { const s = document.querySelector("`+section+`"); for (const f of s.querySelectorAll("[data-field]")) if (!f.value && f.type !== "radio" && f.type !== "checkbox") { f.value = f.type === "date" || f.dataset.type === "date" ? "2027-02-01" : "Fictional words"; f.dispatchEvent(new Event("input", { bubbles: true })); }
		const k = s.querySelector(".stamp select"); k.value = "granted"; k.dispatchEvent(new Event("change", { bubbles: true })); })()`, nil),
		chromedp.Focus(section+" .keep button", chromedp.ByQuery), chromedp.KeyEvent(kb.Enter))
	p.until("it is ready", `document.querySelector("`+section+` .keep-status").textContent.includes("ready to sign")`)
	p.axe("the order page")
	p.do("the desk", chromedp.Navigate(hs.URL+"/workspace/bench/#desk"))
	p.heading("My desk")
	p.until("one order waits", `document.querySelectorAll("main input[id^=pick-]").length === 1`)
	p.key("Preview: Stamp and sign a proposed order on a motion")
	p.until("the preview", `document.querySelector("dialog .sheet iframe")`)
	p.axe("a preview")
	p.key("Close")
	p.axe("my desk")
	p.shot("bench-desk")
	p.do("choose it", chromedp.Focus("main input[id^=pick-]", chromedp.ByQuery), chromedp.KeyEvent(" "))
	p.key("Sign selected (1)")
	p.key("Sign")
	p.until("signed", `document.querySelector("#status").textContent === "Signed: 1." && document.querySelector("main").textContent.includes("Signed")`)
	wp.waitReplica(t, "")
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM court_order WHERE case_id::text = $1`, caseID); n != 1 {
		t.Errorf("%d signed orders", n)
	}
	var kept struct{ Drafts []map[string]any }
	judge := &benchUser{apiClient: wp.client(t, backend.String(), celia), judge: celia}
	if judge.send("GET", "/desk", nil, &kept); len(kept.Drafts) != 1 || kept.Drafts[0]["status"] != "signed" {
		b, _ := json.Marshal(kept)
		t.Errorf("the draft after signing: %s", b)
	}

	// Letting someone in.
	p.key("Sharing")
	p.heading("Sharing")
	p.key("Add: Person")
	p.fill("userId", rosaU)
	p.fill("mayChange", "true")
	p.save("Saved.")
	p.until("the grant is listed", `document.querySelector("main table")?.textContent.includes("May read, add, and change")`)
	p.axe("sharing")

	// On a phone nothing runs off the side; larger text; Spanish.
	p.do("a narrow window", chromedp.EmulateViewport(320, 640))
	for _, h := range []string{"day=" + on, "desk", "case=" + caseID, "advisement", "folders", "tools", "sharing", "search=Fictional"} {
		p.do(h, chromedp.Evaluate(fmt.Sprintf(`document.querySelector("main").replaceChildren(); location.hash = %q`, h), nil))
		p.until(h+" is drawn", `document.querySelector("main h1") && !document.querySelector("main > .empty:only-child")`)
		p.until(h+" fits 320 px", `document.documentElement.scrollWidth <= 320`)
		p.axe(h + " at 320 px")
	}
	p.shot("bench-narrow")
	p.do("a wide window", chromedp.EmulateViewport(1280, 900))
	p.key("Español")
	p.until("Spanish", `document.documentElement.lang === "es" && document.querySelector("#nav").textContent.includes("Mi escritorio")`)

	// The clerk opens the judge's bench, sees no private note, and cannot
	// share it; someone never let in has nothing to open.
	p.do("the clerk", chromedp.Navigate(hs.URL+"/as/"+rosaU), chromedp.Navigate(hs.URL+"/workspace/bench/?lang=en#case="+caseID))
	p.until("the judge's bench", `document.querySelector("#whose").textContent === "Bench of Celia Moreno" && document.querySelector(".viewer select")`)
	p.until("nothing private", `!document.querySelector("main").textContent.includes("ask about the bond") && !document.querySelector("#nav").textContent.includes("Sharing") && !document.querySelector(".why")`)
	p.axe("a shared bench")
	p.do("someone else", chromedp.Navigate(hs.URL+"/as/"+danielU), chromedp.Navigate(hs.URL+"/workspace/bench/?lang=en"))
	p.until("no bench", `document.querySelector("main").textContent.includes("You have no bench to open")`)
}
