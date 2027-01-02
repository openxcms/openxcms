package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

const celiaID = "5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33"

// visibleRail lists the views of the rail tabs that are shown, top to bottom.
const visibleRail = `[...document.querySelectorAll('.rail-top .rail-item:not([hidden])')]
  .sort((a, b) => a.transform.baseVal[0].matrix.f - b.transform.baseVal[0].matrix.f)
  .map(g => g.dataset.view + '@' + g.transform.baseVal[0].matrix.f + '@' + g.dataset.shortcut)`

func TestJudgeWorkspaceHasNoQueues(t *testing.T) {
	base := site(t, true)
	judge := browser(t, base, celiaID)

	// The judge starts on the hearing calendar, with no work queues or payments.
	eventually(t, judge, "hearings first", `!document.getElementById('view-hearings').hidden && document.documentElement.dataset.role === 'judge'`, 3*time.Second)
	var rail []string
	run(t, judge, chromedp.Evaluate(visibleRail, &rail))
	want := []string{"dashboard@4@Ctrl+Shift+1", "cases@52@Ctrl+Shift+2", "parties@100@Ctrl+Shift+3", "hearings@148@Ctrl+Shift+4", "week@196@Ctrl+Shift+5", "reports@244@Ctrl+Shift+6", "messages@292@Ctrl+Shift+7", "deadlines@340@Ctrl+Shift+8"}
	if strings.Join(rail, " ") != strings.Join(want, " ") {
		t.Fatalf("judge rail %v, want %v (no gaps, shortcuts renumbered)", rail, want)
	}
	// The view shortcuts follow the visible order: Ctrl+Shift+2 opens Cases.
	run(t, judge, chromedp.Evaluate(`document.dispatchEvent(new KeyboardEvent('keydown', { key: '@', code: 'Digit2', ctrlKey: true, shiftKey: true, bubbles: true }))`, nil))
	eventually(t, judge, "cases by shortcut", `!document.getElementById('view-cases').hidden`, 2*time.Second)

	// No menu offers queue work: the Case menu has only signing an order
	// (ADR 0032), sealing, and break-glass access (ADR 0028), File has no
	// New filing.
	var menus, file, caseMenu []string
	run(t, judge,
		chromedp.Evaluate(`[...document.querySelectorAll('.menu-title:not([hidden])')].map(n => n.dataset.menu)`, &menus),
		chromedp.Evaluate(`[...document.querySelectorAll('#menu-file .menu-item:not([hidden])')].map(n => n.dataset.command)`, &file),
		chromedp.Evaluate(`[...document.querySelectorAll('#menu-case .menu-item:not([hidden])')].map(n => n.dataset.command)`, &caseMenu),
	)
	if strings.Join(caseMenu, ",") != "order.sign,bench.case,case.seal,case.unseal,access.breakGlass" || strings.Join(file, ",") != "case.open,app.print,app.signOut" {
		t.Fatalf("judge menus %v, File %v, Case %v", menus, file, caseMenu)
	}
	var seps int
	run(t, judge, chromedp.Evaluate(`document.querySelectorAll('#menu-file .menu-sep:not([hidden])').length`, &seps))
	if seps != 2 {
		t.Errorf("File menu has %d separators, want 2 (between groups only)", seps)
	}
	// The View menu lists only the judge's views.
	var viewMenu []string
	run(t, judge, chromedp.Evaluate(`[...document.querySelectorAll('#menu-view .menu-item:not([hidden])')].map(n => n.dataset.command)`, &viewMenu))
	if strings.Join(viewMenu, ",") != "go.dashboard,go.cases,go.parties,go.hearings,go.week,go.reports,report.binder,bench.open,go.messages,go.deadlines,go.next,go.section,app.window,app.theme" {
		t.Fatalf("View menu %v", viewMenu)
	}
	// A hearing's actions keep Continue; Set hearing is nowhere (the Case
	// menu, which has it, is hidden).
	run(t, judge, chromedp.Evaluate(`document.dispatchEvent(new KeyboardEvent('keydown', { key: '$', code: 'Digit4', ctrlKey: true, shiftKey: true, bubbles: true }))`, nil))
	if bar := actionsOf(t, judge, "hearings"); strings.Contains(bar, "hearing.set") || !strings.Contains(bar, "hearing.continue") {
		t.Fatalf("hearing actions %v", bar)
	}

	// A link to the queues view does nothing; the dashboard has no queue tile.
	run(t, judge, chromedp.Navigate(base+"/workspace/#view=queues"))
	eventually(t, judge, "start view instead of queues", `!document.getElementById('view-hearings').hidden && document.getElementById('view-queues').hidden`, 3*time.Second)
	run(t, judge, chromedp.Evaluate(`document.dispatchEvent(new KeyboardEvent('keydown', { key: '!', code: 'Digit1', ctrlKey: true, shiftKey: true, bubbles: true }))`, nil))
	eventually(t, judge, "dashboard tiles", `document.querySelectorAll('#view-dashboard .tile').length === 5`, 3*time.Second)
	var tiles []string
	run(t, judge, chromedp.Evaluate(`[...document.querySelectorAll('#view-dashboard .tile')].map(n => n.getAttribute('aria-label'))`, &tiles))
	if strings.Join(tiles, ",") != "Quick actions,Latest messages,Flags,Bookmarks,Latest changes" {
		t.Fatalf("judge tiles %v", tiles)
	}
	if got := actionButtons(t, judge); got != "Open case, Ctrl+O,Hearing calendar" {
		t.Fatalf("judge's quick actions: %s", got)
	}
	axeScan(t, judge, "judge workspace", "body")

	// The API refuses the queue too, so hiding is not the only control.
	var status int
	run(t, judge, chromedp.Evaluate(`fetch('/workspace/api/v1/queues').then(r => r.status)`, &status, awaitPromise))
	if status != 403 {
		t.Fatalf("judge read the queues: HTTP %d", status)
	}
}

