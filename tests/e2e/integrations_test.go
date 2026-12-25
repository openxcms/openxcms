package e2e

import (
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/dataarea"
)

// The five tabs of outgoing and incoming integrations: what each shows,
// what it publishes, by keyboard, in Spanish, with an axe scan of each.
func TestIntegrationTabs(t *testing.T) {
	base, db, ctx := dataSite(t)
	if err := dataarea.Demo(t.Context(), db.Pool, time.UTC, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Whether a simulated run fails on every attempt depends on the date, so
	// make one of the latest runs fail for the charts.
	if tag, err := db.Pool.Exec(t.Context(), `UPDATE integration_run SET succeeded = false, records = 0, problem = 'unreachable'
		WHERE integration_id = 'jail' AND direction = 'outgoing' AND succeeded AND due = (SELECT due FROM integration_run
			WHERE integration_id = 'jail' AND direction = 'outgoing' AND succeeded ORDER BY due DESC OFFSET 5 LIMIT 1)`); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("make a run fail: %v %v", tag, err)
	}
	q := chromedp.ByQuery
	set := func(name, value string) chromedp.Action {
		return chromedp.Evaluate(`(() => { const n = document.querySelector("#field-`+name+`"); n.value = "`+value+`"; n.dispatchEvent(new Event("input",{bubbles:true})); n.dispatchEvent(new Event("change",{bubbles:true})); })()`, nil)
	}
	const panel = `document.querySelector("[role=tabpanel]:not([hidden])")`
	const save = panel + `.querySelector("[type=submit]")`
	shownFields := panel + `.innerText.replace(/\s+/g," ")`
	submit := chromedp.Evaluate(save+`.click()`, nil)

	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible("#search", q))
	eventually(t, ctx, "two groups", `[...document.querySelectorAll("section h2")].slice(0,2).map(n => n.textContent).join()==="Outgoing Integrations,Incoming Integrations"`, 3*time.Second)
	run(t, ctx, chromedp.Focus(`a[href="#outgoing/jail"]`, q), chromedp.KeyEvent("\r"), chromedp.WaitVisible("#panel-dashboard .run-chart svg", q))
	eventually(t, ctx, "tabs", `[...document.querySelectorAll("[role=tab]")].map(n => n.textContent).join()==="Dashboard,Definition,Target,Schedule,Analytics" && document.querySelector("h1").textContent==="Jail management"`, time.Second)
	eventually(t, ctx, "dashboard", `["Bookings in, release orders","Riverbend County Jail","by sFTP to sftp.jail","Runs every hour, 45 minutes","waits of 2 min, 4 min, 8 min, and 16 min","Next run","Success rate","Simulated for development"].every(s => `+panel+`.textContent.includes(s))`, time.Second)
	axeScan(t, ctx, "integration dashboard", "body")

	// Arrow keys move along the tabs, and End goes to the last.
	run(t, ctx, chromedp.Focus("#page-dashboard", q), chromedp.KeyEvent(kb.End), chromedp.WaitVisible("#panel-analytics table", q))
	eventually(t, ctx, "analytics", `document.activeElement.id==="page-analytics" && location.hash==="#outgoing/jail/analytics" && document.querySelectorAll("#panel-analytics .run-chart").length===3 && document.querySelectorAll("#panel-analytics tbody tr").length===100 && !!document.querySelector("#panel-analytics .run-chart path.failed")`, time.Second)
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#panel-analytics .column").dispatchEvent(new PointerEvent("pointerenter"))`, nil))
	eventually(t, ctx, "chart tooltip", `!document.querySelector("#panel-analytics .run-tip").hidden && document.querySelector("#panel-analytics .run-tip").textContent.includes("Succeeded")`, time.Second)
	axeScan(t, ctx, "integration analytics", "body")

	run(t, ctx, chromedp.KeyEvent(kb.ArrowLeft), chromedp.WaitVisible("#field-frequency", q))
	eventually(t, ctx, "hourly schedule", `document.querySelector("#field-minute").value==="45" && `+shownFields+`.includes("Minutes past the hour") && !shown("#field-at,#field-weekday,#field-ordinal").length && `+save+`.disabled`, time.Second)
	axeScan(t, ctx, "integration schedule", "body")
	run(t, ctx, set("frequency", "daily"))
	eventually(t, ctx, "daily time", `shown("#field-at").length===1 && !shown("#field-minute,#field-weekday").length && !`+save+`.disabled`, time.Second)
	run(t, ctx, set("at", "14:05"), chromedp.Click("#field-backoff", q), set("attempts", "3"), set("wait", "1"), set("unit", "60"))
	eventually(t, ctx, "schedule in words", `document.querySelector("#schedule-summary").textContent.replace(/\s/g," ")==="Runs every day at 2:05 PM. Up to 3 attempts, 1 hr apart."`, time.Second)
	// Another tab and back keeps what is not saved yet.
	run(t, ctx, chromedp.Click("#page-dashboard", q), chromedp.Click("#page-schedule", q))
	eventually(t, ctx, "edits kept", `document.querySelector("#field-at").value==="14:05" && !`+save+`.disabled`, time.Second)
	run(t, ctx, submit)
	eventually(t, ctx, "schedule saved", save+`.disabled && `+panel+`.textContent.includes("Revision 2")`, 3*time.Second)
	run(t, ctx, set("frequency", "monthly"), chromedp.Click("#field-retry", q))
	eventually(t, ctx, "monthly", `shown("#field-at,#field-weekday,#field-ordinal").length===3 && !shown("#field-attempts,#field-wait,#field-backoff").length && document.querySelector("#schedule-summary").textContent.includes("first Monday of each month")`, time.Second)
	run(t, ctx, chromedp.Click("#page-dashboard", q))
	eventually(t, ctx, "dashboard follows", panel+`.textContent.includes("Up to 3 attempts, 1 hr apart")`, 3*time.Second)

	run(t, ctx, chromedp.Click("#page-target", q), chromedp.WaitVisible("#field-host", q))
	axeScan(t, ctx, "integration target", "body")
	run(t, ctx, set("host", "sftp://wrong"), submit)
	eventually(t, ctx, "refused field", `document.activeElement.id==="field-host" && `+panel+`.querySelector("[role=alert]").textContent==="Check this field: Host"`, 3*time.Second)
	run(t, ctx, set("mechanism", "link"))
	eventually(t, ctx, "secure link", `shown("#field-expiresHours").length===1 && !shown("#field-host,#field-credential").length`, time.Second)
	run(t, ctx, submit)
	eventually(t, ctx, "target saved", panel+`.textContent.includes("Revision 2") && !`+panel+`.querySelector("[role=alert]").textContent`, 3*time.Second)
	run(t, ctx, chromedp.Click("#page-dashboard", q))
	eventually(t, ctx, "new target shown", panel+`.textContent.includes("secure link to records@jail.example.invalid, open for 72 hours")`, 3*time.Second)

	// Incoming: a process and a source.
	run(t, ctx, chromedp.Navigate(base+"/data/#incoming/efiling/definition"), chromedp.WaitVisible("#field-process", q))
	eventually(t, ctx, "incoming tabs", `[...document.querySelectorAll("[role=tab]")].map(n => n.textContent).join()==="Dashboard,Definition,Source,Schedule,Analytics" && document.querySelector("#field-process").value==="filing.submit" && !document.querySelector("#sqlstmt") && `+save+`.textContent==="Save"`, time.Second)
	run(t, ctx, set("process", "filing.receive"))
	eventually(t, ctx, "changed process", save+`.textContent==="Review & Publish"`, time.Second)
	axeScan(t, ctx, "incoming definition", "body")
	run(t, ctx, submit)
	eventually(t, ctx, "process published", save+`.textContent==="Save" && `+panel+`.textContent.includes("Revision 2")`, 3*time.Second)
	run(t, ctx, chromedp.Click("#page-source", q), chromedp.WaitVisible("#field-endpoint", q))
	eventually(t, ctx, "source", `[...document.querySelector("#field-mechanism").options].map(o => o.text).join()==="RESTful,sFTP" && document.querySelector("#field-auth").value==="mtls"`, time.Second)
	axeScan(t, ctx, "integration source tab", "body")

	// Someone else publishes while a form has changes: it is refused, even
	// after other tabs were opened. A form without changes shows the new one.
	theirs := func(revision int, host string) {
		t.Helper()
		if _, err := db.Pool.Exec(t.Context(), `INSERT INTO integration_revision SELECT integration_id,direction,part,$1,jsonb_set(body,'{organization}',to_jsonb($2::text)),changed_by,now() FROM integration_revision
 WHERE integration_id='criminal-history' AND direction='outgoing' AND part='party' AND revision=1`, revision, host); err != nil {
			t.Fatal(err)
		}
	}
	others := chromedp.Tasks{chromedp.Click("#page-dashboard", q), chromedp.WaitVisible("#panel-dashboard .card", q), chromedp.Click("#page-schedule", q), chromedp.WaitVisible("#field-frequency", q), chromedp.Click("#page-dashboard", q)}
	run(t, ctx, chromedp.Navigate(base+"/data/#outgoing/criminal-history/target"), chromedp.WaitVisible("#field-organization", q))
	theirs(2, "Second Fictional Repository")
	run(t, ctx, others)
	eventually(t, ctx, "their target shown", panel+`.textContent.includes("Second Fictional Repository")`, 3*time.Second)
	run(t, ctx, chromedp.Click("#page-target", q))
	eventually(t, ctx, "unchanged form follows", `document.querySelector("#field-organization").value==="Second Fictional Repository"`, 3*time.Second)
	run(t, ctx, set("organization", "Mine"))
	theirs(3, "Third Fictional Repository")
	run(t, ctx, others)
	eventually(t, ctx, "their second change shown", panel+`.textContent.includes("Third Fictional Repository")`, 3*time.Second)
	run(t, ctx, chromedp.Click("#page-target", q))
	eventually(t, ctx, "my edit kept", `document.querySelector("#field-organization").value==="Mine"`, time.Second)
	run(t, ctx, submit)
	eventually(t, ctx, "stale publish refused", panel+`.querySelector("[role=alert]").textContent.includes("has changed")`, 3*time.Second)

	// A service nobody has set up yet, in Spanish.
	run(t, ctx, chromedp.Navigate(base+"/data/?lang=es#outgoing/email"), chromedp.WaitVisible("#panel-dashboard .card", q))
	eventually(t, ctx, "Spanish and empty", `["Avisos electrónicos","Aún no hay destinatario","Aún no está programada","Aún no hay ejecuciones"].every(s => `+panel+`.textContent.includes(s))`, time.Second)
	axeScan(t, ctx, "empty integration", "body")
}
