package integration

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"openxcms/internal/engine"
	"openxcms/internal/forms"
)

func TestPetitionSelectionAndPresidingAssignment(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	packet, _ := wp.lib.Packet("GC-PETITION-PACKET")
	packet.RequireAssignedJudge = true
	// Two eligible officers; the clerk selects the one second alphabetically.
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO group_role(group_id,role) SELECT group_id,'judge' FROM group_role WHERE role='configuration_manager'`); err != nil {
		t.Fatal(err)
	}
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	filer := wp.client(t, base, celia)
	manager := wp.client(t, base, configManager)
	for _, tc := range []struct {
		file, code, role string
		selection        []string
	}{
		{"guardianship-person.v1", "GC-GUARD-PERSON", "proposed guardian", []string{"guardian_person"}},
		{"conservatorship-estate.v3", "GC-CONS-ESTATE", "proposed conservator", []string{"conservator_estate"}},
		{"guardianship-conservatorship.v1", "GC-PERSON-ESTATE", "proposed guardian conservator", []string{"conservator_estate", "guardian_person"}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			d, err := engine.Load("../../definitions/examples/" + tc.file + ".yaml")
			if err != nil {
				t.Fatal(err)
			}
			mustCommit(t, wp, manager, map[string]any{"type": "caseType.publish", "requestId": "pub-" + tc.file, "target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": tc.code}, "input": map[string]any{"definition": d}})
			sub := wp.packet(t, packet.Code)
			for i := range sub.Forms {
				if sub.Forms[i].Code == "GC-PETITION" {
					sub.Forms[i].Values["appointment_type"] = forms.Value{List: tc.selection}
				}
			}
			submitted := mustCommit(t, wp, filer, map[string]any{"type": "filing.submit", "requestId": "file-" + tc.file, "input": sub})
			target := map[string]string{"list": "filing-" + submitted["filingId"].(string)}
			_, id := clerk.command(map[string]any{"type": "filing.accept", "requestId": "pending-" + tc.file, "target": target})
			if ev := clerk.outcome(id); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "Assign a judicial officer") {
				t.Fatalf("pending assignment %v", ev)
			}
			mustCommit(t, wp, clerk, map[string]any{"type": "filing.assignJudge", "requestId": "assign-" + tc.file, "target": target, "input": map[string]string{"judgeId": configManager}})
			mustCommit(t, wp, clerk, map[string]any{"type": "filing.issue", "requestId": "issue-" + tc.file, "target": target})
			opened := mustCommit(t, wp, clerk, map[string]any{"type": "filing.accept", "requestId": "accept-" + tc.file, "target": target})
			caseID := opened["caseId"].(string)
			if !strings.HasPrefix(opened["caseNumber"].(string), tc.code+"-") {
				t.Fatal(opened)
			}
			var detail struct {
				CaseType, Judge   string
				DefinitionVersion int
				Parties           []struct{ Role string }
			}
			if code := clerk.do("GET", "/cases/"+caseID, "", nil, &detail); code != 200 || detail.DefinitionVersion != d.Version.Number || detail.CaseType != d.CaseType.Title || detail.Judge != "Daniel Whitfield" || !slices.ContainsFunc(detail.Parties, func(p struct{ Role string }) bool { return p.Role == tc.role }) {
				t.Fatalf("case %d %+v", code, detail)
			}
			var draft struct{ Values map[string]json.RawMessage }
			if code := clerk.do("GET", "/cases/"+caseID+"/order-draft?packet=GC-ORDER-PACKET", "", nil, &draft); code != 200 {
				t.Fatal(code)
			}
			var selected []string
			if err := json.Unmarshal(draft.Values["appointment_type"], &selected); err != nil || !slices.Equal(selected, tc.selection) {
				t.Fatalf("draft %v", draft)
			}
			// Check the document bytes themselves, including after a reassignment.
			var task struct {
				Items []struct{ Title, Kind, File string }
			}
			if code := clerk.do("GET", "/tasks/"+target["list"], "", nil, &task); code != 200 {
				t.Fatal(code)
			}
			mustCommit(t, wp, clerk, map[string]any{"type": "case.assignJudge", "requestId": "reassign-" + tc.file, "target": map[string]string{"list": caseID}, "input": map[string]string{"judgeId": celia}})
			found := false
			for _, item := range task.Items {
				if item.Kind != "issued" {
					continue
				}
				doc, err := forms.ReadCompleted(wp.get(t, rosaU, item.File))
				if err != nil {
					t.Fatal(err)
				}
				if doc.Name != "GC-ORDER" {
					continue
				}
				svg, _, err := doc.Render(wp.lib, nil)
				if err != nil || !strings.Contains(svg, "Daniel Whitfield") || strings.Contains(svg, "Celia Moreno") || !slices.Equal(doc.Values["appointment_type"].List, tc.selection) {
					t.Fatalf("issued order judge or appointment incorrect: %v %v", doc.Values, err)
				}
				found = true
			}
			if !found {
				t.Fatal("missing issued appointment order")
			}
			if tc.code != "GC-CONS-ESTATE" {
				return
			}
			sub = wp.packet(t, "GC-ACCOUNT-PACKET")
			for i := range sub.Forms {
				sub.Forms[i].Values["case_number"] = forms.Value{Text: opened["caseNumber"].(string)}
			}
			filed := mustCommit(t, wp, filer, map[string]any{"type": "filing.submit", "requestId": "account-file", "input": sub})
			target = map[string]string{"list": "filing-" + filed["filingId"].(string)}
			mustCommit(t, wp, clerk, map[string]any{"type": "filing.issue", "requestId": "account-issue", "target": target})
			if code := clerk.do("GET", "/tasks/"+target["list"], "", nil, &task); code != 200 {
				t.Fatal(code)
			}
			for _, item := range task.Items {
				if item.Kind != "issued" {
					continue
				}
				doc, err := forms.ReadCompleted(wp.get(t, rosaU, item.File))
				if err != nil {
					t.Fatal(err)
				}
				svg, _, err := doc.Render(wp.lib, nil)
				if err != nil || !strings.Contains(svg, "Celia Moreno") || strings.Contains(svg, "Daniel Whitfield") {
					t.Fatalf("account order judge %v %v", doc.Values, err)
				}
				return
			}
			t.Fatal("missing issued account order")
		})
	}
}

func TestCaseListFiltersBeforeLimit(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 23:30") }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	id, _ := accessCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO court_case(case_id,court_id,case_type_version_id,state,revision,opened_at,command_id)
 SELECT gen_random_uuid(),c.court_id,c.case_type_version_id,'closed',1,c.opened_at+interval '2 days',gen_random_uuid() FROM court_case c CROSS JOIN generate_series(1,10001) WHERE c.case_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	var lists []struct {
		ID    string
		Count int
	}
	if code := clerk.do("GET", "/case-lists", "", nil, &lists); code != 200 || len(lists) != 7 || lists[0].ID != "recent" || lists[0].Count != 10002 {
		t.Fatalf("no-fallback navigation %d %+v", code, lists)
	}
	var rows []struct{ ID, Filed string }
	for _, filter := range []string{"status=Pending", "filedTo=2027-03-01"} {
		if code := clerk.do("GET", "/case-lists/gc/cases?"+filter, "", nil, &rows); code != 200 || len(rows) != 1 || rows[0].ID != id || rows[0].Filed != "2027-03-01" {
			t.Fatalf("older matching case %d %+v", code, rows)
		}
	}
	if code := clerk.do("GET", "/case-lists/recent/cases", "", nil, &rows); code != 200 || len(rows) != 200 {
		t.Fatalf("limit %d %d", code, len(rows))
	}
}
