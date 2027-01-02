package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/domain"
	"openxcms/internal/domain/civil"
	"openxcms/internal/domain/criminal"
	"openxcms/internal/domain/guardianship"
	"openxcms/internal/domain/standing"
	"openxcms/internal/engine"
)

// What each practice shows of a case, from what it stored: every state a
// record can be in, in order, by names in several alphabets.
func TestPracticeViews(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager))
	key := uuid.MustParse(caseID)
	day := func(s string) calendar.Date {
		if s == "" {
			return calendar.Date{}
		}
		d, err := calendar.ParseDate(s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	names := map[string]string{"p-1": "Ñandú, Zoë", "p-2": "Ñandú, Zoë", "p-3": "王小明", "p-4": "Åse \"Ø\" Lund"}
	name := func(k string) string { return names[k] }
	today := day("2027-02-01")

	tx, err := wp.primary.Pool.Begin(wp.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var event int64
	if err := tx.QueryRow(wp.ctx, `SELECT max(case_event_id) FROM case_event WHERE case_id = $1`, key).Scan(&event); err != nil {
		t.Fatal(err)
	}
	type saver interface {
		Save(context.Context, pgx.Tx, uuid.UUID, int64, engine.Record) error
	}
	save := func(s saver, id string, v any) {
		t.Helper()
		if err := s.Save(wp.ctx, tx, key, event, engine.Record{ID: id, Value: v}); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	view := func(practice string) map[string][]map[string]any {
		t.Helper()
		v, err := domain.View(wp.ctx, tx, practice, key, name, today)
		if err != nil {
			t.Fatalf("%s: %v", practice, err)
		}
		raw, _ := json.Marshal(v)
		out := map[string][]map[string]any{}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	column := func(rows []map[string]any, col string) string {
		var out []string
		for _, r := range rows {
			out = append(out, fmt.Sprint(r[col]))
		}
		return strings.Join(out, " | ")
	}
	is := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}

	if v := view("maritime"); len(v) != 0 {
		t.Errorf("a practice nobody has shows %v", v)
	}

	// Time excluded: still running, ended, voided (not shown), not begun.
	for _, p := range []criminal.Excluded{
		{ID: "x-3", Defendant: "p-3", FirstDay: day("2027-01-30"), Reason: "Competencia \"ñ\"", RequestedBy: "court", OrderedOn: today, Order: "d"},
		{ID: "x-1", Defendant: "p-1", FirstDay: day("2027-01-01"), LastDay: day("2027-01-01"), Reason: "一日", RequestedBy: "p-1", OrderedOn: today, Order: "d"},
		{ID: "x-2", Defendant: "p-1", FirstDay: day("2027-01-02"), LastDay: day("2027-01-09"), Reason: "x", RequestedBy: "p-1", OrderedOn: today, Order: "d", VoidedOn: today, VoidReason: "ñ"},
		{ID: "x-4", Defendant: "p-4", FirstDay: day("2027-03-01"), Reason: "x", RequestedBy: "court", OrderedOn: today, Order: "d"},
	} {
		save(criminal.ExcludedStore{}, p.ID, p)
	}
	for _, o := range []standing.Order{
		{ID: "o-1", Kind: "warrant", Participant: "p-3", Detail: "ñ", From: day("2027-01-01"), Until: day("2027-01-31")}, // over yesterday
		{ID: "o-2", Kind: "warrant", Participant: "p-3", Detail: "ñ", From: day("2027-01-01"), Until: today},             // its last day
		{ID: "o-3", Kind: "warrant", Participant: "p-4", Detail: "ñ", From: day("2027-01-01"), EndedOn: today, EndReason: "recalled"},
		{ID: "o-4", Kind: "protection_order", Participant: "p-1", Detail: "ñ", From: day("2027-01-01")},
	} {
		save(standing.Store{}, o.ID, o)
	}
	v := view("criminal")
	is("excluded days", column(v["excludedTime"], "days"), "1 | 3 | 0")
	is("excluded through", column(v["excludedTime"], "through"), "2027-01-01 | Still running | Still running")
	is("excluded reasons", column(v["excludedTime"], "reason"), "一日 | Competencia \"ñ\" | x")
	got := map[string]string{}
	for i, o := range v["standingOrders"] {
		got[o["id"].(string)] = fmt.Sprint(o["status"], " ", o["until"], " ", o["open"])
		if i > 0 && o["open"] == true && v["standingOrders"][i-1]["open"] == false {
			t.Error("an order in effect is listed after one that is over")
		}
	}
	for id, want := range map[string]string{"o-1": "Expired 2027-01-31 false", "o-2": "In effect 2027-02-01 true", "o-3": "Recalled 2027-02-01 false", "o-4": "Not served  true"} {
		is("order "+id, got[id], want)
	}

	// Two defendants of one name stay apart, each with their own service.
	for _, s := range []civil.Service{
		{ID: "p-1", Defendant: "p-1"},
		{ID: "p-2", Defendant: "p-2", ServedOn: day("2027-01-05"), Method: "by_mail", DefaultRequested: true},
		{ID: "p-3", Defendant: "p-3", ServedOn: day("2027-01-05"), Method: "personal", AnsweredOn: day("2027-01-20")},
		{ID: "p-4", Defendant: "p-4", ServedOn: day("2027-01-05"), Method: "personal", DefaultRequested: true, DefaultEnteredOn: today},
	} {
		save(civil.ServiceStore{}, s.ID, s)
	}
	states := map[string]int{}
	for _, r := range view("civil")["service"] {
		states[fmt.Sprint(r["defendant"], ": ", r["standing"], ", ", r["method"])]++
	}
	for _, want := range []string{"Ñandú, Zoë: Not served, ", "Ñandú, Zoë: Default requested, by mail", "王小明: Answered, personal", "Åse \"Ø\" Lund: In default, personal"} {
		if states[want] != 1 {
			t.Errorf("no %q in %v", want, states)
		}
	}

	// Appointments past, present, and to come, the oldest first; one that
	// gives no power is still shown.
	for _, a := range []guardianship.Appointment{
		{ID: "a-2", ProtectedPerson: "p-3", Fiduciaries: []string{"p-1", "p-4"}, Powers: []string{"sell_real_property", "make_gifts"}, From: day("2027-01-10"), Until: day("2027-02-02")},
		{ID: "a-3", ProtectedPerson: "p-3", Fiduciaries: []string{"p-4"}, From: day("2027-02-02")},
		{ID: "a-1", ProtectedPerson: "p-3", Fiduciaries: []string{"p-1"}, Powers: []string{"make_gifts"}, From: day("2026-01-10"), Until: day("2027-01-10")},
	} {
		save(guardianship.Store{}, a.ID, a)
	}
	rows := view("guardianship_conservatorship")["appointments"]
	is("standing", column(rows, "standing"), "Ended | In effect | Not yet in effect")
	is("until", column(rows, "until"), "2027-01-10 | 2027-02-02 | ")
	is("fiduciaries", column(rows, "fiduciaries"), "Ñandú, Zoë | Ñandú, Zoë, Åse \"Ø\" Lund | Åse \"Ø\" Lund")
	is("powers", column(rows, "powers"), "make gifts | sell real property, make gifts | ")
}
