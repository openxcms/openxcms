package e2e

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// The home page at the site root: accessible, usable by keyboard, and its
// calls to action lead to the demo, the documentation, and the download section.
func TestHomePageCallsToAction(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.Navigate(base+"/"),
		chromedp.WaitVisible(`h1#hero-title`, chromedp.ByQuery),
	)
	// Scanning during the staggered fade captures transient text opacity.
	run(t, ctx, chromedp.Poll(`[...document.querySelectorAll(".trail li")].every(e => getComputedStyle(e).opacity === "1")`, nil))
	axeScan(t, ctx, "home page", "body")

	var hrefs map[string]string
	run(t, ctx, chromedp.Evaluate(`Object.fromEntries([...document.querySelectorAll('[data-cta]')].map(a => [a.dataset.cta, a.getAttribute('href')]))`, &hrefs))
	for cta, want := range map[string]string{"try": "/try/", "try-nav": "/try/", "docs": "/docs/", "download": "https://github.com/openxcms/openxcms", "source": "https://github.com/openxcms/openxcms"} {
		if hrefs[cta] != want {
			t.Errorf("%s links to %q, want %q", cta, hrefs[cta], want)
		}
	}

	// The first Tab reaches the skip link, which moves past the header.
	run(t, ctx, chromedp.KeyEvent(kb.Tab))
	var focused string
	run(t, ctx, chromedp.Evaluate(`document.activeElement.className`, &focused))
	if focused != "skip" {
		t.Fatalf("first Tab focused %q, want the skip link", focused)
	}

	// Try it, by keyboard, opens the demo start page.
	run(t, ctx,
		chromedp.Focus(`a[data-cta="try"]`, chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
		chromedp.WaitVisible(`a.tile[data-user-id]`, chromedp.ByQuery),
	)
	var path string
	run(t, ctx, chromedp.Evaluate(`location.pathname`, &path))
	if path != "/try/" {
		t.Fatalf("Try it opened %q", path)
	}
	// The demo's logo leads back home.
	var brand string
	run(t, ctx, chromedp.Evaluate(`document.querySelector('a.brand').getAttribute('href')`, &brand))
	if brand != "/" {
		t.Errorf("demo logo links to %q", brand)
	}
}

// On a phone the home page fits the screen and keeps Try it in the top bar.
func TestHomePageOnAPhone(t *testing.T) {
	base := site(t, true)
	ctx := browser(t, base, rosaID)
	run(t, ctx,
		chromedp.EmulateViewport(390, 844, chromedp.EmulateMobile),
		chromedp.Navigate(base+"/"),
		chromedp.WaitVisible(`h1#hero-title`, chromedp.ByQuery),
	)
	var width int
	run(t, ctx, chromedp.Evaluate(`document.documentElement.scrollWidth`, &width))
	if width > 390 {
		t.Errorf("page is %d px wide on a 390 px screen", width)
	}
	var shown []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('.top-nav a')].filter(a => a.offsetParent).map(a => a.textContent.trim())`, &shown))
	if got := strings.Join(shown, ", "); got != "Try it" {
		t.Errorf("top bar on a phone shows %q, want only Try it", got)
	}
	var tap float64
	run(t, ctx, chromedp.Evaluate(`Math.min(...[...document.querySelectorAll('.hero .btn')].map(b => b.getBoundingClientRect().height))`, &tap))
	if tap < 44 {
		t.Errorf("hero buttons are %.0f px tall, under the 44 px touch target", tap)
	}
	// Scanning during the staggered fade captures transient text opacity.
	run(t, ctx, chromedp.Poll(`[...document.querySelectorAll(".trail li")].every(e => getComputedStyle(e).opacity === "1")`, nil))
	axeScan(t, ctx, "home page on a phone", "body")
}
