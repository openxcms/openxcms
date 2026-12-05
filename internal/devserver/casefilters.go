package devserver

import (
	"iter"
	"maps"
	"net/http"
	"slices"
	"time"

	"openxcms/internal/devdata"
)

// listCases yields visible cases, newest first, with their initial filing date.
// In the generated fixture the initial filing and opening share a date.
func (s *Server) listCases(viewer string) iter.Seq2[devdata.Case, time.Time] {
	return func(yield func(devdata.Case, time.Time) bool) {
		for _, c := range s.cases.visible(viewer) {
			if !yield(c.asCase(), c.Filed) {
				return
			}
		}
		for _, c := range s.recordsFor(viewer).Cases {
			if !yield(c, c.Opened) {
				return
			}
		}
	}
}

type caseFilters struct {
	from, to, judge, county, status string
}

func (s *Server) caseFilters(w http.ResponseWriter, r *http.Request) (caseFilters, bool) {
	q := r.URL.Query()
	f := caseFilters{q.Get("filedFrom"), q.Get("filedTo"), q.Get("judge"), q.Get("county"), q.Get("status")}
	u := s.current(r)
	for param, field := range map[string]string{"filedFrom": "filed", "filedTo": "filed", "judge": "judge", "county": "county", "status": "stateLabel"} {
		if q.Get(param) != "" && !s.canViewField(u, "court_case", field) {
			fail(w, http.StatusForbidden, "your role cannot use this filter")
			return f, false
		}
	}
	for _, date := range []string{f.from, f.to} {
		if date != "" {
			if _, err := time.Parse(time.DateOnly, date); err != nil {
				fail(w, http.StatusBadRequest, "filing dates must use YYYY-MM-DD")
				return f, false
			}
		}
	}
	return f, true
}

func (f caseFilters) matches(c devdata.Case, filed time.Time) bool {
	if f.judge != "" && f.judge != c.Judge || f.county != "" && f.county != c.County || f.status != "" && f.status != c.State {
		return false
	}
	if f.from == "" && f.to == "" {
		return true
	}
	date := filed.Format(time.DateOnly)
	return (f.from == "" || date >= f.from) && (f.to == "" || date <= f.to)
}

func (s *Server) handleCaseFilterOptions(w http.ResponseWriter, r *http.Request) {
	judges, counties, states := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for c := range s.listCases(me(s, r)) {
		judges[c.Judge], counties[c.County], states[c.State] = true, true, true
	}
	u := s.current(r)
	options := map[string][]string{}
	for field, values := range map[string]map[string]bool{"judge": judges, "county": counties, "stateLabel": states} {
		if s.canViewField(u, "court_case", field) {
			delete(values, "")
			options[field] = append([]string{}, slices.Sorted(maps.Keys(values))...)
		}
	}
	writeJSON(w, http.StatusOK, options)
}
