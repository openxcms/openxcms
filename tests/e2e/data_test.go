package e2e

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
)

type reportStaff struct{}

func (reportStaff) Viewer(r *http.Request) (configarea.Viewer, bool) {
	c, err := r.Cookie("natcms_dev_user")
	if err == nil {
		for _, v := range staff {
			if v.UserID == c.Value {
				return v, true
			}
		}
	}
	return configarea.Viewer{}, false
}

func TestDataArea(t *testing.T) {
	db := configDatabase(t)
	services, err := configarea.Load(filepath.Join(root, "ui/config/catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	st := configarea.Store{Pool: db.Pool, Catalog: services}
	if err := st.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	workspace, err := url.Parse(site(t, true))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := dataarea.Mount(mux, db.Pool, reportStaff{}, filepath.Join(root, "ui")); err != nil {
		t.Fatal(err)
	}
	mux.Handle("/", httputil.NewSingleHostReverseProxy(workspace))
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx := binderBrowser(t)
	q := chromedp.ByQuery
	run(t, ctx, chromedp.Navigate(server.URL+"/data/"), chromedp.WaitVisible("#user", q))
	eventually(t, ctx, "signed out", `document.querySelector("main").textContent.includes("fictional")`, 4*time.Second)
	axeScan(t, ctx, "data sign-in", "body")
	run(t, ctx, chromedp.SetValue("#user", rosaID, q), chromedp.WaitVisible("#search", q))
	eventually(t, ctx, "all reports", `document.querySelectorAll(".tile").length===30`, 3*time.Second)
	axeScan(t, ctx, "data binder", "body")
	run(t, ctx, chromedp.Evaluate(`void (async () => {
    for (const spec of Object.values(catalog.reports)) {
      const source = await request("reports/" + spec.id + "?rows=all", null, navigation.signal);
      const query = "SELECT " + spec.listing.columns.map(fieldName).join(", ") + " FROM " + spec.id;
      const result = await runListing(spec,source,query,navigation.signal);
      if (result.rows.length !== source.rows.length || result.columns.length !== spec.listing.columns.length) throw Error(spec.id);
    }
    window.checkedListings = true;
  })()`, nil))
	eventually(t, ctx, "every listing query", `window.checkedListings === true`, 25*time.Second)
	run(t, ctx, chromedp.Focus(`a[href="#integration/efiling"]`, q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("#extract-source", q))
	axeScan(t, ctx, "integration source", "body")
	run(t, ctx, chromedp.SetValue("#extract-source", "caseFlow", q), chromedp.Click("#build", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "integration query", `document.querySelector("#sqlstmt").value.includes("FROM caseFlow") && !document.querySelector("#mode")`, 3*time.Second)
	axeScan(t, ctx, "integration query", "body")
	run(t, ctx, chromedp.SendKeys("#name", "Monthly extract", q), chromedp.SetValue("#sqlstmt", "SELECT filed FROM caseFlow LIMIT 2", q), chromedp.Click("#add-sort", q), chromedp.Click("#save", q))
	eventually(t, ctx, "integration results", `document.querySelector("h1")?.textContent==="Monthly extract" && document.querySelectorAll("tbody tr").length===2 && !document.querySelector("[data-mode=dashboard]")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#download", q))
	eventually(t, ctx, "integration csv", `document.querySelector('[role=status]').textContent.includes("Downloaded 2")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#query", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "reopen integration SQL", `document.querySelector("#sqlstmt").value.includes("ORDER BY month ASC")`, 3*time.Second)
	run(t, ctx, chromedp.SetValue("#sqlstmt", "SELECT filed FROM caseFlow LIMIT 1", q), chromedp.Click("#save", q))
	eventually(t, ctx, "edited extract", `document.querySelector("#edit") && document.querySelectorAll("tbody tr").length===1`, 5*time.Second)
	run(t, ctx, chromedp.Click(`main > a:first-child`, q), chromedp.WaitVisible("#search", q))
	run(t, ctx, chromedp.SendKeys("#search", "clickhouse", q))
	eventually(t, ctx, "warehouse reports", `document.querySelectorAll(".warehouse .tile").length===5`, 3*time.Second)
	run(t, ctx, chromedp.Focus(`a[href="#caseFlow"]`, q), chromedp.KeyEvent("\r"), chromedp.WaitVisible(".metric svg", q))
	axeScan(t, ctx, "data dashboard", "body")
	run(t, ctx, chromedp.Focus("[data-mode=listing]", q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("tbody td", q),
		chromedp.Focus("#query", q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "chart titles", `document.querySelector('input[name=charts]').parentElement.textContent==="Filings and dispositions by practice"`, 3*time.Second)
	axeScan(t, ctx, "clone report", "body")
	run(t, ctx, chromedp.SetValue(".query select[aria-label=Operator]", "LIKE", q), chromedp.SetValue(".query input", "%", q), chromedp.Click("#add-filter", q), chromedp.Click("#add-group", q), chromedp.Click("#preview-query", q))
	eventually(t, ctx, "filter and group preview", `document.querySelector(".query th:last-child")?.textContent==="result" && document.querySelector("#sqlstmt").value.includes("WHERE month")`, 5*time.Second)
	run(t, ctx, chromedp.SetValue("#sqlstmt", "SELECT * FROM caseFlow; SELECT 2", q), chromedp.Click("#preview-query", q))
	eventually(t, ctx, "reject multiple statements", `document.querySelector(".query [aria-live]").textContent.includes("Check the SELECT")`, 5*time.Second)
	run(t, ctx, chromedp.SetValue("#sqlstmt", "SELECT month, practice, filed, disposed, net, rate FROM caseFlow LIMIT 2", q),
		chromedp.Click("#add-sort", q), chromedp.Click(".query summary", q), chromedp.Click("#add-link", q))
	run(t, ctx, chromedp.SendKeys("#name", "Monthly series", q),
		chromedp.Click("input[name=columns]", q), chromedp.Click("input[name=charts]", q),
		chromedp.SetValue("#role-examiner", "view", q), chromedp.Focus("#save", q), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "saved listing", `document.querySelector("h1")?.textContent==="Monthly series" && document.querySelectorAll("th").length===5 && document.querySelectorAll("tbody tr").length===2`, 5*time.Second)
	axeScan(t, ctx, "saved listing", "body")
	run(t, ctx, chromedp.Click("#download", q))
	eventually(t, ctx, "download", `document.querySelector('[role=status]').textContent.includes("Downloaded 2")`, 4*time.Second)
	run(t, ctx, chromedp.Click("#edit", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "SQL and backlinks", `document.querySelector("#sqlstmt").value.includes("ORDER BY month ASC LIMIT 2") && document.querySelector(".query li") !== null`, 3*time.Second)
	run(t, ctx, chromedp.SetValue("#name", "Monthly counts", q), chromedp.SetValue("#mode", "dashboard", q), chromedp.Click("#save", q))
	eventually(t, ctx, "edited copy", `document.querySelector("h1")?.textContent==="Monthly counts" && document.querySelectorAll(".charts section").length===1`, 5*time.Second)
	run(t, ctx, chromedp.SetValue("#user", danielID, q))
	eventually(t, ctx, "shared report", `document.querySelectorAll(".tile").length===31`, 5*time.Second)
	run(t, ctx, chromedp.Click(".tile", q), chromedp.WaitVisible("#clone", q))
	eventually(t, ctx, "view only", `document.querySelector("h1")?.textContent==="Monthly counts" && !document.querySelector("#edit")`, 3*time.Second)
	run(t, ctx, chromedp.Click("#language", q))
	eventually(t, ctx, "Spanish labels", `document.querySelector("#clone")?.textContent==="Clonar" && document.querySelector(".figures")?.textContent.includes("Resueltos")`, 5*time.Second)
	run(t, ctx, chromedp.Click("main > a:first-child", q), chromedp.WaitVisible("#search", q))
	eventually(t, ctx, "Spanish integration", `document.querySelector('a[href="#integration/efiling"] strong')?.textContent==="Presentación electrónica"`, 3*time.Second)
	run(t, ctx, chromedp.Click("#sign-out", q))
	eventually(t, ctx, "signed out of the workspace", `!!document.querySelector(".people") && !document.querySelector(".figures")`, 4*time.Second)
}
