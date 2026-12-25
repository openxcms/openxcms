package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/binder"
	"openxcms/internal/configarea"
	"openxcms/internal/migrate"
	"openxcms/internal/store"
)

// devStaff is a development switcher with two fictional staff members, so
// the test needs no court database: a deployment manager and a clerk.
type devStaff struct{}

var staff = []configarea.Viewer{
	{UserID: "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22", Name: "Daniel Whitfield", Title: "Probate examiner", Roles: []string{"examiner", configarea.ChangeRole}},
	{UserID: "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11", Name: "Rosa Okafor", Title: "Probate clerk", Roles: []string{"clerk"}},
}

func (devStaff) Viewer(r *http.Request) (configarea.Viewer, bool) {
	c, err := r.Cookie(configarea.DevCookie)
	if err != nil {
		return configarea.Viewer{}, false
	}
	i := slices.IndexFunc(staff, func(v configarea.Viewer) bool { return v.UserID == c.Value })
	if i < 0 {
		return configarea.Viewer{}, false
	}
	return staff[i], true
}
func (devStaff) Users(context.Context) ([]configarea.Viewer, error) { return staff, nil }
func (devStaff) SignIn(w http.ResponseWriter, _ *http.Request, id string) bool {
	if !slices.ContainsFunc(staff, func(v configarea.Viewer) bool { return v.UserID == id }) {
		return false
	}
	http.SetCookie(w, &http.Cookie{Name: configarea.DevCookie, Value: id, Path: "/config/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return true
}
func (devStaff) SignOut(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: configarea.DevCookie, Value: "", Path: "/config/", MaxAge: -1})
}

