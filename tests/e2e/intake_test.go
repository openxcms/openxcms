package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// The use cases after a packet is filed: an examiner takes it from the
// queue, a clerk accepts it and the case opens, the clerk dockets, a hearing
// coordinator (a role held through a group) sets the hearing, and the judge
// reads the case. Each role sees only the commands it may send.

const (
	// The commands of the selected task and case: their detail actions.
	queueBar  = `#pane-queues-reading .detail-actions .cmd-btn`
	casesBar  = `#pane-cases-reading .detail-actions .cmd-btn`
	reading   = `#pane-cases-reading`
	taskPane  = `#pane-queues-reading`
	respondee = "Avery Q. Testperson"
)

// fileGuardianshipPetition fills and files the guardianship packet on the
// court forms page as userID, naming the respondent, and returns the receipt.
func fileGuardianshipPetition(t *testing.T, base, userID, respondent string) string {
	t.Helper()
	ctx := formsPage(t, base, userID)
	run(t, ctx,
		chromedp.Click(`a[href="#packet=`+gcPacket+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#packet-`+gcPacket+` .paper`, chromedp.ByQuery),
		chromedp.SendKeys("#p0-GC-PETITION-respondent_name", respondent, chromedp.ByQuery),
		chromedp.SendKeys("#p0-GC-PETITION-appointee_name", "Jordan P. Fictional", chromedp.ByQuery),
	)
	return submitPacket(t, ctx, gcPacket)
}

// submitPacket answers the rest of an open packet, submits it, and returns
// the receipt number.
func submitPacket(t *testing.T, ctx context.Context, code string) string {
	t.Helper()
	run(t, ctx,
		chromedp.Evaluate(fmt.Sprintf(fillPacket, code), nil),
		chromedp.Click(`#packet-`+code+` .submit`, chromedp.ByQuery),
	)
	eventually(t, ctx, "receipt", `!document.getElementById('receipt').hidden && document.querySelector('#receipt .receipt-number').textContent.startsWith('WEB-')`, 5*time.Second)
	var receipt string
	run(t, ctx, chromedp.Text(`#receipt .receipt-number`, &receipt, chromedp.ByQuery))
	return strings.TrimSpace(receipt)
}

// openTask opens the intake queue and selects a filing's task.
func openTask(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	openView(t, ctx, "queues")
	eventually(t, ctx, "filing in intake", `!!document.querySelector('#view-queues .row[data-id="`+id+`"]')`, 3*time.Second)
	run(t, ctx, chromedp.Click(`#view-queues .row[data-id="`+id+`"]`, chromedp.ByQuery))
	eventually(t, ctx, "filing detail", `document.querySelector('`+taskPane+`').textContent.includes('Filing items')`, 3*time.Second)
}

// barCommands lists the commands shown on a view's command bar.
func barCommands(t *testing.T, ctx context.Context, bar string) string {
	t.Helper()
	eventually(t, ctx, "actions drawn", `!!document.querySelector('`+bar+`')`, 5*time.Second)
	var cmds []string
	run(t, ctx, chromedp.Evaluate(`[...document.querySelectorAll('`+bar+`:not([hidden])')].map(b => b.dataset.command)`, &cmds))
	return strings.Join(cmds, ",")
}

// openCaseBy searches for a case and opens the first result.
func openCaseBy(t *testing.T, ctx context.Context, query, caption string) {
	t.Helper()
	run(t, ctx, chromedp.SendKeys(`#search`, query, chromedp.ByID))
	eventually(t, ctx, "search result", fmt.Sprintf(`[...document.querySelectorAll('.lookup-row')].some(n => n.textContent.includes(%q))`, caption), 3*time.Second)
	run(t, ctx, chromedp.SendKeys(`#search`, "\r", chromedp.ByID))
	eventually(t, ctx, "case open", fmt.Sprintf(`!document.getElementById('view-cases').hidden && document.querySelector('%s').textContent.includes(%q) && document.querySelector('%s').textContent.includes('Docket')`, reading, caption, reading), 5*time.Second)
}

// caseNumberOf reads the case number assigned to a filing's task.
func caseNumberOf(t *testing.T, ctx context.Context, task string) string {
	t.Helper()
	var number string
	run(t, ctx, chromedp.Evaluate(`fetch('/workspace/api/v1/tasks/`+task+`').then(r => r.json()).then(d => d.caseNumber)`, &number, awaitPromise))
	if !strings.HasPrefix(number, "GC-") && !strings.HasPrefix(number, "CV-") && !strings.HasPrefix(number, "CR-") {
		t.Fatalf("task %s has case number %q", task, number)
	}
	return number
}

func TestCivilAndCriminalDemoFilings(t *testing.T) {
	for _, tc := range []struct {
		opening, followup, prefix, title string
	}{
		{"CV-COMPLAINT-PACKET", "CV-ANSWER-PACKET", "CV-", "Answer to Civil Complaint"},
		{"CR-COMPLAINT-PACKET", "CA-CR-PLEA-PACKET", "CR-", "Plea Form"},
	} {
		t.Run(tc.opening, func(t *testing.T) {
			base := site(t, true)
			filer := browser(t, base, celiaID)
			clerk := browser(t, base, rosaID)
			number := ""
			for i, code := range []string{tc.opening, tc.followup} {
				tile := `a.tile[data-id="` + code + `"]`
				packet := "#packet-" + code
				run(t, filer, chromedp.Navigate(base+"/try/forms/"),
					chromedp.WaitVisible(tile, chromedp.ByQuery),
					chromedp.Focus(tile, chromedp.ByQuery), chromedp.KeyEvent("\r"),
					chromedp.WaitVisible(packet+" .paper", chromedp.ByQuery))
				axeScan(t, filer, code, packet)
				if number != "" {
					run(t, filer, chromedp.SendKeys(packet+` [data-field="case_number"]`, number, chromedp.ByQuery))
				}
				if tc.opening == "CR-COMPLAINT-PACKET" {
					run(t, filer, chromedp.SendKeys(packet+` [data-field="defendant"]`, "Avery Lark", chromedp.ByQuery),
						chromedp.SendKeys(packet+` [data-field="charge"]`, "Example charge", chromedp.ByQuery))
				}
				if code == "CA-CR-PLEA-PACKET" {
					run(t, filer, chromedp.SendKeys(packet+` [data-field="count_number"]`, "1", chromedp.ByQuery))
				}
				submitPacket(t, filer, code)
				task := fmt.Sprintf("w-%d", i+1)
				openTask(t, clerk, task)
				eventually(t, clerk, "ready to accept", `document.querySelector('`+queueBar+`[data-command="filing.accept"]')?.getAttribute('aria-disabled') === 'false'`, 3*time.Second)
				run(t, clerk, chromedp.KeyEvent("\r", chromedp.KeyModifiers(input.ModifierCtrl)))
				eventually(t, clerk, "left intake", `!document.querySelector('#view-queues .row[data-id="`+task+`"]')`, 5*time.Second)
				got := caseNumberOf(t, clerk, task)
				if !strings.HasPrefix(got, tc.prefix) || number != "" && got != number {
					t.Fatalf("%s case number %q, expected %s series on %q", code, got, tc.prefix, number)
				}
				number = got
			}
			openView(t, clerk, "cases")
			run(t, clerk, chromedp.Click(`#view-cases .row[data-id="case-f1"]`, chromedp.ByQuery))
			eventually(t, clerk, "follow-up on the same docket", paneHas(reading, number)+" && "+paneHas(reading, tc.title), 4*time.Second)
		})
	}
}

func paneHas(pane, text string) string {
	return fmt.Sprintf(`document.querySelector(%q).textContent.includes(%q)`, pane, text)
}

func toastHas(text string) string {
	return fmt.Sprintf(`[...document.querySelectorAll('.toast')].some(n => n.textContent.includes(%q))`, text)
}

func TestGuardianshipPetitionFromFilingToHearing(t *testing.T) {
	base := site(t, true)
	// A member of the public files the petition (here the judge's account
	// files, as any signed-in account may on the forms page).
	receipt := fileGuardianshipPetition(t, base, celiaID, respondee)
	caption := "Guardianship of " + respondee

	// The examiner reviews the filing and takes it, but cannot accept it.
	examiner := browser(t, base, danielID)
	openTask(t, examiner, "w-1")
	if cmds := barCommands(t, examiner, queueBar); strings.Contains(cmds, "filing.") || !strings.Contains(cmds, "task.assignToMe") {
		t.Fatalf("examiner queue bar %s", cmds)
	}
	run(t, examiner, clickCommand(queueBar+`[data-command="task.assignToMe"]`))
	eventually(t, examiner, "assigned", paneHas(taskPane, "Assigned to Daniel Whitfield"), 3*time.Second)

	// The clerk sees the assignment and accepts with Ctrl+Enter. The court's
	// documents are issued in the same step and the filing leaves intake.
	clerk := browser(t, base, rosaID)
	openTask(t, clerk, "w-1")
	eventually(t, clerk, "assignment shown", paneHas(taskPane, "Daniel Whitfield"), 3*time.Second)
	axeScan(t, clerk, "filing detail", taskPane)
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.assignJudge"]`), chromedp.WaitVisible(".dialog select", chromedp.ByQuery))
	axeScan(t, clerk, "judicial assignment dialog", ".dialog")
	run(t, clerk, chromedp.SetValue(".dialog select", celiaID, chromedp.ByQuery), chromedp.SendKeys(".dialog .btn.primary", "\r", chromedp.ByQuery))
	eventually(t, clerk, "judicial assignment recorded", paneHas(taskPane, "Presiding judge: Celia Moreno"), 4*time.Second)
	eventually(t, clerk, "Accept enabled", `document.querySelector('`+queueBar+`[data-command="filing.accept"]').getAttribute('aria-disabled') === 'false'`, 3*time.Second)
	run(t, clerk, chromedp.KeyEvent("\r", chromedp.KeyModifiers(input.ModifierCtrl)))
	eventually(t, clerk, "left intake", `!document.querySelector('#view-queues .row[data-id="w-1"]')`, 5*time.Second)
	eventually(t, examiner, "left the examiner's intake too", `!document.querySelector('#view-queues .row[data-id="w-1"]')`, 5*time.Second)

	// The case opens at the top of Recently opened, with the parties named in
	// the packet and a docket entry for each filed and issued document.
	openView(t, clerk, "cases")
	eventually(t, clerk, "new case first", `document.querySelector('#view-cases .row')?.dataset.id === 'case-f1'`, 3*time.Second)
	number := caseNumberOf(t, clerk, "w-1")
	run(t, clerk, chromedp.Click(`#view-cases .row[data-id="case-f1"]`, chromedp.ByQuery))
	eventually(t, clerk, "case detail", paneHas(reading, number)+" && "+paneHas(reading, "accepted filing "+receipt), 3*time.Second)
	for _, want := range []string{caption, "Respondent (protected person)", respondee, "Petitioner", "Proposed guardian", "Jordan P. Fictional",
		"Generated for signature: Order Appointing Guardian", "Issued: Citation"} {
		eventually(t, clerk, "case shows "+want, paneHas(reading, want), time.Second)
	}

	// The clerk adds a docket entry from its dialog, by keyboard.
	run(t, clerk, clickCommand(casesBar+`[data-command="docket.addEntry"]`), chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery))
	axeScan(t, clerk, "docket entry dialog", ".dialog")
	run(t, clerk,
		chromedp.SendKeys(`.dialog-form textarea`, "Court investigator appointed (fictional).", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery),
	)
	eventually(t, clerk, "docket entry", paneHas(reading, "Court investigator appointed (fictional)."), 5*time.Second)

	// The examiner may set the hearing through the hearing coordinators group,
	// but has no docket command.
	openCaseBy(t, examiner, respondee, caption)
	if cmds := barCommands(t, examiner, casesBar); strings.Contains(cmds, "docket.addEntry") || !strings.Contains(cmds, "hearing.set") {
		t.Fatalf("examiner case bar %s", cmds)
	}
	run(t, examiner, clickCommand(casesBar+`[data-command="hearing.set"]`))
	eventually(t, examiner, "hearing set", paneHas(reading, "Hearing on the petition")+" && "+paneHas(reading, "Scheduled"), 5*time.Second)

	// The judge reads the case, its hearing, and the clerk's entry, and can
	// neither docket nor set hearings.
	judge := browser(t, base, celiaID)
	openCaseBy(t, judge, number, caption)
	for _, want := range []string{"Hearing on the petition", "Department 12", "Court investigator appointed (fictional)."} {
		eventually(t, judge, "judge sees "+want, paneHas(reading, want), 3*time.Second)
	}
	if cmds := barCommands(t, judge, casesBar); strings.Contains(cmds, "docket.addEntry") || strings.Contains(cmds, "hearing.set") {
		t.Fatalf("judge case bar %s", cmds)
	}
	axeScan(t, judge, "opened case", reading)
}

