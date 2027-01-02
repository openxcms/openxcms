package devserver

import (
	"net/url"
	"strings"
	"testing"

	"openxcms/internal/devdata"
)

// The stand-in answers the newer screens as the API does: hearings by
// month, warrants and what is open before closing, parties in many cases,
// and what an examiner cleared.
func TestScreensOfTheStandIn(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)

	var month struct {
		Month, Week string
		Items       []map[string]any
	}
	if code := rosa.do("GET", "/hearing-week?month=2027-03-20", nil, &month); code != 200 || month.Month != "2027-03" || month.Week != "2027-03-01" || len(month.Items) < 4 {
		t.Errorf("month: %d %s %s, %d hearings", code, month.Month, month.Week, len(month.Items))
	}
	if code := rosa.do("GET", "/hearing-week?month=March", nil, nil); code != 400 {
		t.Errorf("a bad month answered %d", code)
	}

	var lists []struct {
		ID    string
		Count int
	}
	var frequent []map[string]any
	rosa.do("GET", "/party-lists", nil, &lists)
	rosa.do("GET", "/party-lists/frequent/parties", nil, &frequent)
	for _, l := range lists {
		if l.ID == "frequent" && (l.Count == 0 || len(frequent) == 0) {
			t.Errorf("in many cases: counted %d, listed %d", l.Count, len(frequent))
		}
	}

	seen := map[string]bool{}
	for _, c := range testData.Cases[:600] {
		var d struct {
			StandingOrders, Warrants, UnservedOrders, BeforeClosing []map[string]any
		}
		rosa.do("GET", "/cases/"+c.ID, nil, &d)
		for _, o := range d.StandingOrders {
			seen[o["kind"].(string)] = true
		}
		for _, o := range d.UnservedOrders {
			seen["unserved"] = o["served"] == nil
		}
		for _, b := range d.BeforeClosing {
			seen["open "+b["kind"].(string)] = true
		}
		if len(d.Warrants) > 0 && c.Practice != "criminal" {
			t.Errorf("a warrant in a %s case", c.Practice)
		}
	}
	for _, k := range []string{"Warrant", "Bond", "Protection order", "Letters", "unserved", "open Warrant", "open Bond"} {
		if !seen[k] {
			t.Errorf("no case shows %s: %v", k, seen)
		}
	}

	// By address: only for the clerk, and never someone at risk.
	risk := map[string]bool{}
	for _, c := range testData.Cases {
		for _, p := range c.Parties {
			if c.Confidential || len(exampleOrders(c, "-")) > 0 && exampleOrders(c, "-")[0]["kind"] == "Protection order" {
				risk[p.PartyID] = true
			}
		}
	}
	found := 0
	for _, p := range testData.Parties[:300] {
		q := "/search?kind=party&q=" + url.QueryEscape(devdata.AddressOf(p.ID, 0))
		var hits, none []searchResult
		rosa.do("GET", q, nil, &hits)
		celia.do("GET", q, nil, &none)
		if len(none) != 0 {
			t.Fatalf("a judge found %v by address", none)
		}
		for _, h := range hits {
			if risk[h.ID] {
				t.Errorf("%s is at risk and was found by address", h.ID)
			}
			found++
		}
	}
	if found == 0 {
		t.Error("no party found by address")
	}

	account := packetInput(t, "GC-ACCOUNT-PACKET", false)
	expect(t, "petition", celia.run("filing.submit", "petition", nil, packetInput(t, "GC-PETITION-PACKET", false)), "committed")
	expect(t, "open case", rosa.run("filing.accept", "open", map[string]string{"list": "w-1"}, nil), "committed")
	values := account["forms"].([]any)[0].(map[string]any)["values"].(map[string]any)
	values["case_number"] = "GC-2027-900001"
	values["beginning_balance"], values["receipts"], values["disbursements"], values["ending_balance"] = "10000", "100", "300", "9800"
	expect(t, "account", celia.run("filing.submit", "account", nil, account), "committed")
	on := map[string]string{"list": "w-2"}
	clear := func(reason string) map[string]any {
		return map[string]any{"concern": "paid_over_received", "reason": reason}
	}
	expect(t, "no reason", daniel.run("concern.clear", "c1", on, clear(" ")), "rejected", "why")
	expect(t, "too long", daniel.run("concern.clear", "c2", on, clear(strings.Repeat("x", 501))), "rejected", "500")
	expect(t, "own filing", celia.run("concern.clear", "c3", on, clear("Fictional.")), "rejected")
	expect(t, "clear", daniel.run("concern.clear", "c4", on, clear("Fictional: planned repair.")), "committed")
	var d struct{ Concerns, ClearedConcerns []map[string]any }
	rosa.do("GET", "/tasks/w-2", nil, &d)
	if len(d.Concerns) != 0 || len(d.ClearedConcerns) != 1 || d.ClearedConcerns[0]["by"] != "Daniel Whitfield" {
		t.Errorf("concerns %v, cleared %v", d.Concerns, d.ClearedConcerns)
	}
}