// configSite serves the configuration area at /config/ over a
// configuration database schema of the test's own.
func configDatabase(t *testing.T) *store.Config {
	t.Helper()
	u := os.Getenv("OPENXCMS_TEST_CONFIG_URL")
	if u == "" {
		t.Skip("set OPENXCMS_TEST_CONFIG_URL to run the configuration area's browser test (scripts/dev-db.sh env)")
	}
	browserPath(t)
	ctx := context.Background()
	schema := fmt.Sprintf("natcms_cfge2e_%d", time.Now().UnixNano())
	conn, err := pgx.Connect(ctx, u)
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
	if _, err := migrate.Apply(ctx, conn, migrate.Dir(root), "config"); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenConfig(ctx, u, store.Options{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Pool.Close)
	return db
}

func configSite(t *testing.T) string {
	db := configDatabase(t)
	ctx := context.Background()
	cat, err := configarea.Load(filepath.Join(root, "ui/config/catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	st := &configarea.Store{Pool: db.Pool, Catalog: cat}
	if err := st.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	srv := &configarea.Server{Base: "/config", Store: st, Auth: devStaff{}, Dev: devStaff{}, BinderStyles: binder.Styles()}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	return hs.URL
}

// The configuration area: signing in with the switcher, the binder-like
// tiles and search, an item's facts and settings, a keyboard-only change
// with its reason, a refused value, the history, and a view-only user, all
// with an accessibility scan.
func TestConfigurationArea(t *testing.T) {
	base := configSite(t)
	ctx := binderBrowser(t)
	var text string
	var n int
	run(t, ctx,
		chromedp.Navigate(base+"/config/"),
		chromedp.WaitVisible("#dev-user-list button", chromedp.ByQuery),
	)
	axeScan(t, ctx, "configuration sign-in", "main")
	run(t, ctx,
		chromedp.Click(`#dev-user-list li:first-child button`, chromedp.ByQuery),
		chromedp.WaitVisible("#groups .frame", chromedp.ByQuery),
		chromedp.Evaluate(`[...document.querySelectorAll("#groups h2")].map(h => h.textContent).join(",")`, &text),
	)
	if text != "Databases,Integrations,Configuration files" {
		t.Fatalf("areas %q", text)
	}
	axeScan(t, ctx, "configuration tiles", "main")
	checkBinderLayout(t, ctx)
	run(t, ctx,
		chromedp.SendKeys("#search", "portal", chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelectorAll("#groups .tile").length`, &n),
		chromedp.Evaluate(`document.querySelector("#groups .tile strong").textContent`, &text),
	)
	if n != 1 || text != "Public replica" {
		t.Fatalf("search for portal: %d tiles, first %q", n, text)
	}
	// Open the public replica from its tile, by keyboard.
	run(t, ctx,
		chromedp.Focus("#groups .tile", chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
		chromedp.WaitVisible("#item-title", chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector("#item-facts").textContent`, &text),
	)
	if !strings.Contains(text, "public_case") || !strings.Contains(text, "OPENXCMS_PUBLIC_URL") {
		t.Errorf("public replica facts %q", text)
	}
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#sections").textContent`, &text))
	if !strings.Contains(text, "Portal") || !strings.Contains(text, "Not backed up; resubscribed from the primary") {
		t.Errorf("public replica settings %q", text)
	}
	axeScan(t, ctx, "public replica", "main")

	run(t, ctx, chromedp.Navigate(base+"/config/#clickhouse"))
	eventually(t, ctx, "ClickHouse settings", `document.querySelector("#item-facts").textContent.includes("case_flow_v1") &&
		document.querySelector("#sections").textContent.includes("Loader credential reference")`, 5*time.Second)
	axeScan(t, ctx, "ClickHouse settings", "main")

	// A configuration file, moved here from the binder: its text, read-only,
	// with no Edit button, settings, or history.
	run(t, ctx,
		chromedp.Navigate(base+"/config/#clerk-roles"),
		chromedp.WaitVisible("#file-text", chromedp.ByQuery),
		chromedp.Evaluate(`[document.querySelector("#item-title").textContent, document.querySelector("#item-facts").textContent.includes("ui/roles/clerk.roles.json"),
			document.querySelector("#file-text").textContent.includes('"defaultRole": "observer"'), document.querySelector("#item-form").hidden,
			document.querySelector("#history-section").hidden, document.querySelector("#file-text").getAttribute("aria-label")].join("|")`, &text),
	)
	if text != "clerk.roles.json|true|true|true|true|JSON text of ui/roles/clerk.roles.json" {
		t.Errorf("configuration file: %q", text)
	}
	axeScan(t, ctx, "a configuration file", "main")
	// Back to an item with settings: the form and history return.
	run(t, ctx,
		chromedp.Click(`#item-nav a[href="#queue"]`, chromedp.ByQuery),
		chromedp.WaitVisible("#history-title", chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector("#file").hidden + "|" + document.querySelector("#item-form").hidden`, &text),
	)
	if text != "true|false" {
		t.Errorf("after the file, the queue database: %q", text)
	}

	// The primary: change a replica's WAL limit by keyboard, giving a reason.
	run(t, ctx,
		chromedp.Navigate(base+"/config/#primary"),
		chromedp.WaitVisible(`#item-nav a[href="#primary"][aria-current="page"]`, chromedp.ByQuery),
		chromedp.WaitVisible("#edit", chromedp.ByQuery),
		chromedp.Focus("#edit", chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
		chromedp.WaitVisible("#save-bar", chromedp.ByQuery),
	)
	axeScan(t, ctx, "editing the primary", "main")
	// A value out of range is refused, with the reason at the field.
	run(t, ctx,
		chromedp.SetValue("#f-wal-limit-public-replica", "1", chromedp.ByQuery),
		chromedp.SetValue("#reason", "The public replica holds only the projection", chromedp.ByQuery),
		chromedp.Focus("#save", chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
		chromedp.WaitVisible("#form-status", chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector("#f-wal-limit-public-replica-error").textContent + "|" + document.activeElement.id`, &text),
	)
	if !strings.Contains(text, "must be at least 64") || !strings.HasSuffix(text, "|f-wal-limit-public-replica") {
		t.Errorf("refused value: %q", text)
	}
	run(t, ctx,
		chromedp.SetValue("#f-wal-limit-public-replica", "", chromedp.ByQuery),
		chromedp.SendKeys("#f-wal-limit-public-replica", "4096", chromedp.ByQuery),
		chromedp.Focus("#save", chromedp.ByQuery),
		chromedp.KeyEvent("\r"),
		chromedp.WaitVisible("#history", chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector("#history tbody").textContent`, &text),
	)
	if !strings.Contains(text, "WAL retention limit: Public replica") || !strings.Contains(text, "16,384 MB") || !strings.Contains(text, "4,096 MB") ||
		!strings.Contains(text, "Daniel Whitfield") || !strings.Contains(text, "The public replica holds only the projection") {
		t.Errorf("history %q", text)
	}
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#form-status").textContent + "|" + document.querySelector("#item-facts").textContent`, &text))
	if !strings.Contains(text, "Saved 1 change.") || !strings.Contains(text, "16384 MB (the largest replica limit, workspace-replica)") {
		t.Errorf("after saving: %q", text)
	}
	axeScan(t, ctx, "the primary after a change", "main")

	// A clerk sees the change but cannot edit.
	run(t, ctx,
		// SetValue fires change itself and starts a navigation.
		chromedp.SetValue("#dev-user", staff[1].UserID, chromedp.ByQuery),
		chromedp.WaitVisible("#readonly-note", chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector("#edit").hidden + "|" + document.querySelector("#who-role").textContent + "|" + document.querySelector("#history tbody").textContent.includes("4,096 MB")`, &text),
	)
	if text != "true|Probate clerk · view only|true" {
		t.Errorf("as the clerk: %q", text)
	}
	axeScan(t, ctx, "the primary, view only", "main")
}

func checkBinderLayout(t *testing.T, ctx context.Context) {
	t.Helper()
	q := chromedp.ByQuery
	var original string
	run(t, ctx, chromedp.Evaluate("document.querySelector('.frame').dataset.group", &original),
		chromedp.Focus("#edit-layout", q), chromedp.KeyEvent("\r"), chromedp.WaitVisible(".frame select", q),
		chromedp.SetValue(".frame select", "1", q),
		chromedp.Focus(".frame .layout-tools button:nth-child(2)", q), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "group moved and resized", fmt.Sprintf(`document.querySelectorAll(".frame")[1].dataset.group===%q && document.querySelectorAll(".frame")[1].dataset.columns==="1"`, original), 3*time.Second)
	axeScan(t, ctx, "layout editor", "main")
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible("#edit-layout", q))
	eventually(t, ctx, "saved layout", fmt.Sprintf(`document.querySelectorAll(".frame")[1]?.dataset.group===%q && document.querySelectorAll(".frame")[1].dataset.columns==="1"`, original), 3*time.Second)
	run(t, ctx, chromedp.Click("#edit-layout", q), chromedp.Click("#edit-layout + button", q), chromedp.Click("#edit-layout", q))
	eventually(t, ctx, "reset layout", fmt.Sprintf(`document.querySelector(".frame").dataset.group===%q && !document.querySelector(".frame select")`, original), 3*time.Second)
}
