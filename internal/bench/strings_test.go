package bench

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/calendar"
	"openxcms/internal/forms"
)

// Values a person or a program might send that look right and are not.
func TestFieldText(t *testing.T) {
	id := "5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33"
	for _, tc := range []struct {
		name string
		f    Field
		in   any
		ok   bool
		want any
	}{
		{"bytes that are not text", f("t", "line"), "a\xffb", false, nil},
		{"a note keeps its line breaks", f("t", "text"), " one\n\ntwo ", true, "one\n\ntwo"},
		{"8000 characters of four bytes", f("t", "text"), strings.Repeat("𝔸", 8000), true, strings.Repeat("𝔸", 8000)},
		{"8001 characters", f("t", "text"), strings.Repeat("a", 8001), false, nil},
		{"spaces no keyboard types are trimmed", f("t", "line"), "\u00a0Dept 9\u2003", true, "Dept 9"},
		{"a time with a line break after it", f("d", "time"), "09:30\n", true, "09:30"},
		{"a time without its zero", f("d", "time"), "9:30", false, nil},
		{"digits of another script", f("d", "time"), "０９:30", false, nil},
		{"a leap day", f("d", "date"), "2028-02-29", true, "2028-02-29"},
		{"a leap day in a common year", f("d", "date"), "2027-02-29", false, nil},
		{"a person in capitals", f("p", "person"), strings.ToUpper(id), true, id},
		{"a person as a URN", f("p", "record"), "urn:uuid:" + id, true, id},
		{"a document outside the API", f("c", "document"), "/api/v1/cases/c1/documents/../../me", false, nil},
		{"a document with a query", f("c", "document"), "/api/v1/cases/c1/documents/0a1b?x=1", false, nil},
		{"a case number of 81 characters", f("c", "case"), strings.Repeat("1", 81), false, nil},
		{"a link with a space inside", f("u", "url"), "https://law.example.org/a b", false, nil},
		{"a link in capitals", f("u", "url"), "HTTPS://LAW.EXAMPLE.ORG/", true, "HTTPS://LAW.EXAMPLE.ORG/"},
		{"a link without a host", f("u", "url"), "https:///statutes", false, nil},
		{"a choice in capitals", pick("k", "low high"), "HIGH", false, nil},
		{"the largest whole number", f("n", "integer"), json.Number("2147483647"), true, int64(2147483647)},
		{"one more", f("n", "integer"), json.Number("2147483648"), false, nil},
		{"a fraction as text", f("n", "fraction"), "0.5", false, nil},
		{"a yes", f("b", "boolean"), true, true, true},
		{"forms keep their words", f("x", "forms"), []any{map[string]any{"a": "Ñ"}}, true, `[{"a":"Ñ"}]`},
		{"no forms", f("x", "forms"), []any{}, false, nil},
		{"eleven forms", f("x", "forms"), make([]any, 11), false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.f.value(tc.in)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Errorf("%v, %v", got, ok)
			}
		})
	}
}

func TestSmallTexts(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"every capital starts a word", column("aBCd"), "a_b_cd"},
		{"an accented capital is not one", column("caseÉtat"), "caseÉtat"},
		{"a doubled underscore", camel("due__on"), "dueOn"},
		{"a leading underscore", camel("_due_on"), "DueOn"},
		{"midnight", clock(time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC)), "00:05"},
		{"text of a record", text(record{"title": "Fictional"}, "title"), "Fictional"},
		{"a value that is not text", text(record{"title": 7}, "title"), ""},
		{"a negative number", itoa(-12), "-12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("a number that is a fraction reads as none", func(t *testing.T) {
		if number(record{"n": json.Number("2.5")}, "n") != 0 || number(record{"n": json.Number("60")}, "n") != 60 || number(record{"n": "60"}, "n") != 0 {
			t.Error("number")
		}
	})
	t.Run("a day that cannot be read is no day", func(t *testing.T) {
		if day(record{"on": "2027-02-30"}, "on") != nil || day(record{}, "on") != nil || day(record{"on": "2027-02-28"}, "on").String() != "2027-02-28" {
			t.Error("day")
		}
	})
	t.Run("new answers win over the kept ones", func(t *testing.T) {
		old := record{"forms": []any{"old"}}
		if a, b := string(answersOf(map[string]any{"forms": `["new"]`}, old)), string(answersOf(nil, old)); a != `["new"]` || b != `["old"]` {
			t.Error(a, b)
		}
	})
	t.Run("a kind and its fields by name", func(t *testing.T) {
		if k := kindOf("note"); k == nil || !k.has("caseId") || k.has("case_id") {
			t.Error("note")
		}
		if kindOf("Note") != nil {
			t.Error("a kind in capitals")
		}
	})
	t.Run("a problem says its code", func(t *testing.T) {
		if err := bad("badValue", "title"); !strings.Contains(err.Error(), "badValue") {
			t.Error(err)
		}
	})
}

