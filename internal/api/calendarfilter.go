package api

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// calendarFilters narrow the Hearings view's calendars to a judge, a
// courtroom, and the days they sit. A calendar has one of each.
type calendarFilters struct{ judge, courtroom, from, to string }

func parseCalendarFilters(q url.Values) (calendarFilters, bool) {
	f := calendarFilters{q.Get("judge"), q.Get("courtroom"), q.Get("from"), q.Get("to")}
	for _, d := range []string{f.from, f.to} {
		if _, err := time.Parse(time.DateOnly, d); d != "" && err != nil {
			return f, false
		}
	}
	return f, true
}

func (f calendarFilters) keep(judge, courtroom string, start time.Time) bool {
	day := start.Format(time.DateOnly)
	return (f.judge == "" || f.judge == judge) && (f.courtroom == "" || f.courtroom == courtroom) &&
		(f.from == "" || day >= f.from) && (f.to == "" || day <= f.to)
}

// handleCalendarFilterOptions lists the judges and courtrooms with a
// hearing the viewer may see.
func (s *Server) handleCalendarFilterOptions(w http.ResponseWriter, r *http.Request) {
	if !s.consistent(w, r) {
		return
	}
	opts := map[string][]string{"officer": {}, "courtroom": {}}
	if !s.fallbackJSON(w, r, &opts) {
		return
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if v.staff() {
		rows, err := s.cfg.Replica.Pool.Query(r.Context(), `SELECT DISTINCT cs.location, COALESCE(u.display_name, '')
			FROM calendar_session cs JOIN hearing h USING (session_id) JOIN court_case c ON c.case_id = h.case_id
			LEFT JOIN app_user u ON u.user_id = cs.judicial_officer WHERE `+visibleCases, v.args()...)
		if err == nil {
			err = forRows(rows, func(r pgx.Rows) error {
				var room, judge string
				if err := r.Scan(&room, &judge); err != nil {
					return err
				}
				for field, value := range map[string]string{"courtroom": room, "officer": judge} {
					if value != "" && !slices.Contains(opts[field], value) {
						opts[field] = append(opts[field], value)
					}
				}
				return nil
			})
		}
		if err != nil {
			s.readFailed(w, err)
			return
		}
	}
	for k := range opts {
		slices.Sort(opts[k])
	}
	writeJSON(w, http.StatusOK, opts)
}