func TestReturnedFilingTellsTheFiler(t *testing.T) {
	base := site(t, true)
	// The filer files a civil complaint and keeps the workspace open.
	filer := formsPage(t, base, celiaID)
	run(t, filer,
		chromedp.Click(`a[href="#packet=CV-COMPLAINT-PACKET"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#packet-CV-COMPLAINT-PACKET .paper`, chromedp.ByQuery),
	)
	receipt := submitPacket(t, filer, "CV-COMPLAINT-PACKET")
	workspace := browser(t, base, celiaID)

	// The clerk returns it; the dialog will not submit without a reason.
	clerk := browser(t, base, rosaID)
	openTask(t, clerk, "w-1")
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.return"]`), chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery))
	axeScan(t, clerk, "return dialog", ".dialog")
	run(t, clerk, chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery))
	var open bool
	run(t, clerk, chromedp.Evaluate(`!!document.querySelector('.dialog-form textarea')`, &open))
	if !open {
		t.Fatal("the return dialog closed without a reason")
	}
	run(t, clerk,
		chromedp.SendKeys(`.dialog-form textarea`, "The complaint is not signed (fictional).", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery),
	)
	eventually(t, clerk, "left intake", `!document.querySelector('#view-queues .row[data-id="w-1"]')`, 5*time.Second)
	eventually(t, workspace, "filer told", toastHas("The court returned your filing "+receipt+": The complaint is not signed"), 5*time.Second)
}

