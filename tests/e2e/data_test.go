package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/internal/store"
)

// dataSite serves the data area over two fictional tables with rows, one
// without, and the development workspace, with a browser that fails the test
// on any script error.
func dataSite(t *testing.T) (string, *store.Config, context.Context) {
	t.Helper()
	db := configDatabase(t)
	if _, err := db.Pool.Exec(t.Context(), `INSERT INTO editor_column VALUES
 ('example_case','id',1,'uuid',false,1),('example_case','caption',2,'text',false,0),
 ('example_party','id',1,'uuid',false,1),('example_party','case_id',2,'uuid',false,0),
 ('example_fee','amount',1,'bigint',false,0);
 INSERT INTO editor_link VALUES ('example_party','party_case',1,'case_id','example_case','id')`); err != nil {
		t.Fatal(err)
	}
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
	if err := dataarea.Mount(mux, db.Pool, devStaff{}, filepath.Join(root, "ui")); err != nil {
		t.Fatal(err)
	}
	// The workspace API, with table rows as tests/integration checks them
	// against the replica.
	results := http.NewServeMux()
	results.HandleFunc("GET /workspace/api/v1/table-rows", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Query().Get("table"), "example_") {
			httputil.NewSingleHostReverseProxy(workspace).ServeHTTP(w, r)
			return
		}
		answers := map[string]string{
			"example_case":  `{"allowed":true,"truncated":false,"withheld":[],"rows":[{"id":"c1","caption":"Example Estate"},{"id":"c2","caption":"Example Guardianship"}]}`,
			"example_party": `{"allowed":true,"truncated":false,"withheld":[],"rows":[{"id":"p1","case_id":"c1"},{"id":"p2","case_id":"c1"},{"id":"p3","case_id":"c2"}]}`,
			"example_fee":   `{"allowed":false,"truncated":false,"withheld":[],"rows":[]}`,
		}
		tables := map[string]json.RawMessage{}
		for _, name := range r.URL.Query()["table"] {
			tables[name] = json.RawMessage(answers[name])
		}
		json.NewEncoder(w).Encode(map[string]any{"asOf": time.Now(), "tables": tables})
	})
	results.Handle("/", httputil.NewSingleHostReverseProxy(workspace))
	upstream := httptest.NewServer(results)
	t.Cleanup(upstream.Close)
	address, err := url.Parse(upstream.URL + "/workspace")
	if err != nil {
		t.Fatal(err)
	}
	dataarea.MountResults(mux, devStaff{}, address)
	mux.Handle("/", results)
	// The same browser protections as cmd/configsvc.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { configarea.ServeProtected(w, r, mux) }))
	t.Cleanup(server.Close)
	ctx := binderBrowser(t)
	run(t, ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`window.shown = s => [...document.querySelectorAll(s)].filter(n => n.offsetParent)`).Do(ctx)
		return err
	}))
	chromedp.ListenTarget(ctx, func(ev any) {
		if e, ok := ev.(*runtime.EventExceptionThrown); ok {
			t.Error(e.ExceptionDetails.Error())
		}
	})
	return server.URL, db, ctx
}

// clickShown clicks the first visible match: the tree also holds closed tables.
func clickShown(selector string) chromedp.Action {
	return chromedp.Evaluate(`shown(`+strconv.Quote(selector)+`)[0].click()`, nil)
}

