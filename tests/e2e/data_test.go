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
	eventually(t, ctx, "all reports", `document.querySelectorAll(".tile").length===15`, 3*time.Second)
	axeScan(t, ctx, "data binder", "body")
	run(t, ctx, chromedp.SendKeys("#search", "clickhouse", q))
	eventually(t, ctx, "warehouse reports", `document.querySelectorAll(".tile").length===2`, 3*time.Second)
	run(t, ctx, chromedp.Focus(`a[href="#caseFlow"]`, q), chromedp.KeyEvent("\r"), chromedp.WaitVisible(".metric svg", q))
	axeScan(t, ctx, "data dashboard", "body")
	run(t, ctx, chromedp.Focus("[data-mode=listing]", q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("tbody td", q),
		chromedp.Click("#clone", q), chromedp.WaitVisible("#name", q))
	eventually(t, ctx, "chart titles", `document.querySelector('input[name=charts]').parentElement.textContent==="Filings and dispositions by practice"`, 3*time.Second)
	axeScan(t, ctx, "clone report", "body")
	run(t, ctx, chromedp.SendKeys("#name", "Monthly series", q),
		chromedp.Click("input[name=columns]", q), chromedp.Click("input[name=charts]", q),
		chromedp.SetValue("#role-examiner", "view", q), chromedp.Focus("#save", q), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "saved listing", `document.querySelector("h1")?.textContent==="Monthly series" && document.querySelectorAll("th").length===5`, 5*time.Second)
	axeScan(t, ctx, "saved listing", "body")
	run(t, ctx, chromedp.Click("#download", q))
	eventually(t, ctx, "download", `document.querySelector('[role=status]').textContent.includes("Downloaded")`, 4*time.Second)
	run(t, ctx, chromedp.Click("#edit", q), chromedp.SetValue("#name", "Monthly counts", q), chromedp.SetValue("#mode", "dashboard", q), chromedp.Click("#save", q))
	eventually(t, ctx, "edited copy", `document.querySelector("h1")?.textContent==="Monthly counts" && document.querySelectorAll(".charts section").length===1`, 5*time.Second)
	run(t, ctx, chromedp.SetValue("#user", danielID, q))
	eventually(t, ctx, "shared report", `document.querySelectorAll(".tile").length===16`, 5*time.Second)
	run(t, ctx, chromedp.Click(".tile", q), chromedp.WaitVisible("#clone", q))
	eventually(t, ctx, "view only", `document.querySelector("h1")?.textContent==="Monthly counts" && !document.querySelector("#edit")`, 3*time.Second)
	run(t, ctx, chromedp.Click("#language", q))
	eventually(t, ctx, "Spanish labels", `document.querySelector("#clone")?.textContent==="Clonar" && document.querySelector(".figures")?.textContent.includes("Resueltos")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#sign-out", q))
	eventually(t, ctx, "signed out of the workspace", `!!document.querySelector(".people") && !document.querySelector(".figures")`, 4*time.Second)
}
