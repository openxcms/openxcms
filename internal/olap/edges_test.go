package olap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"openxcms/internal/reports"
)

func fake(t *testing.T, answer http.HandlerFunc) *Reader {
	t.Helper()
	s := httptest.NewServer(answer)
	t.Cleanup(s.Close)
	r, err := NewReader(Config{URL: s.URL + "/analytics", User: "reader", Dev: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func row(cases int, filed, disposed [13]int) string {
	text := func(c [13]int) (out []string) {
		for _, n := range c {
			out = append(out, strconv.Itoa(n))
		}
		return
	}
	b, _ := json.Marshal(map[string]any{"practice": "tutela ñ", "cases": strconv.Itoa(cases), "filed": text(filed), "disposed": text(disposed)})
	return string(b) + "\n"
}

// A cohort's months must add up to its total, and no month may dispose of
// more cases than were filed in it.
func TestCohortsMustAddUp(t *testing.T) {
	now := time.Date(2027, 2, 28, 23, 59, 59, 999, time.UTC)
	for name, c := range map[string]struct {
		filed, disposed [13]int
		ok              bool
	}{
		"adds up":              {[13]int{0: 2, 11: 1, 12: 3}, [13]int{0: 1, 12: 1}, true},
		"total too high":       {[13]int{0: 2, 12: 3}, [13]int{}, false},
		"disposed not counted": {[13]int{0: 2, 12: 2}, [13]int{0: 1}, false},
		"more out than in":     {[13]int{0: 1, 1: 1, 12: 2}, [13]int{0: 2, 12: 2}, false},
	} {
		r := fake(t, func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query().Get("query"); !strings.Contains(q, "f.disposed_us < toInt64(") {
				t.Errorf("the cohort's end is not bound: %s", q)
			}
			_, _ = io.WriteString(w, row(3, c.filed, c.disposed))
		})
		got, err := r.Cohorts(context.Background(), map[string]int{"a": 1, "b": 1, "c": 1}, now, time.UTC)
		if (err == nil) != c.ok || (!c.ok && !errors.Is(err, ErrIncomplete)) || (c.ok && got["tutela ñ"][12] != reports.Counts{Filed: 3, Disposed: 1}) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

// An ID or revision that could break out of the request's table is refused
// before anything is sent.
func TestVisibleCasesAreChecked(t *testing.T) {
	sent := 0
	r := fake(t, func(http.ResponseWriter, *http.Request) { sent++ })
	for id, revision := range map[string]int{"a\tb": 1, "a\nb": 1, "a\rb": 1, `a\N`: 1, "ok": 0, "ñ": -1} {
		visible := map[string]int{id: revision}
		if _, err := r.Flow(context.Background(), visible, time.Now(), time.UTC); !errors.Is(err, ErrIncomplete) {
			t.Errorf("%q at %d: %v", id, revision, err)
		}
		if _, err := r.Calendar(context.Background(), "hearingDemand", visible, time.Now(), time.UTC); !errors.Is(err, ErrIncomplete) {
			t.Errorf("%q at %d, calendar: %v", id, revision, err)
		}
	}
	if _, err := r.Calendar(context.Background(), "caseload'; DROP", map[string]int{"a": 1}, time.Now(), time.UTC); !errors.Is(err, ErrIncomplete) {
		t.Errorf("a report that is no calendar: %v", err)
	}
	if sent != 0 {
		t.Errorf("%d requests were sent", sent)
	}
}

func TestCalendarQueries(t *testing.T) {
	for id, words := range map[string][]string{"hearingDemand": {"AS scheduled", "AS distinct_cases"}, "hearingOutcomes": {"AS held", "AS continued", "AS vacated", "'decided'"}} {
		n := len(reports.CalendarWindows(id, time.Now(), time.UTC))
		zeros := strings.TrimSuffix(strings.Repeat(`"0",`, n), ",")
		r := fake(t, func(w http.ResponseWriter, r *http.Request) {
			for _, word := range words {
				if !strings.Contains(r.URL.Query().Get("query"), word) {
					t.Errorf("%s does not ask for %s", id, word)
				}
			}
			_, _ = io.WriteString(w, `{"practice":"ñ","cases":"1","settings":"0","held":[`+zeros+`],"continued":[`+zeros+`],"vacated":[`+zeros+`],"scheduled":[`+zeros+`],"distinct_cases":[`+zeros+`]}`)
		})
		got, err := r.Calendar(context.Background(), id, map[string]int{"a": 1}, time.Now(), time.UTC)
		if err != nil || len(got["ñ"]) != n {
			t.Errorf("%s: %v %v", id, got, err)
		}
	}
}

// Whatever ClickHouse answers, the error says nothing it sent.
func TestAnswersThatAreNotResults(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"an exception with status 200": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-ClickHouse-Exception-Code", "241")
			_, _ = io.WriteString(w, "secreto")
		},
		"a redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/secreto", http.StatusFound) },
		"too long": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, strings.Repeat("secreto", 40<<10))
		},
		"cut off": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, "secreto")
		},
		"not JSON": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "secreto") },
	} {
		r := fake(t, answer)
		if _, err := r.Flow(context.Background(), map[string]int{"a": 1}, time.Now(), time.UTC); err == nil || strings.Contains(err.Error(), "secreto") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := r.c.post(context.Background(), "", nil, ""); err == nil && name != "not JSON" {
			t.Errorf("%s: accepted", name)
		}
		if err := r.c.exec(context.Background(), "DROP", nil); err == nil || strings.Contains(err.Error(), "secreto") {
			t.Errorf("%s, as a command: %v", name, err)
		}
	}
	r := fake(t, func(http.ResponseWriter, *http.Request) {})
	if err := r.c.exec(context.Background(), "DROP", nil); err != nil {
		t.Errorf("an empty answer to a command: %v", err)
	}
	r.c.endpoint = "http://127.0.0.1:1/"
	if _, err := r.c.post(context.Background(), "", nil, ""); err == nil || err.Error() != "ClickHouse unavailable" {
		t.Errorf("nothing listening: %v", err)
	}
	r.c.endpoint = "http://%zz/"
	if _, err := r.c.post(context.Background(), "", nil, ""); err == nil || strings.Contains(err.Error(), "zz") {
		t.Errorf("a bad address: %v", err)
	}
}