func TestDataArea(t *testing.T) {
	base, db, ctx := dataSite(t)
	q := chromedp.ByQuery
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible("#search", q))
	checkAreas(t, ctx, "Data")
	eventually(t, ctx, "signed in without a picker", `document.querySelector("#user").textContent==="Maren Solvik · System Admin" && document.cookie==="" && !document.querySelector("header select")`, time.Second)
	eventually(t, ctx, "all reports", `document.querySelectorAll(".tile").length===33`, 3*time.Second)
	axeScan(t, ctx, "data binder", "body")
	checkBinderLayout(t, ctx)
	run(t, ctx, chromedp.Evaluate(`void (async () => {
    const specs = Object.values(catalog.reports);
    const check = async spec => {
      const source = await request("reports/" + spec.id + "?rows=all", null, navigation.signal);
      const query = "SELECT " + spec.listing.columns.map(fieldName).join(", ") + " FROM " + spec.id;
      const result = await runQuery(spec,query,tableReader(spec,navigation.signal),navigation.signal);
      if (result.rows.length !== source.rows.length || result.columns.length !== spec.listing.columns.length) throw Error(spec.id);
    };
    for (let i = 0; i < specs.length; i += 3) await Promise.all(specs.slice(i,i+3).map(check));
    window.checkedListings = true;
  })()`, nil))
	eventually(t, ctx, "every listing query", `window.checkedListings === true`, 25*time.Second)
	run(t, ctx, chromedp.Focus(`a[href="#outgoing/efiling"]`, q), chromedp.KeyEvent("\r"), chromedp.Click("#page-definition", q), chromedp.WaitVisible("#extract-source", q))
	eventually(t, ctx, "blank source and immediate editor", `document.querySelector("#extract-source").value==="" && !!document.querySelector("#sqlstmt") && document.querySelector("#save").disabled && !/fiveql/i.test(document.body.innerText)`, time.Second)
	axeScan(t, ctx, "integration source", "body")
	eventually(t, ctx, "schema and controls", `document.querySelector("#extract-source").selectedOptions[0].textContent==="Any" && !document.querySelector("#tab-graph,#reset-query,#preview-query") && document.querySelector("#tvw [data-object=example_party]") && !document.querySelector("h1").textContent.includes("SQL")`, time.Second)
	// Every table lists its columns, a foreign key opens the table it links to,
	// and a backlink the table that refers back.
	eventually(t, ctx, "every column listed", `document.querySelectorAll("#tvw input").length===6 && [...document.querySelectorAll("#tvw [data-object]")].some(n => n.textContent==="♦ example_party")`, time.Second)
	run(t, ctx, chromedp.Click(`#tvw [data-object="example_party.case_id"]`, q))
	eventually(t, ctx, "property editor", `document.querySelector('#propbox input[aria-label=Links]')?.value==="example_case.id"`, time.Second)
	run(t, ctx, chromedp.SetValue("#propbox input[aria-label=Description]", "Example reference", q), clickShown(`input[aria-label="example_party.case_id"]`))
	sql := `document.querySelector("#sqlstmt").value.replace(/\s+/g," ")`
	eventually(t, ctx, "table selected", `document.querySelector("#extract-source").value==="example_party" && `+sql+`==="SELECT case_id FROM example_party;" && document.querySelector(".tree-table-header.active").textContent==="example_party"`, time.Second)
	run(t, ctx, clickShown(`.toggle-btn[aria-label="example_party.case_id → example_case"]`), clickShown(`input[aria-label="example_case.caption"]`))
	joined := `SELECT example_party.case_id, example_case.caption AS example_case_caption FROM example_party LEFT OUTER JOIN example_case ON example_party.case_id = example_case.id`
	eventually(t, ctx, "join on foreign key", sql+`==="`+joined+`;" && document.querySelectorAll(".query th").length===2`, 4*time.Second)
	// Following the backlink joins the first table again under its own alias.
	run(t, ctx, clickShown(`.toggle-btn[aria-label="♦ example_party"]`), chromedp.Evaluate(`[...document.querySelectorAll('#tvw [aria-label="example_party.id"]')].filter(n => n.offsetParent)[1].click()`, nil))
	eventually(t, ctx, "backlink join", sql+`.includes("LEFT OUTER JOIN example_party AS example_party_2 ON example_case.id = example_party_2.case_id") && document.querySelectorAll(".query th").length===3`, 4*time.Second)
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('#tvw [aria-label="example_party.id"]')].filter(n => n.offsetParent)[1].click()`, nil))
	eventually(t, ctx, "unused join removed", sql+`==="`+joined+`;"`, 4*time.Second)
	axeScan(t, ctx, "schema tree", "body")
	// A joined table picked in Criteria must exist, so its join turns inner.
	// Every step works from the keyboard.
	run(t, ctx, chromedp.Focus(`#where [data-control="criteria+"]`, q), chromedp.KeyEvent(kb.Enter), chromedp.Focus(`#where [data-control=c2r0]`, q),
		chromedp.KeyEvent(kb.Enter), chromedp.WaitVisible("body > .criteria-combo input", q), chromedp.KeyEvent("example_case"), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "exists makes an inner join", sql+`.includes("INNER JOIN example_case ON") && document.activeElement.dataset.control==="c2r0"`, 2*time.Second)
	axeScan(t, ctx, "criteria", "body")
	run(t, ctx, chromedp.Focus(`#where [data-control=remove0]`, q), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "outer join restored", sql+`==="`+joined+`;"`, 2*time.Second)
	// The tree is one Tab stop with arrow keys.
	run(t, ctx, chromedp.Evaluate(`shown('input[aria-label="example_party.id"]')[0].focus()`, nil), chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.ArrowLeft))
	eventually(t, ctx, "tree keyboard", `document.activeElement.getAttribute("aria-label")==="example_party.case_id" && document.querySelectorAll('#tvw [tabindex="0"]').length===1 && document.querySelector("#tvw .toggle-btn").getAttribute("aria-expanded")==="false"`, time.Second)
	run(t, ctx, chromedp.SendKeys("#treeSearch", "capt", q), chromedp.WaitVisible("#treeSearchResults button", q))
	eventually(t, ctx, "search shows the path", `document.querySelector("#treeSearchResults button").innerText.replace(/\s+/g," ").includes("caption")`, time.Second)
	axeScan(t, ctx, "schema search", "body")
	run(t, ctx, chromedp.Click("#treeSearchResults button", q))
	eventually(t, ctx, "search reveals the column", `document.activeElement.dataset.object==="example_case.caption" && document.querySelector("#treeSearchResults").hidden`, time.Second)
	eventually(t, ctx, "changes to publish", `document.querySelector("#save").textContent==="Review & Publish" && !document.querySelector("#save").disabled && !document.querySelector("#saved-design,#build")`, time.Second)
	run(t, ctx, chromedp.Click("#save", q))
	eventually(t, ctx, "published", `document.querySelector("#save").textContent==="Save" && document.querySelector("#save").disabled && document.querySelector("#panel-definition").textContent.includes("Revision 1")`, 5*time.Second)
	// A reopened definition keeps its joined columns when another box is ticked.
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible(".tree-table-header.active", q))
	eventually(t, ctx, "nothing to publish yet", `document.querySelector("#save").textContent==="Save" && document.querySelector("#save").disabled && catalog.schema.attributes.length===1`, time.Second)
	run(t, ctx, clickShown(`input[aria-label="example_party.id"]`))
	eventually(t, ctx, "reopened definition", `document.querySelector("#save").textContent==="Review & Publish" && `+sql+`.startsWith("SELECT example_party.case_id, example_case.caption AS example_case_caption, example_party.id FROM") && document.querySelectorAll("#tvw input:checked").length>=2`, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`window.confirm = () => true`, nil), chromedp.SetValue("#extract-source", "caseFlow", q), chromedp.Click("#tab-sql", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "integration query", `document.querySelector("#sqlstmt").value.includes("FROM court_case") && !document.querySelector("#mode")`, 3*time.Second)
	axeScan(t, ctx, "integration query", "body")
	run(t, ctx, chromedp.Navigate(base+"/data/#new-integration"), chromedp.WaitVisible("#new-source", q), chromedp.SetValue("#new-source", "caseFlow", q), chromedp.SetValue("#new-service", "efiling", q),
		chromedp.Click("#tab-sql", q), chromedp.Click("#build", q), chromedp.SetValue("#name", "Monthly extract", q), chromedp.SetValue("#sqlstmt", "SELECT filed FROM caseFlow ORDER BY month ASC LIMIT 2", q), chromedp.Click("#save", q))
	eventually(t, ctx, "integration results", `document.querySelector("h1")?.textContent==="Monthly extract" && document.querySelectorAll("tbody tr").length===2 && !document.querySelector("[data-mode=dashboard]")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#download", q))
	eventually(t, ctx, "integration csv", `document.querySelector('[role=status]').textContent.includes("Downloaded 2")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#query", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "reopen integration SQL", `document.querySelector("#sqlstmt").value.includes("ORDER BY month ASC")`, 3*time.Second)
	run(t, ctx, chromedp.SetValue("#sqlstmt", "SELECT filed FROM caseFlow LIMIT 1", q), chromedp.Click("#save", q))
	eventually(t, ctx, "edited extract", `document.querySelector("#edit") && document.querySelectorAll("tbody tr").length===1`, 5*time.Second)
	run(t, ctx, chromedp.Click(`main > a:first-child`, q), chromedp.WaitVisible("#search", q))
	run(t, ctx, chromedp.Click(`a[href^="#outgoing/"][href*="-"]:not([href$=history]):not([href$=storage]):not([href$=vehicles]):not([href$=finder])`, q), chromedp.Click("#page-definition", q), chromedp.WaitReady("#sqlstmt", q))
	eventually(t, ctx, "saved tile opens editor with bound source", `document.querySelector("#save").textContent==="Save" && document.querySelector("#extract-source").value==="caseFlow" && document.querySelector("#extract-source").disabled && document.querySelector("#name").value==="Monthly extract" && document.querySelector("#build").textContent==="Configure"`, time.Second)
	run(t, ctx, chromedp.SendKeys("#treeSearch", "filed", q))
	eventually(t, ctx, "find fields", `document.querySelectorAll("#treeSearchResults button").length===1`, time.Second)
	run(t, ctx, chromedp.Click("main > p a", q), chromedp.WaitVisible("#download", q), chromedp.Click(`main > a:first-child`, q), chromedp.WaitVisible("#search", q))
	run(t, ctx, chromedp.SendKeys("#search", "clickhouse", q))
	eventually(t, ctx, "warehouse reports", `document.querySelectorAll(".warehouse .tile").length===5`, 3*time.Second)
	run(t, ctx, chromedp.Focus(`a[href="#caseFlow"]`, q), chromedp.KeyEvent("\r"), chromedp.WaitVisible(".metric svg", q))
	axeScan(t, ctx, "data dashboard", "body")
	run(t, ctx, chromedp.Focus("[data-mode=listing]", q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("tbody td", q),
		chromedp.Focus("#clone", q), chromedp.KeyEvent("\r"), chromedp.Click("#tab-sql", q), chromedp.Click("#build", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "chart titles", `document.querySelector('input[name=charts]').parentElement.textContent==="Filings and dispositions by practice"`, 3*time.Second)
	axeScan(t, ctx, "clone report", "body")
	run(t, ctx, chromedp.SetValue("#sqlstmt", "SELECT month, COUNT(filed) AS result FROM caseFlow WHERE month LIKE '%' GROUP BY month", q), chromedp.Click("#tab-grouping", q), chromedp.Click("#tab-data", q))
	eventually(t, ctx, "filter and group preview", `document.querySelector(".query th:last-child")?.textContent==="result" && document.querySelector("#sqlstmt").value.includes("WHERE month")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#tab-sql", q), chromedp.SetValue("#sqlstmt", "SELECT * FROM caseFlow; SELECT 2", q), chromedp.Click("#tab-data", q))
	eventually(t, ctx, "reject multiple statements", `document.querySelector(".query [aria-live]").textContent.includes("Check the SELECT")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#tab-sql", q), chromedp.SetValue("#sqlstmt", "SELECT month, practice, filed, disposed, net FROM caseFlow LIMIT 2", q),
		chromedp.Click("#tab-data", q), chromedp.Click(".query th button", q), chromedp.Click(".settings summary", q), chromedp.Click("#add-link", q))
	run(t, ctx, chromedp.SendKeys("#name", "Monthly series", q),
		chromedp.Click("input[name=charts]", q),
		chromedp.SetValue("#role-examiner", "view", q), chromedp.Focus("#save", q), chromedp.KeyEvent("\r"))
	eventually(t, ctx, "saved listing", `document.querySelector("h1")?.textContent==="Monthly series" && document.querySelectorAll("th").length===5 && document.querySelectorAll("tbody tr").length===2`, 5*time.Second)
	axeScan(t, ctx, "saved listing", "body")
	run(t, ctx, chromedp.Click("#download", q))
	eventually(t, ctx, "download", `document.querySelector('[role=status]').textContent.includes("Downloaded 2")`, 4*time.Second)
	run(t, ctx, chromedp.Click("#edit", q), chromedp.WaitVisible("#sqlstmt", q))
	eventually(t, ctx, "SQL and backlinks", sql+`.includes("ASC LIMIT 2") && document.querySelector(".settings li") !== null`, 3*time.Second)
	run(t, ctx, chromedp.Click("#build", q), chromedp.SetValue("#name", "Monthly counts", q), chromedp.SetValue("#mode", "dashboard", q), chromedp.Click("#save", q))
	eventually(t, ctx, "edited copy", `document.querySelector("h1")?.textContent==="Monthly counts" && document.querySelectorAll(".charts section").length===1`, 5*time.Second)
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible("#search", q))
	eventually(t, ctx, "saved reports", `document.querySelectorAll(".tile").length===35`, 5*time.Second)
	run(t, ctx, chromedp.Focus("#new-integration", q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("#new-service", q), chromedp.SetValue("#new-source", "caseFlow", q), chromedp.SetValue("#sqlstmt", "SELECT month, filed FROM caseFlow", q), chromedp.Click("#build", q), chromedp.WaitVisible("#schedule", q))
	run(t, ctx, chromedp.SendKeys("#name", "Scheduled integration", q), chromedp.SetValue("#schedule-method", "binder", q), chromedp.WaitVisible("#schedule-ordinal", q))
	axeScan(t, ctx, "monthly schedule", "body")
	run(t, ctx, chromedp.Click("#save", q))
	eventually(t, ctx, "scheduled integration", `document.querySelector("h1")?.textContent==="Scheduled integration" && document.querySelector("main").textContent.includes("Next run")`, 6*time.Second)
	run(t, ctx, chromedp.Click("#edit", q), chromedp.Click("#build", q), chromedp.WaitVisible("#schedule-ordinal", q))
	eventually(t, ctx, "second Monday", `document.querySelector("#schedule-ordinal").value==="2" && document.querySelector("#schedule-weekday").value==="1"`, 3*time.Second)
	run(t, ctx, chromedp.Navigate(base+"/data/#new-report"), chromedp.WaitVisible("#new-source", q), chromedp.SetValue("#new-source", "caseFlow", q), chromedp.SetValue("#sqlstmt", "SELECT month, filed FROM caseFlow", q), chromedp.Click("#build", q), chromedp.WaitVisible("#schedule", q), chromedp.SendKeys("#name", "Admin report", q),
		chromedp.SetValue("#schedule-method", "binder", q), chromedp.SetValue("#schedule-frequency", "now", q),
		chromedp.SetValue("#role-clerk", "view", q), chromedp.Click("#save", q))
	eventually(t, ctx, "admin report", `document.querySelector("h1")?.textContent==="Admin report" && !!document.querySelector("#edit")`, 5*time.Second)
	var link string
	run(t, ctx, chromedp.Location(&link))
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	scheduler := dataarea.Scheduler{Pool: db.Pool, Staff: devStaff{}, Zone: zone}
	if err := scheduler.Tick(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible("#search", q))
	eventually(t, ctx, "delivered link", `document.querySelector("section h2")?.textContent==="Delivered links" && document.querySelector(".tile strong")?.textContent==="Admin report"`, 3*time.Second)
	run(t, ctx, chromedp.SendKeys("#search", "Monthly counts", q))
	run(t, ctx, chromedp.Click(".tile", q), chromedp.WaitVisible("#clone", q))
	run(t, ctx, chromedp.Click("#language", q))
	eventually(t, ctx, "Spanish labels", `document.querySelector("#clone")?.textContent==="Clonar" && document.querySelector(".figures")?.textContent.includes("Resueltos")`, 5*time.Second)
	run(t, ctx, chromedp.Click("main > a:first-child", q), chromedp.WaitVisible("#search", q))
	eventually(t, ctx, "Spanish integration", `document.querySelector('a[href="#incoming/efiling"] strong')?.textContent==="Presentación electrónica"`, 3*time.Second)
	eventually(t, ctx, "Spanish area links", `document.querySelector("#area-data").textContent==="Datos" && document.querySelector("#area-data").search==="?lang=es"`, time.Second)
	// A delivered link opens at once, and a clerk's workspace stays theirs.
	run(t, ctx, chromedp.Navigate(link), chromedp.WaitVisible("#edit", q))
	eventually(t, ctx, "delivered link opens", `document.querySelector("h1")?.textContent==="Admin report"`, 6*time.Second)
}

// Typed SQL and the editor stay in step, a related table is checked as a
// whole, and functions, CASE, subqueries, temporary tables and set
// operations are built in the tree and run over the rows the API gives.
func TestDataEditorTools(t *testing.T) {
	base, _, ctx := dataSite(t)
	q := chromedp.ByQuery
	sql := `document.querySelector("#sqlstmt").value.replace(/\s+/g," ")`
	cells := `[...document.querySelectorAll(".query tbody tr")].map(r => [...r.cells].map(c => c.textContent).join()).join("|")`
	check := func(label string) chromedp.Action {
		return clickShown(`#selection-area input[aria-label="` + label + `"]`)
	}
	box := func(label string) string {
		return `shown('#selection-area input[aria-label="` + label + `"]')[0]`
	}
	typed := func(text string) chromedp.Action {
		return chromedp.Evaluate(`(() => { const s = document.querySelector("#sqlstmt"); s.value = `+strconv.Quote(text)+`; s.dispatchEvent(new Event("input")); })()`, nil)
	}
	property := func(name, value string) chromedp.Action {
		return chromedp.SendKeys(`#propbox input[aria-label="`+name+`"]`, value, q)
	}
	area := func(name string) chromedp.Action {
		return chromedp.Tasks{chromedp.Focus("#add-area", q), chromedp.KeyEvent(kb.Enter), chromedp.Evaluate(`[...document.querySelectorAll(".add-menu button")].find(n => n.textContent===`+strconv.Quote(name)+`).focus()`, nil), chromedp.KeyEvent(kb.Enter)}
	}
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible("#search", q),
		chromedp.Click(`a[href="#outgoing/efiling"]`, q), chromedp.Click("#page-definition", q), chromedp.WaitVisible("#tvw", q), chromedp.Evaluate(`window.confirm = () => true`, nil))

	// Rows, and a backlink checked as a whole table.
	run(t, ctx, check("example_case.caption"))
	eventually(t, ctx, "table rows", cells+`==="Example Estate|Example Guardianship" && document.querySelector(".query [aria-live]").textContent.includes("Confidential and sealed cases are left out")`, 5*time.Second)
	run(t, ctx, check("♦ example_party"))
	eventually(t, ctx, "backlink joined with every column", sql+`==="SELECT example_case.caption, example_party.id AS example_party_id, example_party.case_id AS example_party_case_id FROM example_case LEFT OUTER JOIN example_party ON example_case.id = example_party.case_id;" && `+cells+`==="Example Estate,p1,c1|Example Estate,p2,c1|Example Guardianship,p3,c2"`, 5*time.Second)
	run(t, ctx, clickShown(`.toggle-btn[aria-label="♦ example_party"]`), check("example_party.id"))
	eventually(t, ctx, "part of a table", box("♦ example_party")+`.indeterminate && !`+box("example_party.id")+`.checked && `+box("example_party.case_id")+`.checked`, 2*time.Second)
	axeScan(t, ctx, "partly checked backlink", "body")
	run(t, ctx, check("♦ example_party"), check("♦ example_party"))
	eventually(t, ctx, "backlink cleared", sql+`==="SELECT caption FROM example_case;" && !`+box("♦ example_party")+`.indeterminate`, 2*time.Second)

	// Typed SQL reaches the source, the tree, its nodes, the criteria, the
	// grouping and the sort, and a tick then changes only its own column.
	run(t, ctx, typed("select p.id, count(*) n, case when p.id = 'p1' then 'first' else 'later' end as seat, (select count(*) from example_case) as cases, c.caption from example_party p left join example_case c on p.case_id = c.id where c.caption like 'Example%' and (p.id = 'p1' or p.id <> 'p9') group by p.id having count(*) >= 1 order by n desc, p.id limit 9 -- fictional"))
	eventually(t, ctx, "typed query runs", cells+`==="p1,1,first,2,Example Estate|p2,1,later,2,Example Estate|p3,1,later,2,Example Guardianship"`, 5*time.Second)
	eventually(t, ctx, "typed query in the editor", `document.querySelector("#extract-source").value==="example_party" && `+box("example_party.id")+`.checked && `+box("n")+`.checked && `+box("seat")+`.checked && `+box("cases")+`.checked && document.querySelector("#tvw").textContent.includes("p.id = 'p1'first") && [...document.querySelectorAll("#where text")].map(n => n.textContent).join("|").includes("c.caption|LIKE|Example%") && document.querySelector("#orderby").textContent.includes("nDESC") && document.querySelector("#orderby").textContent.includes("p.idASC") && document.querySelector("#grouping input").value==="p.id"`, 2*time.Second)
	axeScan(t, ctx, "typed query", "body")
	run(t, ctx, check("example_party.case_id"))
	eventually(t, ctx, "tick keeps typed SQL", sql+`==="SELECT p.id, count(*) AS n, case when p.id = 'p1' then 'first' else 'later' end AS seat, (select count(*) from example_case) AS cases, c.caption, p.case_id FROM example_party AS p LEFT OUTER JOIN example_case AS c ON p.case_id = c.id WHERE c.caption like 'Example%' and (p.id = 'p1' or p.id <> 'p9') GROUP BY p.id HAVING count(*) >= 1 ORDER BY n desc, p.id LIMIT 9;"`, 2*time.Second)
	// A condition the grid has no cells for survives an edit beside it.
	run(t, ctx, typed("SELECT id FROM example_party WHERE EXISTS (SELECT 1 FROM example_case) AND id = 'p1'"), chromedp.Focus(`#where [data-control=remove1]`, q), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "unusual condition kept", sql+`==="SELECT id FROM example_party WHERE EXISTS (SELECT 1 FROM example_case);"`, 2*time.Second)
	// While SQL is incomplete a tick changes nothing.
	run(t, ctx, typed("SELECT id FROM example_party WHERE"), check("example_party.case_id"))
	eventually(t, ctx, "incomplete SQL", sql+`==="SELECT id FROM example_party WHERE" && document.querySelector(".query [aria-live]").textContent.includes("Check the SELECT")`, 2*time.Second)

	// Function, CASE and subquery columns.
	run(t, ctx, typed("SELECT id FROM example_party"), chromedp.Click("#create-function", q), property("Expression", "UPPER(id)"), check("Expression1"),
		chromedp.Click("#create-case", q), chromedp.Click(`#tvw [data-object$=".when0"]`, q), property("Expression", "id = 'p1'"), property("Label", "'one'"),
		chromedp.Click("#create-case", q), property("Expression", "id = 'p2'"), property("Label", "'two'"),
		chromedp.Click(`#tvw [data-object$=".else"]`, q), property("Label", "'other'"), check("Case1"))
	eventually(t, ctx, "case branches without keywords", `[...document.querySelectorAll('#tvw [data-object*=".when"], #tvw [data-object$=".else"]')].map(n => [...n.children].map(c => c.textContent).join("|")).join(" / ")==="id = 'p1'|one / id = 'p2'|two / other" && ![...document.querySelectorAll("#tvw .tree-item, #propbox")].some(n => /\b(WHEN|THEN|ELSE)\b/i.test(n.textContent))`, 2*time.Second)
	eventually(t, ctx, "function and case", sql+`==="SELECT id, UPPER(id) AS Expression1, CASE WHEN id = 'p1' THEN 'one' WHEN id = 'p2' THEN 'two' ELSE 'other' END AS Case1 FROM example_party;" && `+cells+`==="p1,P1,one|p2,P2,two|p3,P3,other"`, 5*time.Second)
	run(t, ctx, chromedp.Click("#create-subquery", q), chromedp.WaitVisible("#close-query", q), check("example_case.caption"))
	eventually(t, ctx, "subquery on its own", sql+`==="SELECT caption FROM example_case;" && document.querySelector("#extract-source").value==="example_party"`, 2*time.Second)
	axeScan(t, ctx, "subquery", "body")
	run(t, ctx, chromedp.Click("#close-query", q), check("Case1"), check("Expression1"))
	eventually(t, ctx, "subquery column", sql+`==="SELECT id, (SELECT caption FROM example_case) AS Subquery FROM example_party;" && `+cells+`==="p1,Example Estate|p2,Example Estate|p3,Example Estate"`, 5*time.Second)

	// Set operations and temporary tables.
	run(t, ctx, typed("SELECT id FROM example_party ORDER BY id DESC"), area("Union"), chromedp.Evaluate(`document.querySelector('.panel-tree [aria-label="example_case.id"]').click()`, nil))
	eventually(t, ctx, "union", sql+`==="SELECT id FROM example_party UNION SELECT id FROM example_case ORDER BY id DESC;" && `+cells+`==="p3|p2|p1|c2|c1"`, 5*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.panel-tree [aria-label="example_case.caption"]').click()`, nil))
	eventually(t, ctx, "uneven union", `document.querySelector(".query [aria-live]").textContent.includes("same number of columns")`, 2*time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('.panel-tree [aria-label="example_case.caption"]').click()`, nil), area("Temp Table"))
	eventually(t, ctx, "temporary table", sql+`==="SELECT id INTO TempTable FROM example_party UNION SELECT id FROM example_case; SELECT id FROM TempTable ORDER BY id DESC;" && `+cells+`==="p3|p2|p1|c2|c1"`, 5*time.Second)
	axeScan(t, ctx, "panels", "body")
	run(t, ctx, chromedp.Click(`#query-panels [data-object="=2"]`, q), chromedp.SetValue(`#propbox select[aria-label=Mode]`, "Temp Table (With)", q), chromedp.SetValue(`#propbox input[aria-label=Name]`, "ids", q))
	eventually(t, ctx, "common table expression", sql+`==="WITH ids AS ( SELECT id FROM example_party UNION SELECT id FROM example_case ) SELECT id FROM ids ORDER BY id DESC;" && `+cells+`==="p3|p2|p1|c2|c1"`, 5*time.Second)
	// It is saved and reopened with the same panels.
	run(t, ctx, chromedp.Click("#save", q))
	eventually(t, ctx, "published", `document.querySelector("#panel-definition").textContent.includes("Revision 1")`, 5*time.Second)
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible("#query-panels", q))
	eventually(t, ctx, "reopened panels", `[...document.querySelectorAll("#query-panels section")].map(n => n.getAttribute("aria-label")).join()==="UNION,TEMP TABLE (WITH)" && document.querySelector("#query-panels .panel-columns input").checked`, 4*time.Second)
	run(t, ctx, chromedp.Focus(`#query-panels section:first-child [aria-label^="Remove"]`, q), chromedp.KeyEvent(kb.Enter))
	eventually(t, ctx, "panel removed", sql+`==="WITH ids AS ( SELECT id FROM example_party ) SELECT id FROM ids ORDER BY id DESC;"`, 2*time.Second)

	// The worker runs one query over the rows, and nothing else.
	run(t, ctx, chromedp.Click("#tab-data", q))
	for _, text := range []string{"DELETE FROM example_party", "SELECT id FROM example_party; DELETE FROM example_party", "SELECT id FROM example_party; SELECT 2", "WITH x AS (SELECT 1) DELETE FROM example_party"} {
		run(t, ctx, typed(text))
		eventually(t, ctx, text, `document.querySelector(".query [aria-live]").textContent.includes("Check the SELECT")`, 5*time.Second)
	}
	run(t, ctx, typed("SELECT amount FROM example_fee"))
	eventually(t, ctx, "role without rows", `document.querySelector(".query [aria-live]").textContent.includes("Your role does not include rows of example_fee")`, 5*time.Second)
}

// Edits in the criteria grid change only the condition they touch.
func TestCriteriaKeepTheQuery(t *testing.T) {
	base, _, ctx := dataSite(t)
	q := chromedp.ByQuery
	typed := func(where string) chromedp.Action {
		text := "SELECT id FROM example_party " + where
		return chromedp.Evaluate(`(() => { const s = document.querySelector("#sqlstmt"); s.value = `+strconv.Quote(text)+`; s.dispatchEvent(new Event("input")); })()`, nil)
	}
	cell := func(id string) chromedp.Action {
		return chromedp.Tasks{chromedp.WaitVisible(`#where [data-control="`+id+`"]`, q), chromedp.Focus(`#where [data-control="`+id+`"]`, q), chromedp.KeyEvent(kb.Enter)}
	}
	leave := chromedp.Tasks{chromedp.WaitVisible("body > .criteria-combo input", q), chromedp.KeyEvent(kb.Enter)}
	want := func(name, where string) {
		t.Helper()
		eventually(t, ctx, name, `document.querySelector("#sqlstmt").value.replace(/\s+/g," ").replace(/;$/,"")===`+strconv.Quote("SELECT id FROM example_party "+where), 3*time.Second)
	}
	run(t, ctx, chromedp.Navigate(base+"/data/#outgoing/efiling/definition"), chromedp.WaitVisible("#tvw", q))

	run(t, ctx, typed("WHERE (id = 'p1' OR id = 'p2') AND case_id = 'c1' AND id <> 'p9'"), cell("remove3"))
	want("the OR group survives a removal", "WHERE ((id = 'p1' OR id = 'p2') AND case_id = 'c1')")
	run(t, ctx, cell("remove0"))
	want("a group of one joins its parent", "WHERE (id = 'p2' AND case_id = 'c1')")
	run(t, ctx, typed("WHERE NOT (id = 'p1' OR id = 'p2' OR id = 'p3')"), cell("remove2"))
	want("NOT survives a removal", "WHERE NOT (id = 'p1' OR id = 'p2')")
	run(t, ctx, cell("remove1"))
	want("NOT passes to the last condition", "WHERE NOT (id = 'p1')")

	run(t, ctx, typed("WHERE id = 'p1' OR id = 'p2'"), cell("criteria+"), cell("c2r2"), leave)
	want("a blank row leaves OR", "WHERE id = 'p1' OR id = 'p2'")
	run(t, ctx, cell("criteria+"), cell("c2r2"), chromedp.WaitVisible("body > .criteria-combo input", q), chromedp.KeyEvent("case_id"), chromedp.KeyEvent(kb.Enter))
	want("a row without a value filters nothing", "WHERE id = 'p1' OR id = 'p2'")
	run(t, ctx, cell("c0r2"), chromedp.WaitVisible("body > .criteria-combo input", q), chromedp.KeyEvent("c1"), chromedp.KeyEvent(kb.Enter))
	want("a filled row joins with OR", "WHERE (id = 'p1' OR id = 'p2' OR case_id = 'c1')")
	run(t, ctx, typed("WHERE (id = 'p1' OR id = 'p2') AND case_id = 'c1'"), cell("criteria+"), cell("c2r3"), leave)
	want("a blank row leaves the groups", "WHERE (id = 'p1' OR id = 'p2') AND case_id = 'c1'")

	run(t, ctx, typed("WHERE id > case_id"), cell("c2r0"), leave)
	want("a whole condition stays whole", "WHERE id > case_id")

	run(t, ctx, typed("WHERE id = 'p1' AND case_id = 'c1' ORDER BY id DESC NULLS LAST, case_id nulls first"), cell("remove1"))
	want("NULLS order kept", "WHERE id = 'p1' ORDER BY id DESC NULLS LAST, case_id ASC NULLS FIRST")
	eventually(t, ctx, "the query runs", `document.querySelectorAll(".query tbody tr").length===1`, 4*time.Second)
}

// A query over a report that sent only part of its rows says so in the
// preview, on the saved report and after a download.
func TestPartialReportQueries(t *testing.T) {
	base, _, ctx := dataSite(t)
	q := chromedp.ByQuery
	run(t, ctx, chromedp.Navigate(base+"/data/#new-report"), chromedp.WaitVisible("#new-source", q), chromedp.Evaluate(`(() => {
		window.whole = window.request;
		window.request = async (...args) => { const data = await whole(...args); if (args[0].startsWith("reports/")) data.total = 14000; return data; };
	})()`, nil), chromedp.SetValue("#new-source", "caseFlow", q), chromedp.SetValue("#sqlstmt", "SELECT month FROM caseFlow", q))
	const note = `rows. Counts and totals are incomplete.`
	eventually(t, ctx, "preview", `/first \d+ of 14,000 `+note+`/.test(document.querySelector(".query [aria-live]").textContent)`, 5*time.Second)
	run(t, ctx, chromedp.Click("#build", q), chromedp.SendKeys("#name", "Partial", q), chromedp.SetValue("#mode", "listing", q), chromedp.SetValue("#sqlstmt", "SELECT count(*) AS n FROM caseFlow", q), chromedp.Click("#save", q), chromedp.WaitVisible("#download", q))
	eventually(t, ctx, "saved report", `document.querySelector("main").textContent.includes("of 14,000 `+note+`")`, 5*time.Second)
	run(t, ctx, chromedp.Click("#download", q))
	eventually(t, ctx, "download", `document.querySelector("main > [role=status], main [role=status]").textContent.includes("of 14,000 `+note+`")`, 5*time.Second)
	run(t, ctx, chromedp.Reload(), chromedp.WaitVisible("#download", q))
	eventually(t, ctx, "complete rows need no note", `!document.querySelector("main").textContent.includes("incomplete")`, 3*time.Second)
}