func TestClerkWorkspaceHasTheQueue(t *testing.T) {
	base := site(t, true)
	clerk := browser(t, base, rosaID)
	var rail []string
	run(t, clerk, chromedp.Evaluate(visibleRail, &rail))
	if len(rail) != 10 || !strings.HasPrefix(rail[1], "queues@52@Ctrl+Shift+2") || !strings.HasPrefix(rail[7], "reports@340@Ctrl+Shift+8") {
		t.Fatalf("clerk rail %v", rail)
	}
	bar := actionsOf(t, clerk, "queues")
	for _, want := range []string{"filing.accept", "filing.return", "filing.issue"} {
		if !strings.Contains(bar, want) {
			t.Errorf("clerk task actions %v lack %s", bar, want)
		}
	}
	if !menuHas(t, clerk, "file", "filing.new") {
		t.Error("the clerk's File menu lacks New filing")
	}
	// The examiner reviews the same queue but cannot accept, return, or issue.
	examiner := browser(t, base, danielID)
	if bar := actionsOf(t, examiner, "queues"); strings.Contains(bar, "filing.") || !strings.Contains(bar, "flag.task") {
		t.Fatalf("examiner task actions %v", bar)
	}
	// Buttons close up: each starts after the previous one ends, or on the
	// next line.
	var gaps []float64
	run(t, examiner, chromedp.Evaluate(`(() => { const b = [...document.querySelectorAll('#pane-queues-reading .detail-actions .cmd-btn')]; return b.slice(1).map((g, i) => g.transform.baseVal[0].matrix.f > b[i].transform.baseVal[0].matrix.f ? 0 : g.transform.baseVal[0].matrix.e - (b[i].transform.baseVal[0].matrix.e + b[i].querySelector('.hit').width.baseVal.value)); })()`, &gaps))
	for _, g := range gaps {
		if g < 0 || g > 8 {
			t.Fatalf("action gaps %v", gaps)
		}
	}
}

