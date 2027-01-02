package e2e

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/binder"
	"openxcms/internal/calendar"
	"openxcms/internal/migrate"
	"openxcms/internal/objstore"
	"openxcms/internal/office"
	"openxcms/internal/reader"
	"openxcms/internal/store"
)

// testSchema is a schema of the test's own with the named migrations.
func testSchema(t *testing.T, env string, sets ...string) (url, schema string) {
	t.Helper()
	if url = os.Getenv(env); url == "" {
		t.Skipf("set %s to run the attorney office's browser test (scripts/dev-db.sh env)", env)
	}
	ctx := context.Background()
	schema = fmt.Sprintf("natcms_offe2e_%d", time.Now().UnixNano())
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		conn.Close(context.Background())
	})
	for _, s := range sets {
		if _, err := migrate.Apply(ctx, conn, migrate.Dir(root), s); err != nil {
			t.Fatal(err)
		}
	}
	return url, schema
}

func officeSite(t *testing.T) string {
	t.Helper()
	browserPath(t)
	ctx := context.Background()
	u, schema := testSchema(t, "OPENXCMS_TEST_ANNOTATION_URL", "annotation")
	db, err := store.OpenAnnotation(ctx, "offices", u, store.Options{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Pool.Close)
	u, schema = testSchema(t, "OPENXCMS_TEST_DATABASE_URL", "primary", "dev-seed")
	court, err := store.OpenExternal(ctx, u, store.Options{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(court.Pool.Close)
	cal, err := calendar.Load(filepath.Join(root, "definitions/calendars/example.calendar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	files := t.TempDir()
	started := time.Now()
	day, _ := time.Parse(time.RFC3339, "2027-02-01T17:00:00Z")
	srv := office.New(office.Config{Reader: reader.Config{Sessions: office.DevSessions{Base: "/counsel"}, External: court, Base: "/counsel"}, Offices: db,
		Files: func(id string) objstore.Store { return objstore.Dir{Root: filepath.Join(files, id)} }, Calendar: cal, Styles: binder.Styles(),
		Now: func() time.Time { return day.Add(time.Since(started)) }})
	if err := srv.SeedDev(ctx); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return hs.URL + "/counsel/"
}

// press clicks the first visible button or link whose text is this.
func press(text string) chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		js := fmt.Sprintf(`(() => { const top = [...document.querySelectorAll("dialog[open]")].at(-1) || document;
			const b = [...top.querySelectorAll("button, a")].find(x => x.textContent.trim() === %q && x.offsetParent); if (!b) return false; b.focus(); b.click(); return true; })()`, text)
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			var ok bool
			if err := chromedp.Evaluate(js, &ok).Do(ctx); err != nil || ok {
				return err
			}
			if time.Now().After(end) {
				return fmt.Errorf("no button %q", text)
			}
		}
	})
}

// fill sets a named field of the open dialog, as a person's input would.
func fill(name, value string) chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		var ok bool
		err := chromedp.Evaluate(fmt.Sprintf(`(() => { const d = [...document.querySelectorAll("dialog[open]")].at(-1), f = d && d.querySelector("[name=%s]"); if (!f) return false;
			f.value = %q; f.dispatchEvent(new Event("input", {bubbles: true})); f.dispatchEvent(new Event("change", {bubbles: true})); return f.value === %q; })()`, name, value, value), &ok).Do(ctx)
		if err == nil && !ok {
			err = fmt.Errorf("could not fill %s with %q", name, value)
		}
		return err
	})
}

