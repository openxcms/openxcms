package devserver

import "testing"

// A case's documents, as the judges' bench lists them (ADR 0065): each opens
// for the person it is listed for, and a confidential case is not there for
// someone who may not see it.
func TestCaseDocuments(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	id := ""
	for _, c := range testData.Cases {
		if c.Confidential {
			id = c.ID
			packet := packetInput(t, "FW-WAIVER-PACKET", false)
			packet["forms"].([]any)[0].(map[string]any)["values"].(map[string]any)["case_number"] = c.Number
			rosa.command("filing.submit", "doc-submit", nil, packet)
			break
		}
	}
	rosa.wait("submit", rosa.outcomeOf("doc-submit"))
	rosa.command("filing.issue", "doc-issue", map[string]string{"list": "w-1"}, nil)
	rosa.wait("issue", rosa.outcomeOf("doc-issue"))
	type listing struct {
		CaseNumber string
		LastEntry  int
		Documents  []struct{ Title, Href string }
	}
	var out listing
	if code := rosa.do("GET", "/cases/"+id+"/documents", nil, &out); code != 200 || out.CaseNumber == "" || out.LastEntry == 0 {
		t.Fatalf("HTTP %d %+v", code, out)
	}
	for _, d := range out.Documents {
		if code, _, _ := rosa.get(d.Href[len("/api/v1"):]); code != 200 {
			t.Errorf("%s: HTTP %d", d.Title, code)
		}
	}
	for _, path := range []string{id, "no-such-case"} {
		if code := daniel.do("GET", "/cases/"+path+"/documents", nil, nil); code != 404 {
			t.Errorf("%s: HTTP %d", path, code)
		}
	}
}