// TestFieldRightsShapeRecordsAndDialogs checks the per-field and per-record
// rights of the role file: hidden fields, the fields Annotate offers, and
// create/delete commands that come from a group's role.
func TestFieldRightsShapeRecordsAndDialogs(t *testing.T) {
	base := site(t, true)
	judge := browser(t, base, celiaID)

	// The judge sees parties without their address or phone.
	openView(t, judge, "parties")
	run(t, judge, chromedp.Click(`#view-parties .row`, chromedp.ByQuery))
	eventually(t, judge, "party detail", `!!document.querySelector('#pane-parties-reading .detail-title') && document.querySelectorAll('#pane-parties-reading .field-label').length > 0`, 3*time.Second)
	var labels []string
	run(t, judge, chromedp.Evaluate(`[...document.querySelectorAll('#pane-parties-reading .field-label')].map(n => n.textContent)`, &labels))
	if got := strings.Join(labels, ","); !strings.HasPrefix(got, "Name,Born") || strings.Contains(got, "Address") || strings.Contains(got, "Phone") {
		t.Fatalf("judge party fields %v", labels)
	}
	axeScan(t, judge, "judge party detail", "#pane-parties-reading")
	// The judge continues hearings but cannot vacate them.
	if got := actionsOf(t, judge, "hearings"); strings.Contains(got, "hearing.vacate") || !strings.Contains(got, "hearing.continue") {
		t.Fatalf("judge hearing actions %v", got)
	}

	// Daniel is an examiner who also holds the hearing coordinator role
	// through a group: he may set and vacate hearings.
	examiner := browser(t, base, danielID)
	eventually(t, examiner, "combined roles", `document.documentElement.dataset.role === 'examiner+hearing_coordinator'`, 3*time.Second)
	if got := actionsOf(t, examiner, "hearings"); !strings.Contains(got, "hearing.vacate") || !menuHas(t, examiner, "case", "hearing.set") {
		t.Fatalf("examiner + coordinator: hearing actions %v, or Set hearing missing from the Case menu", got)
	}
	// Annotate offers only the case fields the examiner may edit.
	openCase(t, examiner, judgeChangeCase(t))
	eventually(t, examiner, "Annotate enabled", `document.querySelector('#pane-cases-reading [data-command="record.annotate"]').getAttribute('aria-disabled') === 'false'`, 3*time.Second)
	run(t, examiner, chromedp.Click(`#pane-cases-reading [data-command="record.annotate"]`, chromedp.ByQuery), chromedp.WaitVisible(`.dialog-form input[type="text"]`, chromedp.ByQuery))
	var fields []string
	run(t, examiner, chromedp.Evaluate(`[...document.querySelectorAll('.dialog-form label')].map(n => n.textContent)`, &fields))
	if strings.Join(fields, ",") != "Judge,State" {
		t.Fatalf("examiner annotate fields %v, want Judge,State", fields)
	}
}

// actionsOf opens a view, selects its list's first row, and returns the
// commands of the record's actions.
func actionsOf(t *testing.T, ctx context.Context, view string) string {
	t.Helper()
	openFirstRow(t, ctx, view)
	var cmds []string
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`[...document.querySelectorAll('#pane-%s-reading .detail-actions .cmd-btn')].map(b => b.dataset.command)`, view), &cmds))
	return strings.Join(cmds, ",")
}

// menuHas reports whether a menu offers a command to this user.
func menuHas(t *testing.T, ctx context.Context, menu, command string) bool {
	t.Helper()
	var ok bool
	run(t, ctx, chromedp.Evaluate(fmt.Sprintf(`!!document.querySelector('.menu-title[data-menu="%s"]:not([hidden])') && !!document.querySelector('#menu-%s .menu-item[data-command="%s"]:not([hidden])')`, menu, menu, command), &ok))
	return ok
}

// TestStaffWorkspaces opens the workspace as each of the other kinds of court
// staff: each starts on its own view, with only its views on the rail.
func TestStaffWorkspaces(t *testing.T) {
	base := site(t, true)
	for _, tc := range []struct {
		name, userID, role, start string
		rail                      []string
	}{
		{"court investigator", "9a4c7e21-3b5d-4f68-8c1a-2e7f4b9d0c44", "court_investigator", "cases",
			[]string{"dashboard", "cases", "parties", "hearings", "week", "reports", "messages", "deadlines"}},
		{"courtroom clerk", "e2b8d4f6-6c1a-4d3e-9f5b-7a0c3e8d1b55", "courtroom_clerk", "hearings",
			[]string{"dashboard", "cases", "parties", "hearings", "week", "reports", "messages", "deadlines"}},
		{"fiscal clerk", "4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66", "fiscal_clerk", "payments",
			[]string{"dashboard", "cases", "parties", "payments", "messages"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := browser(t, base, tc.userID)
			eventually(t, ctx, "start view", fmt.Sprintf(`!document.getElementById('view-%s').hidden && document.documentElement.dataset.role === '%s'`, tc.start, tc.role), 3*time.Second)
			var rail []string
			run(t, ctx, chromedp.Evaluate(visibleRail, &rail))
			var views []string
			for _, r := range rail {
				views = append(views, strings.SplitN(r, "@", 2)[0])
			}
			if strings.Join(views, " ") != strings.Join(tc.rail, " ") {
				t.Fatalf("rail %v, want %v", views, tc.rail)
			}
			if menuHas(t, ctx, "file", "filing.new") {
				t.Error("File menu offers New filing")
			}
			axeScan(t, ctx, tc.name+" workspace", "body")
		})
	}
}
