package e2e

import (
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"

	"openxcms/internal/dataarea"
	"openxcms/internal/store"
)

// Over the real schema, each report starts from a full query that gives the
// report's own rows, takes columns of other tables, and finds similar ones.
func TestReportQueries(t *testing.T) {
	replicaURL := os.Getenv("OPENXCMS_REPLICA_URL")
	if replicaURL == "" {
		t.Skip("set OPENXCMS_REPLICA_URL to run the report queries (scripts/dev-db.sh env)")
	}
	base, db, ctx := dataSite(t)
	replica, err := store.OpenReplica(t.Context(), replicaURL, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Pool.Close()
	if _, err := dataarea.SyncSchema(t.Context(), replica, db); err != nil {
		t.Fatal(err)
	}
	q := chromedp.ByQuery
	run(t, ctx, emulation.SetFocusEmulationEnabled(true), chromedp.Navigate(base+"/data/"), chromedp.WaitVisible("#search", q))
	// A month in which nothing happened has a row only in the report, and
	// generated cases have no transitions there, so no closing dates.
	run(t, ctx, chromedp.Evaluate(`void (async () => {
    window.wrong = [];
    const specs = Object.values(catalog.reports).filter(s => catalog.queries[s.id]);
    const plain = v => v == null ? "" : typeof v === "number" ? String(Math.round(v*1e6)/1e6) : /T\d\d:/.test(v) ? new Date(v).toISOString() : String(v);
    const check = async spec => {
      try {
        const query = catalog.queries[spec.id], signal = navigation.signal;
        const parsed = statement.parse(query), {tables} = schemaModel(catalog.schema);
        if (!tables.has(parsed?.core?.from?.table)) throw Error("no source table");
        if (!/JOIN/.test(query)) throw Error("reads one table");
        const [source,result] = await Promise.all([request("reports/"+spec.id+"?rows=all",null,signal),runQuery(spec,query,tableReader(spec,signal),signal)]);
        if (result.names.join() !== spec.listing.columns.map(fieldName).join()) throw Error("columns "+result.names);
        const skip = {nodsCases:["closedDate"],cspCaseload:["statusDate"]}[spec.id] || [];
        const line = values => JSON.stringify(values.filter((_,i) => !skip.includes(result.names[i])).map(plain));
        const mine = result.values.map(line).sort();
        const theirs = source.rows.filter(r => spec.id !== "clearance" || r.filed+r.disposed).map(r => line(result.names.map(n => r[n]))).sort();
        if (mine.join() !== theirs.join()) throw Error(mine.length+" rows, not "+theirs.length+", or others: "+mine.find(m => !theirs.includes(m)));
      } catch (e) { wrong.push(spec.id+": "+e.message); }
    };
    for (let i = 0; i < specs.length; i += 3) await Promise.all(specs.slice(i,i+3).map(check));
    window.checkedQueries = specs.length;
  })()`, nil))
	eventually(t, ctx, "every query run", `window.checkedQueries===17`, 60*time.Second)
	var wrong []string
	run(t, ctx, chromedp.Evaluate(`window.wrong`, &wrong))
	for _, w := range wrong {
		t.Error(w)
	}

	// Any column of the database can be added to a report's query.
	sql := `document.querySelector("#sqlstmt").value.replace(/\s+/g," ")`
	run(t, ctx, chromedp.Navigate(base+"/data/#new-report"), chromedp.WaitVisible("#new-source", q), chromedp.SetValue("#new-source", "caseload", q))
	eventually(t, ctx, "report opens on its tables", `document.querySelector(".tree-table-header.active")?.textContent==="court_case" && document.querySelectorAll("#tvw .tree-table-header").length>60 && document.querySelectorAll(".query th").length===6`, 10*time.Second)
	run(t, ctx, clickShown(`input[aria-label="court_case.revision"]`), clickShown(`.toggle-btn[aria-label="court_case.court_id → court"]`), clickShown(`input[aria-label="court.name"]`))
	eventually(t, ctx, "columns added", sql+`.includes("court_case.revision") && `+sql+`.includes("LEFT OUTER JOIN court ON court_case.court_id = court.court_id") && document.querySelectorAll(".query th").length===8 && document.querySelectorAll(".query tbody tr").length===100`, 10*time.Second)

	// The list of similar reports is filled when it is opened.
	eventually(t, ctx, "similar reports wait", `document.querySelector("#similar").options.length===1 && document.querySelector("#similar").selectedOptions[0].textContent==="Similar Reports"`, time.Second)
	run(t, ctx, chromedp.Focus("#similar", q))
	eventually(t, ctx, "best match first", `/ · \d+%$/.test(document.querySelector("#similar").options[1].textContent) && document.querySelector("#similar").options[1].value==="pendingAge" && document.querySelector("#similar").options.length===9`, 2*time.Second)
	run(t, ctx, chromedp.SetValue("#similar", "pendingAge", q))
	eventually(t, ctx, "open a match", `document.querySelector(".similar a").getAttribute("href")==="#pendingAge" && !document.querySelector(".similar a").hidden`, time.Second)
	axeScan(t, ctx, "report query", "body")

	// A changed property of the model is kept in the configuration database.
	run(t, ctx, chromedp.SetValue("#selectedObject", "court.name", q), chromedp.SetValue("#propbox input[aria-label=Description]", "The court's full name", q))
	var kept string
	for deadline := time.Now().Add(3 * time.Second); kept == "" && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		_ = db.Pool.QueryRow(t.Context(), `SELECT value FROM editor_attribute WHERE object_key='court.name' AND attribute='Description'`).Scan(&kept)
	}
	if kept != "The court's full name" {
		t.Errorf("the configuration database holds %q", kept)
	}

	// Protective orders are in no table: their listing links to the case.
	run(t, ctx, chromedp.Evaluate(`window.confirm = () => true`, nil), chromedp.SetValue("#new-source", "protectiveOrders", q))
	eventually(t, ctx, "listing linked to its case", `document.querySelector(".tree-table-header.active")?.textContent==="protectiveOrders" && document.querySelectorAll(".query th").length===6`, 10*time.Second)
	run(t, ctx, clickShown(`.toggle-btn[aria-label="protectiveOrders.caseId → court_case"]`), clickShown(`input[aria-label="court_case.state"]`))
	eventually(t, ctx, "case column on a listing", `document.querySelectorAll(".query th").length===7 && document.querySelector(".query tbody td:last-child").textContent!==""`, 10*time.Second)

	// Integrations compare with integrations.
	run(t, ctx, chromedp.Navigate(base+"/data/#new-integration"), chromedp.WaitVisible("#new-service", q), chromedp.SetValue("#new-source", "criminal_count", q), chromedp.Focus("#similar", q))
	eventually(t, ctx, "similar integrations", `document.querySelector("#similar").options[0].textContent==="Similar Integrations"`, 2*time.Second)
}
