package api

import (
	"net/http"

	"github.com/jackc/pgx/v5"
)

// FrequentFrom is the number of cases from which a party is listed as in
// many cases, such as a bank or a collection company.
const FrequentFrom = 3

const frequentList = "frequent"

// frequentParties is the parties in the most cases, of those the viewer may
// see. A sealed case is not counted: it would tell that it exists.
const frequentParties = `SELECT p.party_id, count(DISTINCT c.case_id) AS cases, max(c.opened_at) AS latest
	FROM case_participation p JOIN court_case c ON c.case_id = p.case_id
	WHERE ` + visibleCases + ` AND case_disclosure(c.case_id, $1, $2, $3) <> 'sealed'
	GROUP BY p.party_id HAVING count(DISTINCT c.case_id) >= $4`

// handlePartyLists adds the write path's parties in many cases to the
// stand-in's lists.
func (s *Server) handlePartyLists(w http.ResponseWriter, r *http.Request) {
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	lists := []map[string]any{}
	if !s.fallbackJSON(w, r, &lists) {
		return
	}
	var n int
	if v.staff() {
		if err := s.cfg.Replica.Pool.QueryRow(r.Context(), `SELECT count(*) FROM (`+frequentParties+`) f`, append(v.args(), FrequentFrom)...).Scan(&n); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	found := false
	for _, l := range lists {
		if l["id"] == frequentList {
			c, _ := l["count"].(float64)
			l["count"], found = int(c)+n, true
		}
	}
	if !found {
		lists = append(lists, map[string]any{"id": frequentList, "label": "In three or more cases", "icon": "folder", "count": n})
	}
	writeJSON(w, http.StatusOK, lists)
}

// handlePartyList is a list's parties. The write path adds those in many
// cases; the other lists are the stand-in's.
func (s *Server) handlePartyList(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") != frequentList {
		s.notFound(w, r, "no such list")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []map[string]any{}
	if v.staff() {
		rows, err := s.cfg.Replica.Pool.Query(r.Context(), `SELECT f.party_id::text, COALESCE(pn.full_name, ''), f.cases FROM (`+frequentParties+`) f
			LEFT JOIN party_name_current pn ON pn.party_id = f.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
			ORDER BY f.cases DESC, 2, 1 LIMIT 100`, append(v.args(), FrequentFrom)...)
		if err == nil {
			err = forRows(rows, func(r pgx.Rows) error {
				var id, name string
				var n int
				if err := r.Scan(&id, &name, &n); err != nil {
					return err
				}
				out = append(out, map[string]any{"id": id, "name": name, "caseCount": n})
				return nil
			})
		}
		if err != nil {
			s.readFailed(w, err)
			return
		}
	}
	more := []map[string]any{}
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	writeJSON(w, http.StatusOK, append(out, more...))
}