func TestFeeWaiverIsDocketedInTheOpenCase(t *testing.T) {
	base := site(t, true)
	fileGuardianshipPetition(t, base, rosaID, respondee)
	clerk := browser(t, base, rosaID)
	openTask(t, clerk, "w-1")
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.accept"]`))
	eventually(t, clerk, "accepted", `!document.querySelector('#view-queues .row[data-id="w-1"]')`, 5*time.Second)
	number := caseNumberOf(t, clerk, "w-1")

	// The filer asks to waive fees in the case just opened.
	filer := formsPage(t, base, rosaID)
	run(t, filer,
		chromedp.Click(`a[href="#packet=FW-WAIVER-PACKET"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#packet-FW-WAIVER-PACKET .paper`, chromedp.ByQuery),
		chromedp.SendKeys(`#packet-FW-WAIVER-PACKET [data-field="case_number"]`, number, chromedp.ByQuery),
	)
	submitPacket(t, filer, "FW-WAIVER-PACKET")
	openTask(t, clerk, "w-2")
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.accept"]`))
	eventually(t, clerk, "waiver accepted", `!document.querySelector('#view-queues .row[data-id="w-2"]')`, 5*time.Second)

	// The clerk, who may see the restricted request, finds it on the docket;
	// the examiner reads the same case without it.
	openCaseBy(t, clerk, number, "Guardianship of "+respondee)
	eventually(t, clerk, "waiver docketed", paneHas(reading, "FW-WAIVER")+" && "+paneHas(reading, "FW-ORDER"), 3*time.Second)
	examiner := browser(t, base, danielID)
	openCaseBy(t, examiner, number, "Guardianship of "+respondee)
	var shown bool
	run(t, examiner, chromedp.Evaluate(paneHas(reading, "FW-"), &shown))
	if shown {
		t.Fatal("the examiner sees the restricted fee waiver on the docket")
	}
}