// What a log may say about a failure: never the values of a private note.
func TestRedactKeepsNotesOutOfLogs(t *testing.T) {
	pg := &pgconn.PgError{Code: "23514", ConstraintName: "judge_note_check", Message: "bad row", Detail: "Failing row contains (Fictional secret)"}
	for name, err := range map[string]error{"the database's own error": pg, "an error around it": fmt.Errorf("save: %w", pg)} {
		t.Run(name, func(t *testing.T) {
			if got := redact(err); got != "database error 23514 judge_note_check" {
				t.Errorf("%q", got)
			}
		})
	}
	t.Run("any other error", func(t *testing.T) {
		if got := redact(errors.New("timeout")); got != "timeout" {
			t.Errorf("%q", got)
		}
	})
}

func TestHowLongAMatterWaited(t *testing.T) {
	q := &request{today: calendar.MustDate("2027-03-31")}
	for _, tc := range []struct {
		name, taken, decided string
		waited               int
		due                  string
		overdue              bool
	}{
		{"the last day is not late", "2027-01-30", "", 60, "2027-03-31", false},
		{"the day after is", "2027-01-29", "", 61, "2027-03-30", true},
		{"a decision stops the count", "2026-12-01", "2026-12-31", 30, "2027-01-30", false},
		{"across a leap day", "2028-02-01", "2028-04-02", 61, "2028-04-01", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := record{"takenOn": tc.taken, "decidedOn": tc.decided, "days": json.Number("60")}
			q.age([]record{m})
			if m["waited"] != tc.waited || fmt.Sprint(m["dueOn"]) != tc.due || m["overdue"] != tc.overdue {
				t.Errorf("%v %v %v", m["waited"], m["dueOn"], m["overdue"])
			}
		})
	}
}

// Rows as PostgreSQL writes them, as the page reads them.
func TestRecordText(t *testing.T) {
	got, err := toRecord([]byte(`{"note_id":"n","judge_id":"j","request_id":"r","start_time":"09:30:00","end_time":null,"amount_minor":9007199254740993,"body":"ñ"}`))
	if err != nil || len(got) != 4 || got["noteId"] != "n" || got["startTime"] != "09:30" || got["body"] != "ñ" || itoaAny(got["amountMinor"]) != "9007199254740993" {
		t.Errorf("%v %v", got, err)
	}
	if got, err := toRecord([]byte(`[1]`)); err == nil {
		t.Errorf("%v", got)
	}
	if ids := hearingIDs([]Hearing{{ID: "b"}, {ID: "a"}}); len(ids) != 2 || ids[0] != "b" || hearingIDs(nil) == nil {
		t.Errorf("%q", ids)
	}
}

func itoaAny(v any) string {
	if n, ok := v.(interface{ String() string }); ok {
		return n.String()
	}
	return ""
}

// The answers of an order, as the page sends them.
func TestOrderAnswers(t *testing.T) {
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := lib.Packet("GC-ORDER-PACKET")
	form := p.Forms[0].Form
	s := &Server{cfg: Config{Forms: lib}}
	for _, tc := range []struct {
		name, packet, answers string
		ok                    bool
	}{
		{"the order's form", "GC-ORDER-PACKET", `[{"code":"` + form + `"}]`, true},
		{"another form", "GC-ORDER-PACKET", `[{"code":"GC-PETITION"}]`, false},
		{"no form", "GC-ORDER-PACKET", `[]`, false},
		{"not a list", "GC-ORDER-PACKET", `{"code":"` + form + `"}`, false},
		{"broken JSON", "GC-ORDER-PACKET", `[{`, false},
		{"a packet that is no order", "GC-PETITION-PACKET", `[{"code":"` + form + `"}]`, false},
		{"a packet in small letters", "gc-order-packet", `[{"code":"` + form + `"}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub, got, err := s.order(tc.packet, []byte(tc.answers))
			if (err == nil) != tc.ok || sub.Packet != tc.packet || (tc.ok && got != p) {
				t.Errorf("%v %v", got, err)
			}
		})
	}
	if _, _, err := (&Server{}).order("GC-ORDER-PACKET", nil); err == nil || whole("3") != 0 || whole(3) != 3 {
		t.Error("an order without forms")
	}
}