func TestAttorneyOffice(t *testing.T) {
	base := officeSite(t)
	ctx := binderBrowser(t)
	title := func(what, want string) {
		t.Helper()
		eventually(t, ctx, what, fmt.Sprintf(`document.querySelector("main h1")?.textContent.includes(%q)`, want), 5*time.Second)
	}
	run(t, ctx, chromedp.Navigate(base))
	title("the first page", "My day")
	// A member's own office, and no sign of the other one in the service.
	eventually(t, ctx, "the office's name", `document.querySelector("#office").textContent.startsWith("Bellamy & Raman") && !document.querySelector("main").textContent.includes("County") && !document.querySelector("select[aria-label=Office]")`, 2*time.Second)
	axeScan(t, ctx, "my day", "body")

	// A new matter by keyboard, with a refused empty form on the way.
	run(t, ctx, press("Matters"))
	title("matters", "Matters")
	axeScan(t, ctx, "matters", "body")
	run(t, ctx, press("Add: Matter"))
	eventually(t, ctx, "the first field has the focus", `document.activeElement.name === "title"`, 2*time.Second)
	axeScan(t, ctx, "the matter form", "dialog")
	run(t, ctx, chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "a missing title is named", `document.activeElement.name === "title" && document.activeElement.getAttribute("aria-invalid") === "true" && document.querySelector("dialog .wrong").textContent === "This is needed."`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent("Estate of Fictional Person"), fill("practice", "probate"), fill("side", "petitioner"), chromedp.KeyEvent(kb.Enter))
	title("the new matter", "Estate of Fictional Person")
	eventually(t, ctx, "the office's step made a task", `document.querySelector("main").textContent.includes("Send the engagement letter")`, 2*time.Second)
	axeScan(t, ctx, "a matter", "body")

	// A person who is new to the office, from inside another form.
	run(t, ctx, press("People"))
	eventually(t, ctx, "the People page or tab", `location.hash.length > 1`, time.Second)
	run(t, ctx, chromedp.Evaluate(`history.back()`, nil))
	title("back at the matter", "Estate of Fictional Person")
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.tabs a[href$="/people"]').click()`, nil), press("Add: Person in the matter"), press("New…"), fill("name", "Lionel Pratt"), press("Save"))
	eventually(t, ctx, "the new person is chosen", `document.querySelectorAll("dialog").length === 1 && document.querySelector("dialog [name=contact]").selectedOptions[0].textContent === "Lionel Pratt"`, 5*time.Second)
	run(t, ctx, fill("role", "witness"), press("Save"))
	eventually(t, ctx, "the person is in the matter", `document.querySelector("main table").textContent.includes("Lionel Pratt")`, 5*time.Second)

	// A document with a file, and a wall time that survives the round trip.
	file := filepath.Join(t.TempDir(), "will.txt")
	if err := os.WriteFile(file, []byte("a fictional will"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.tabs a[href$="/documents"]').click()`, nil), press("Add: Document"), fill("title", "Will"), fill("kind", "other"), press("Save"),
		chromedp.WaitReady(`main input[type=file]`, chromedp.ByQuery), chromedp.SetUploadFiles(`main input[type=file]`, []string{file}, chromedp.ByQuery))
	eventually(t, ctx, "the file is kept", `[...document.querySelectorAll("main a")].some(a => a.textContent === "will.txt")`, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.tabs a[href$="/dates"]').click()`, nil), press("Add: Event"), fill("title", "Reading"), fill("kind", "meeting"), fill("startsAt", "2027-03-14T09:30"), press("Save"))
	eventually(t, ctx, "the court's wall time", `document.querySelector("main").textContent.includes("Mar 14, 2027, 9:30")`, 5*time.Second)
	for _, tab := range []string{"team", "evidence", "discovery", "conditions", "work", "activity"} {
		run(t, ctx, chromedp.Evaluate(`document.querySelector('.tabs a[href$="/`+tab+`"]').click()`, nil))
		eventually(t, ctx, tab, `document.querySelector('.tabs a[href$="/`+tab+`"]').getAttribute("aria-current") === "page"`, 5*time.Second)
		eventually(t, ctx, tab+" keeps the focus", `document.activeElement === document.querySelector('.tabs a[href$="/`+tab+`"]')`, 2*time.Second)
		axeScan(t, ctx, tab, "body")
	}

	// A draft from a template that asks a question.
	run(t, ctx, press("Draft documents"), chromedp.Evaluate(`(() => { const s = document.querySelector("dialog [name=template]"); s.value = [...s.options].find(o => o.text === "Client letter").value; })()`, nil), press("Next"))
	eventually(t, ctx, "the template's question", `document.querySelector("dialog label")?.textContent.startsWith("Message")`, 2*time.Second)
	run(t, ctx, chromedp.KeyEvent("Hello"), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "drafted", `document.querySelector("#status").textContent === "Documents drafted: 1."`, 5*time.Second)

	// A conflict search finds the person just added.
	run(t, ctx, chromedp.Evaluate(`location.hash = "conflicts"`, nil))
	title("conflicts", "Conflict check")
	run(t, ctx, chromedp.SetValue("#names", "Pratt, Lionel", chromedp.ByQuery), press("Search"))
	eventually(t, ctx, "the conflict", `document.querySelector("[aria-live]").textContent.includes("Estate of Fictional Person")`, 5*time.Second)
	axeScan(t, ctx, "conflicts", "body")

	for _, p := range [][2]string{{"calendar", "Calendar"}, {"contacts", "People"}, {"reports/caseload", "Reports"}, {"reports/timeByMatter", "Reports"}, {"setup/template", "Office setup"}, {"search/Solano", "Solano"}} {
		run(t, ctx, chromedp.Evaluate(`location.hash = "`+p[0]+`"`, nil))
		title(p[0], p[1])
		axeScan(t, ctx, p[0], "body")
	}
	// Narrow: nothing runs off the side.
	run(t, ctx, chromedp.EmulateViewport(320, 640), chromedp.Evaluate(`location.hash = "matters"`, nil))
	title("matters on a phone", "Matters")
	eventually(t, ctx, "no sideways scroll", `document.documentElement.scrollWidth <= 320`, 2*time.Second)
	run(t, ctx, chromedp.EmulateViewport(1280, 800))

	// Spanish, and the other office as if it had the service to itself.
	run(t, ctx, press("Español"))
	title("in Spanish", "Asuntos")
	eventually(t, ctx, "the page's language", `document.documentElement.lang === "es" && document.querySelector("#nav").textContent.includes("Mi día")`, 2*time.Second)
	axeScan(t, ctx, "matters in Spanish", "body")
	run(t, ctx, chromedp.Navigate(base+"api/v1/auth/signin?as="+office.DevPeople[3].ID), chromedp.Navigate(base+"?lang=en#matters"))
	title("the county's matters", "Matters")
	eventually(t, ctx, "only the county's", `document.querySelector("#office").textContent.includes("County") && document.querySelector("main table").textContent.includes("Fenwick") && !document.querySelector("main").textContent.includes("Solano")`, 5*time.Second)
}

func TestSupervisionAgency(t *testing.T) {
	base := officeSite(t)
	ctx := binderBrowser(t)
	title := func(what, want string) {
		t.Helper()
		eventually(t, ctx, what, fmt.Sprintf(`document.querySelector("main h1")?.textContent.includes(%q)`, want), 5*time.Second)
	}
	has := func(what, want string) {
		t.Helper()
		eventually(t, ctx, what, fmt.Sprintf(`document.querySelector("main").textContent.includes(%q)`, want), 5*time.Second)
	}
	as := func(i int, query string) {
		run(t, ctx, chromedp.Navigate(base+"api/v1/auth/signin?as="+office.DevPeople[i].ID), chromedp.Navigate(base+query))
	}
	as(9, "?lang=en") // the officer
	title("the officer's day", "My day")
	has("what needs attention", "Violation to answer")
	eventually(t, ctx, "an agency's menu", `["Cases", "Drug testing", "Agency setup"].every(x => document.querySelector("#nav").textContent.includes(x)) && !document.querySelector("#nav").textContent.includes("Conflict")`, 2*time.Second)
	axeScan(t, ctx, "the officer's day", "body")
	run(t, ctx, press("Cases"))
	title("cases", "Cases")
	axeScan(t, ctx, "cases", "body")
	run(t, ctx, press("Casey Ambrose"))
	title("the case", "Casey Ambrose")
	has("the safety warning", "Large dog")
	has("the standing", "6 of 40 hours")
	has("the guide", "Spoken warning")
	axeScan(t, ctx, "the case", "body")
	for _, tab := range []string{"terms", "visits", "plan", "testing", "responses", "phases", "investigations", "people", "money"} {
		run(t, ctx, chromedp.Evaluate(`document.querySelector('.tabs a[href$="/`+tab+`"]').click()`, nil))
		eventually(t, ctx, tab, `document.querySelector('.tabs a[href$="/`+tab+`"]').getAttribute("aria-current") === "page"`, 5*time.Second)
		axeScan(t, ctx, tab, "body")
	}
	tab := func(name string) {
		run(t, ctx, chromedp.Evaluate(`document.querySelector('.tabs a[href$="/`+name+`"]').click()`, nil))
		eventually(t, ctx, name, `document.querySelector('.tabs a[href$="/`+name+`"]').getAttribute("aria-current") === "page"`, 5*time.Second)
	}

	// An assessment: the instrument, then its questions; the level follows.
	tab("plan")
	run(t, ctx, press("Add: Assessment"), chromedp.Evaluate(`(() => { const s = document.querySelector("dialog [name=instrument]"); s.value = s.options[1].value; })()`, nil), fill("purpose", "reassessment"), press("Next"))
	eventually(t, ctx, "the questions", `document.querySelectorAll("dialog select").length === 5`, 5*time.Second)
	axeScan(t, ctx, "the questions", "dialog")
	run(t, ctx, press("Save"))
	eventually(t, ctx, "an answer is missing", `document.querySelector("dialog .wrong").textContent === "This is needed."`, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelectorAll("dialog select").forEach(s => { s.value = s.options[s.options.length - 1].value; })`, nil), press("Save"))
	eventually(t, ctx, "the score", `document.querySelector("#status").textContent.startsWith("Score 11: Maximum.")`, 5*time.Second)
	has("the needs", "Substance use")

	// An answer to the violation, then a payment.
	tab("responses")
	run(t, ctx, press("Add: Response"), fill("kind", "sanction"), fill("behavior", "Missed the appointment"), fill("action", "Spoken warning"),
		chromedp.Evaluate(`(() => { const s = document.querySelector("dialog [name=violation]"); s.value = s.options[1].value; })()`, nil), press("Save"))
	has("the violation is handled", "Handled by the agency")
	tab("money")
	run(t, ctx, press("Add: Payment"), chromedp.Evaluate(`(() => { const s = document.querySelector("dialog [name=obligation]"); s.value = s.options[1].value; })()`, nil), fill("amount", "20"), fill("method", "cash"), press("Save"))
	has("the payment", "$20.00")

	// A random draw.
	run(t, ctx, press("Drug testing"))
	title("drug testing", "Drug testing")
	run(t, ctx, press("Draw at random"), fill("group", "blue"), fill("count", "1"), chromedp.Evaluate(`document.querySelector("dialog form").requestSubmit()`, nil))
	has("the draw", "Drawn: 1 of 2")
	axeScan(t, ctx, "the draw", "body")

	as(8, "?lang=en#reports/contactStandards") // the supervisor
	has("contact standards", "Mina Okonjo")
	axeScan(t, ctx, "contact standards", "body")
	run(t, ctx, chromedp.Evaluate(`location.hash = "setup/instrument"`, nil))
	title("setup", "Agency setup")
	has("the instrument", "Example needs screen")
	axeScan(t, ctx, "the instruments", "body")

	// The supervised person: their own page and nothing else, by keyboard.
	as(11, "?lang=es")
	title("the person's page", "Casey Ambrose: su supervisión")
	has("their appointment", "Office appointment")
	eventually(t, ctx, "no violation, no menu", `!document.querySelector("main").textContent.includes("Did not come") && document.querySelector("#nav").hidden`, 2*time.Second)
	axeScan(t, ctx, "the person's page", "body")
	run(t, ctx, press("Reportarse"))
	eventually(t, ctx, "the check-in form", `document.activeElement.name === "moved"`, 2*time.Second)
	axeScan(t, ctx, "the check-in form", "dialog")
	run(t, ctx, chromedp.KeyEvent(" "), press("Enviar"))
	eventually(t, ctx, "what happened is asked", `document.activeElement.name === "message"`, 5*time.Second)
	run(t, ctx, chromedp.KeyEvent("Me mudo el lunes"), press("Enviar"))
	eventually(t, ctx, "checked in", `document.querySelector("#status").textContent === "Su reporte quedó registrado."`, 5*time.Second)
	run(t, ctx, chromedp.EmulateViewport(320, 640))
	eventually(t, ctx, "no sideways scroll", `document.documentElement.scrollWidth <= 320`, 2*time.Second)
}
