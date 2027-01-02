package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The demo start page opens the workspace as the user whose tile is chosen.
func TestDemoOpensWorkspaceAsChosenUser(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID) // signed in as the clerk first
	run(t, ctx,
		chromedp.Navigate(base+"/try/"),
		chromedp.WaitVisible(`a.tile[data-user-id]`, chromedp.ByQuery),
	)
	axeScan(t, ctx, "demo start page", "body")
	var tiles []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.tile .tile-title')].map(n => n.textContent)`, &tiles))
	if got := strings.Join(tiles, ", "); got != "Probate clerk, Probate examiner, Probate judge, Court investigator, Family courtroom clerk, Fiscal clerk, Civil clerk, Criminal clerk, Family law judge, Criminal judge, System Admin, Forms, Public portal, Attorney office, Supervision agency" {
		t.Fatalf("tiles: %s", got)
	}
	var portal string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('a.tile[data-id="portal"]').getAttribute('href')`, &portal))
	if portal != "/workspace/portal/" {
		t.Fatalf("public portal tile links to %q", portal)
	}

	// Choose the judge by keyboard: the workspace opens as Celia, on her start page.
	run(t, ctx,
		chromedp.Focus(`a.tile[data-user-id="`+celiaID+`"]`, chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
	)
	eventually(t, ctx, "signed in as the judge", `(document.querySelector('.menubar-user .avatar-img').getAttribute('href') || '').endsWith('celia-moreno.svg')`, 5*time.Second)
	eventually(t, ctx, "the judge's start page", `!document.getElementById('view-hearings').hidden`, 3*time.Second)
	var search string
	run(t, ctx, chromedp.Evaluate(`location.search`, &search))
	if search != "" {
		t.Fatalf("sign-in parameter left in the address: %q", search)
	}
	// The session holds after a reload.
	run(t, ctx, chromedp.Reload())
	eventually(t, ctx, "still the judge", `(document.querySelector('.menubar-user .avatar-img').getAttribute('href') || '').endsWith('celia-moreno.svg')`, 5*time.Second)
}

// Forms opens a page of use cases; an available one opens its packet.
func TestDemoFormsUseCases(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.Navigate(base+"/try/"),
		chromedp.WaitVisible(`a.tile[data-id="forms"]`, chromedp.ByQuery),
		chromedp.Click(`a.tile[data-id="forms"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`a.tile[data-id="CV-COMPLAINT-PACKET"]`, chromedp.ByQuery),
	)
	axeScan(t, ctx, "demo forms page", "body")
	var text string
	run(t, ctx, chromedp.Text(`main`, &text, chromedp.ByQuery))
	for _, want := range []string{"Adopt a child", "Start a civil lawsuit", "Coming soon", "Family"} {
		if !strings.Contains(text, want) {
			t.Errorf("forms page is missing %q", want)
		}
	}
	// The library lists all 118 research forms; each opens its completed example.
	eventually(t, ctx, "118 library forms", `document.querySelectorAll('.form-list a').length === 118`, 2*time.Second)
	var example string
	run(t, ctx, chromedp.Evaluate(`fetch(document.querySelector('a[href="examples/CA-ADOPT-200.svg"]').href).then(r => r.ok ? r.text() : '')`, &example, awaitPromise))
	if !strings.Contains(example, "Sky Finch") || !strings.Contains(example, "Not the official form") {
		t.Error("the adoption request example is not drawn with its answers and notice")
	}
	run(t, ctx, chromedp.Click(`a.tile[data-id="CA-ADOPT-PACKET"]`, chromedp.ByQuery))
	eventually(t, ctx, "adoption packet open", `!!document.querySelector('#packet-CA-ADOPT-PACKET:not([hidden])')`, 5*time.Second)
	run(t, ctx, chromedp.Navigate(base+"/try/forms/"))
	run(t, ctx, chromedp.WaitVisible(`a.tile[data-id="CV-COMPLAINT-PACKET"]`, chromedp.ByQuery))
	run(t, ctx, chromedp.Click(`a.tile[data-id="CV-COMPLAINT-PACKET"]`, chromedp.ByQuery))
	eventually(t, ctx, "civil packet open", `!!document.getElementById('packet-CV-COMPLAINT-PACKET') && !document.getElementById('packet-CV-COMPLAINT-PACKET').hidden`, 5*time.Second)
}

func TestDemoResearchOrderExample(t *testing.T) {
	base := site(t, true)
	ctx := binderBrowser(t)
	run(t, ctx, chromedp.Navigate(base+"/try/forms/"))
	eventually(t, ctx, "medical consent order in the library", `!!document.querySelector('a[href="examples/CA-GC-385.svg"]')`, 5*time.Second)
	axeScan(t, ctx, "medical consent order link", `a[href="examples/CA-GC-385.svg"]`)
	var example string
	run(t, ctx, chromedp.Evaluate(`fetch(document.querySelector('a[href="examples/CA-GC-385.svg"]').href).then(r => r.ok ? r.text() : '')`, &example, awaitPromise))
	if !strings.Contains(example, "Riley Dell") || !strings.Contains(example, "Not the official form") {
		t.Error("the medical consent order example is missing its fictional answers or notice")
	}
}

func TestDemoFormFinder(t *testing.T) {
	const question = "I manage money for a fictional person and need to report it."
	finder := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Prompt string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Prompt != question || r.Header.Get("Cookie") != "" {
			t.Error("unexpected form finder request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"packets":["GC-ACCOUNT-PACKET","unknown-packet"]}`))
	})
	base := siteWithFormFinder(t, true, finder)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.Navigate(base+"/try/forms/"),
		chromedp.WaitVisible("#finder-prompt", chromedp.ByQuery),
		chromedp.SendKeys("#finder-prompt", question, chromedp.ByQuery),
		chromedp.KeyEvent("\t"),
		chromedp.KeyEvent(" "),
		chromedp.WaitVisible("#form-finder a.tile", chromedp.ByQuery),
	)
	eventually(t, ctx, "one catalog result and an announcement", `document.querySelectorAll('#form-finder a.tile').length === 1 && document.querySelector('#form-finder [role=status]').textContent === 'Suggested demo packets'`, 2*time.Second)
	axeScan(t, ctx, "form finder results", "#form-finder")
	run(t, ctx, chromedp.Click("#form-finder a.tile", chromedp.ByQuery))
	eventually(t, ctx, "account packet open", `!!document.querySelector('#packet-GC-ACCOUNT-PACKET:not([hidden])')`, 5*time.Second)
}

// A production build ignores the demo's sign-in parameter.
func TestSignInLinkIgnoredInProductionBuild(t *testing.T) {
	base := site(t, false)
	ctx := browser(t, base, rosaID)
	run(t, ctx, chromedp.Navigate(base+"/workspace/?as="+celiaID))
	eventually(t, ctx, "workspace loaded", `!!document.querySelector('#view-dashboard .tile-row')`, 5*time.Second)
	var name string
	run(t, ctx, chromedp.Evaluate(`fetch('/workspace/api/v1/me').then(r => r.json()).then(u => u.displayName)`, &name, awaitPromise))
	if name != "Rosa Okafor" {
		t.Fatalf("signed in as %q in a production build", name)
	}
}
