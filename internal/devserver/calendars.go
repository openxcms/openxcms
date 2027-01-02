package devserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The preview calendars, narrowed as the API narrows its own: by judge,
// courtroom, and day.

// calendarRows are a preview calendar's hearings that match the request's
// filters. A hearing without a detail names no judge.
func (s *Server) calendarRows(r *http.Request, id string) []map[string]any {
	var rows []map[string]any
	_ = json.Unmarshal(s.cfg.Preview["/api/v1/calendars/"+id+"/settings"], &rows)
	q := r.URL.Query()
	return slices.DeleteFunc(rows, func(h map[string]any) bool {
		officer := ""
		if hr, ok := s.hearings[fmt.Sprint(h["id"])]; ok {
			officer, _ = hr.Values["officer"].(string)
		}
		day, _, _ := strings.Cut(fmt.Sprint(h["start"]), "T")
		return q.Get("judge") != "" && q.Get("judge") != officer || q.Get("courtroom") != "" && q.Get("courtroom") != h["courtroom"] ||
			q.Get("from") != "" && day < q.Get("from") || q.Get("to") != "" && day > q.Get("to")
	})
}

func calendarFilterError(r *http.Request) bool {
	for _, k := range []string{"from", "to"} {
		if v := r.URL.Query().Get(k); v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleCalendars(w http.ResponseWriter, r *http.Request) {
	if calendarFilterError(r) {
		fail(w, 400, "from and to must be dates, YYYY-MM-DD")
		return
	}
	var all []map[string]any
	_ = json.Unmarshal(s.cfg.Preview["/api/v1/calendars"], &all)
	out := []map[string]any{}
	for _, c := range all {
		if len(r.URL.Query()) > 0 {
			n := len(s.calendarRows(r, fmt.Sprint(c["id"])))
			if n == 0 {
				continue
			}
			c["count"] = n
		}
		out = append(out, c)
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleCalendarSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.cfg.Preview["/api/v1/calendars/"+r.PathValue("id")+"/settings"]; !ok {
		s.handlePreview(w, r)
		return
	}
	rows := s.calendarRows(r, r.PathValue("id"))
	if rows == nil {
		rows = []map[string]any{}
	}
	writeJSON(w, 200, rows)
}

func (s *Server) handleCalendarFilterOptions(w http.ResponseWriter, r *http.Request) {
	out := map[string][]string{"officer": {}, "courtroom": {}}
	for _, h := range s.hearings {
		for k := range out {
			if v, _ := h.Values[k].(string); v != "" && !slices.Contains(out[k], v) {
				out[k] = append(out[k], v)
			}
		}
	}
	for k := range out {
		slices.Sort(out[k])
	}
	writeJSON(w, 200, out)
}