// openQueueTask opens a work queue other than the first and selects a task.
func openQueueTask(t *testing.T, ctx context.Context, queue, id string) {
	t.Helper()
	openView(t, ctx, "queues")
	run(t, ctx, chromedp.Click(`#pane-queues-folders .nav-item[data-id="`+queue+`"]`, chromedp.ByQuery))
	eventually(t, ctx, "task in "+queue, `!!document.querySelector('#view-queues .row[data-id="`+id+`"]')`, 3*time.Second)
	run(t, ctx, chromedp.Click(`#view-queues .row[data-id="`+id+`"]`, chromedp.ByQuery))
	eventually(t, ctx, "task detail", `document.querySelector('`+taskPane+`').textContent.includes('Filing items')`, 3*time.Second)
}

// dialogSubmit answers a command's one-field dialog and submits it by keyboard.
func dialogSubmit(t *testing.T, ctx context.Context, bar, command, text string) {
	t.Helper()
	run(t, ctx,
		clickCommand(bar+`[data-command="`+command+`"]`),
		chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery),
		chromedp.SendKeys(`.dialog-form textarea`, text, chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery),
	)
	eventually(t, ctx, command+" dialog closed", `!document.querySelector('.dialog-form')`, 2*time.Second)
}

func TestConservatorsAccountIsReviewedThenAccepted(t *testing.T) {
	base := site(t, true)
	fileGuardianshipPetition(t, base, rosaID, respondee)
	clerk := browser(t, base, rosaID)
	openTask(t, clerk, "w-1")
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.accept"]`))
	eventually(t, clerk, "case opened", `!document.querySelector('#view-queues .row[data-id="w-1"]')`, 5*time.Second)
	number := caseNumberOf(t, clerk, "w-1")

	// The conservator files the account. One that does not balance comes
	// back with the reason; the corrected account is filed.
	const packet = "GC-ACCOUNT-PACKET"
	filer := formsPage(t, base, celiaID)
	workspace := browser(t, base, celiaID)
	field := func(id string) string { return `#packet-` + packet + ` [data-field="` + id + `"]` }
	run(t, filer,
		chromedp.Click(`a[href="#packet=`+packet+`"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#packet-`+packet+` .paper`, chromedp.ByQuery),
		chromedp.SendKeys(field("case_number"), number, chromedp.ByQuery),
		chromedp.SendKeys(field("protected_person"), respondee, chromedp.ByQuery),
		chromedp.SendKeys(field("beginning_balance"), "10000", chromedp.ByQuery),
		chromedp.SendKeys(field("receipts"), "200.50", chromedp.ByQuery),
		chromedp.SendKeys(field("disbursements"), "1200.25", chromedp.ByQuery),
		chromedp.SendKeys(field("ending_balance"), "9000.00", chromedp.ByQuery),
		chromedp.Evaluate(fmt.Sprintf(fillPacket, packet), nil),
		chromedp.Click(`#packet-`+packet+` .submit`, chromedp.ByQuery),
	)
	eventually(t, filer, "imbalance explained", fmt.Sprintf(`document.querySelector('#packet-%s .errors').textContent.includes('must equal the beginning balance')`, packet), 5*time.Second)
	run(t, filer, chromedp.Evaluate(`document.querySelector('`+field("ending_balance")+`').select()`, nil), chromedp.SendKeys(field("ending_balance"), "9000.25", chromedp.ByQuery))
	receipt := submitPacket(t, filer, packet)

	// The clerk cannot accept it before the examiner's review.
	openQueueTask(t, clerk, "accountings", "w-2")
	eventually(t, clerk, "waiting for review", paneHas(taskPane, "Waiting for an examiner"), 3*time.Second)
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.accept"]`))
	eventually(t, clerk, "accept refused", toastHas("examiner must recommend approval"), 5*time.Second)

	// The examiner asks the filer a question, then recommends approval.
	examiner := browser(t, base, danielID)
	openQueueTask(t, examiner, "accountings", "w-2")
	// The figures raise a concern, which the examiner clears with a reason.
	eventually(t, examiner, "a concern", paneHas(taskPane, "Payments ($1200.25) are more than receipts ($200.50)"), 3*time.Second)
	run(t, examiner, clickCommand(queueBar+`[data-command="concern.clear"]`), chromedp.WaitVisible(`.dialog-form [name="concern"]`, chromedp.ByQuery))
	axeScan(t, examiner, "clear a concern", ".dialog")
	run(t, examiner,
		chromedp.Evaluate(`(() => { const s = document.querySelector('.dialog-form [name="concern"]'); if (!s.value) s.value = [...s.options].find(o => o.value).value; s.dispatchEvent(new Event('change', { bubbles: true })); })()`, nil),
		chromedp.SendKeys(`.dialog-form [name="reason"]`, "Fictional: explained in the attachment.", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery))
	eventually(t, clerk, "cleared, for the clerk too", paneHas(taskPane, "Fictional: explained in the attachment."), 8*time.Second)
	if cmds := barCommands(t, examiner, queueBar); !strings.Contains(cmds, "review.recommend") || strings.Contains(cmds, "filing.accept") {
		t.Fatalf("examiner queue bar %s", cmds)
	}
	run(t, examiner, clickCommand(queueBar+`[data-command="review.question"]`), chromedp.WaitVisible(`.dialog-form textarea`, chromedp.ByQuery))
	axeScan(t, examiner, "review dialog", ".dialog")
	run(t, examiner,
		chromedp.SendKeys(`.dialog-form textarea`, "Attach the bank statement for March (fictional).", chromedp.ByQuery),
		chromedp.SendKeys(`.dialog .btn.primary`, "\r", chromedp.ByQuery),
	)
	eventually(t, workspace, "filer asked", toastHas("questions about your filing "+receipt), 5*time.Second)
	dialogSubmit(t, examiner, queueBar, "review.recommend", "Balances; statements match (fictional).")
	eventually(t, examiner, "recommended", paneHas(taskPane, "Approval recommended by Daniel Whitfield"), 5*time.Second)

	// Now the clerk accepts; the case docket shows the account, the review,
	// and the draft order for the judge.
	eventually(t, clerk, "clerk sees the recommendation", paneHas(taskPane, "Approval recommended"), 5*time.Second)
	run(t, clerk, clickCommand(queueBar+`[data-command="filing.accept"]`))
	eventually(t, clerk, "account accepted", `!document.querySelector('#view-queues .row[data-id="w-2"]')`, 5*time.Second)
	judge := browser(t, base, celiaID)
	openCaseBy(t, judge, number, "Guardianship of "+respondee)
	for _, want := range []string{"Conservator's Account of the Estate", "Examiner's review: Daniel Whitfield recommended approval.", "Generated for signature: Order Settling Conservator's Account"} {
		eventually(t, judge, "docket shows "+want, paneHas(reading, want), 3*time.Second)
	}
}
