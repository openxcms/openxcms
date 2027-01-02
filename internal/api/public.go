package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/plaintext"
)

// The public API (schemas/public.openapi.yaml, ADR 0016, ADR 0028). It
// reads the public projection (public_* tables) and nothing else: no
// session, no viewer, no court-record table. A record the policy does not
// publish answers 404 exactly as one that does not exist. In development
// the stand-in's fictional public records are merged in after the
// projection's (gateway.go); counties and protective orders are the
// stand-in's alone.

const (
	publicSuggestLimit  = 10
	publicResultsLimit  = 50
	publicAdvancedLimit = 100
	publicMaxQuery      = 200
	publicScan          = 500 // the most rows of one kind a search reads
)

type publicHit struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	CaseNumber string `json:"caseNumber,omitempty"`
	Caption    string `json:"caption,omitempty"`
	Type       string `json:"type,omitempty"`
	Status     string `json:"status,omitempty"`
	Date       string `json:"date,omitempty"`
	County     string `json:"county,omitempty"`
	Role       string `json:"role,omitempty"`
	More       int    `json:"more,omitempty"`
}

type publicResults struct {
	Total   int         `json:"total"`
	Results []publicHit `json:"results"`
}

// publicQuery is a search: text, and for advanced search a kind, a county,
// and a range of filing dates.
type publicQuery struct {
	kind, county string
	pats         []string
	from, to     *time.Time
}

func (s *Server) publicRoutes(b string) {
	p := b + "/public/"
	s.mux.HandleFunc("GET "+p+"search", s.handlePublicSearch)
	s.mux.HandleFunc("GET "+p+"search/advanced", s.handlePublicAdvanced)
	s.mux.HandleFunc("GET "+p+"cases/{id}", s.handlePublicCase)
	s.mux.HandleFunc("GET "+p+"parties/{id}", s.handlePublicParty)
	s.mux.HandleFunc("GET "+p+"hearings/{id}", s.handlePublicHearing)
}

// publicDB is the public role's pool, or the replica's without one.
func (s *Server) publicDB() *pgxpool.Pool {
	if s.cfg.Public != nil {
		return s.cfg.Public.Pool
	}
	return s.cfg.Replica.Pool
}

func publicText(r *http.Request, key string) string {
	return plaintext.Cut(strings.TrimSpace(r.URL.Query().Get(key)), publicMaxQuery)
}

func (s *Server) handlePublicSearch(w http.ResponseWriter, r *http.Request) {
	limit := publicResultsLimit
	if r.URL.Query().Get("limit") == "suggest" {
		limit = publicSuggestLimit
	}
	q := publicQuery{pats: wordsPattern(publicText(r, "q"))}
	if len(q.pats) == 0 {
		writeJSON(w, http.StatusOK, publicResults{Results: []publicHit{}})
		return
	}
	var hits []publicHit
	for _, kind := range []string{"case", "party", "hearing"} {
		q.kind = kind
		hs, err := s.publicSearch(r.Context(), q)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		hits = append(hits, hs...)
	}
	s.publicAnswer(w, r, hits, limit)
}

func (s *Server) handlePublicAdvanced(w http.ResponseWriter, r *http.Request) {
	q := publicQuery{kind: publicText(r, "type"), county: publicText(r, "county"), pats: wordsPattern(publicText(r, "q"))}
	if q.kind == "" {
		q.kind = "case"
	}
	if !slices.Contains([]string{"case", "party", "hearing", "po"}, q.kind) {
		fail(w, http.StatusBadRequest, "type must be case, party, hearing, or po")
		return
	}
	for key, dst := range map[string]**time.Time{"filedFrom": &q.from, "filedTo": &q.to} {
		if v := publicText(r, key); v != "" {
			d, err := time.Parse(time.DateOnly, v)
			if err != nil {
				fail(w, http.StatusBadRequest, key+" must be a date (YYYY-MM-DD)")
				return
			}
			*dst = &d
		}
	}
	if len(q.pats) == 0 && q.from == nil && q.to == nil && q.county == "" {
		fail(w, http.StatusBadRequest, "give search text, a filing date, or a county")
		return
	}
	var hits []publicHit
	if q.kind != "po" { // protective orders are not on the write path yet
		var err error
		if hits, err = s.publicSearch(r.Context(), q); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	s.publicAnswer(w, r, hits, publicAdvancedLimit)
}

// publicAnswer writes the projection's hits, then the stand-in's, up to
// the limit, with the total of both.
func (s *Server) publicAnswer(w http.ResponseWriter, r *http.Request, hits []publicHit, limit int) {
	out := publicResults{Total: len(hits), Results: hits}
	data, status, ok := s.fetchFallback(r)
	if status == http.StatusServiceUnavailable && !ok {
		fail(w, status, "the data is not available; try again") // not a shorter list
		return
	}
	if ok {
		var more publicResults
		if status != http.StatusOK { // the stand-in rejected the query (such as an unknown county)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write(data)
			return
		}
		if json.Unmarshal(data, &more) == nil {
			out.Total += more.Total
			out.Results = append(out.Results, more.Results...)
		}
	}
	if out.Results == nil {
		out.Results = []publicHit{}
	}
	if len(out.Results) > limit {
		out.Results = out.Results[:limit]
	}
	writeJSON(w, http.StatusOK, out)
}

// caseFilter is the SQL condition on public_case c for a query's county
// and filing dates ($2, $3, $4).
const caseFilter = `($2 = '' OR c.county = $2) AND ($3::date IS NULL OR c.filed >= $3) AND ($4::date IS NULL OR c.filed <= $4)`

// publicSearch reads one kind of hit from the projection. Every table it
// names starts with public_ (TestPublicReadsOnlyTheProjection).
func (s *Server) publicSearch(ctx context.Context, q publicQuery) ([]publicHit, error) {
	db := s.publicDB()
	args := []any{q.pats, q.county, q.from, q.to, publicScan}
	var rows pgx.Rows
	var err error
	switch q.kind {
	case "case":
		rows, err = db.Query(ctx, `SELECT 'case', c.case_id::text, c.caption, c.number, '', c.type, c.status, c.filed::text, c.county, '', 0
			FROM public_case c WHERE (SELECT COALESCE(bool_and(c.words ~ p), true) FROM unnest($1::text[]) p) AND `+caseFilter+`
			ORDER BY c.filed DESC, c.number LIMIT $5`, args...)
	case "party":
		rows, err = db.Query(ctx, `SELECT 'party', x.party_id::text, x.name, x.number, '', '', '', x.filed::text, x.county, x.role, x.n - 1
			FROM (SELECT DISTINCT ON (p.party_id) p.party_id, p.name, c.number, c.filed, c.county, p.role,
				count(*) OVER (PARTITION BY p.party_id) AS n
				FROM public_party p JOIN public_case c USING (case_id)
				WHERE (SELECT COALESCE(bool_and(lower(p.name) ~ q), true) FROM unnest($1::text[]) q) AND `+caseFilter+`
				ORDER BY p.party_id, c.filed DESC) x
			ORDER BY x.name LIMIT $5`, args...)
	case "hearing":
		rows, err = db.Query(ctx, `SELECT 'hearing', h.hearing_id::text, h.type, c.number, c.caption, '', h.status,
				to_char(h.starts_at AT TIME ZONE h.time_zone, 'YYYY-MM-DD"T"HH24:MI:SS') || h.time_zone, c.county, '', 0
			FROM public_hearing h JOIN public_case c USING (case_id)
			WHERE (SELECT COALESCE(bool_and(lower(h.type || ' ' || c.words) ~ q), true) FROM unnest($1::text[]) q) AND `+caseFilter+`
			ORDER BY h.starts_at DESC LIMIT $5`, args...)
	default:
		return nil, errors.New("unknown kind")
	}
	if err != nil {
		return nil, err
	}
	hits, err := pgx.CollectRows(rows, pgx.RowToStructByPos[publicHit])
	for i := range hits {
		if hits[i].Kind == "hearing" {
			hits[i].Date = zoned(hits[i].Date)
		}
	}
	return hits, err
}

// zoned turns "2027-03-04T09:00:00America/Chicago" (local time and zone
// name) into RFC 3339 in that zone.
func zoned(s string) string {
	if len(s) < 19 {
		return s
	}
	loc, err := time.LoadLocation(s[19:])
	if err != nil {
		return s
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", s[:19], loc)
	if err != nil {
		return s
	}
	return t.Format(time.RFC3339)
}

type publicHearing struct {
	ID          string `json:"id"`
	CaseID      string `json:"caseId"`
	CaseNumber  string `json:"caseNumber"`
	CaseCaption string `json:"caseCaption"`
	Type        string `json:"type"`
	Start       string `json:"start"`
	Courtroom   string `json:"courtroom"`
	Judge       string `json:"judge"`
	Status      string `json:"status"`
	County      string `json:"county"`
}

const publicHearingColumns = `h.hearing_id::text, c.case_id::text, c.number, c.caption, h.type,
	to_char(h.starts_at AT TIME ZONE h.time_zone, 'YYYY-MM-DD"T"HH24:MI:SS') || h.time_zone, h.courtroom, h.judge, h.status, c.county
	FROM public_hearing h JOIN public_case c USING (case_id)`

func scanPublicHearing(r pgx.CollectableRow) (publicHearing, error) {
	h, err := pgx.RowToStructByPos[publicHearing](r)
	h.Start = zoned(h.Start)
	return h, err
}

func (s *Server) handlePublicCase(w http.ResponseWriter, r *http.Request) {
	ctx, db, id := r.Context(), s.publicDB(), r.PathValue("id")
	var c struct {
		ID       string              `json:"id"`
		Number   string              `json:"number"`
		Caption  string              `json:"caption"`
		Type     string              `json:"type"`
		Status   string              `json:"status"`
		Filed    string              `json:"filed"`
		County   string              `json:"county"`
		Judge    string              `json:"judge"`
		Parties  []map[string]string `json:"parties"`
		Hearings []publicHearing     `json:"hearings"`
		Docket   []map[string]any    `json:"docket"`
	}
	err := db.QueryRow(ctx, `SELECT case_id::text, number, caption, type, status, filed::text, county, judge FROM public_case WHERE case_id = as_id($1)`, id).
		Scan(&c.ID, &c.Number, &c.Caption, &c.Type, &c.Status, &c.Filed, &c.County, &c.Judge)
	if errors.Is(err, pgx.ErrNoRows) {
		s.notFound(w, r, "not found")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	rows, err := db.Query(ctx, `SELECT party_id::text, name, role FROM public_party WHERE case_id = as_id($1) ORDER BY role, name`, id)
	if err == nil {
		c.Parties, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]string, error) {
			var pid, name, role string
			err := r.Scan(&pid, &name, &role)
			return map[string]string{"partyId": pid, "name": name, "role": role}, err
		})
	}
	if err == nil {
		rows, err = db.Query(ctx, `SELECT `+publicHearingColumns+` WHERE c.case_id = as_id($1) ORDER BY h.starts_at`, id)
		if err == nil {
			c.Hearings, err = pgx.CollectRows(rows, scanPublicHearing)
		}
	}
	if err == nil {
		rows, err = db.Query(ctx, `SELECT number, entered::text, text FROM public_docket WHERE case_id = as_id($1) ORDER BY number`, id)
		if err == nil {
			c.Docket, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
				var n int
				var date, text string
				err := r.Scan(&n, &date, &text)
				return map[string]any{"number": n, "date": date, "text": text}, err
			})
		}
	}
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handlePublicParty(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	rows, err := s.publicDB().Query(ctx, `SELECT p.name, c.case_id::text, c.number, c.caption, p.role, c.status, c.filed::text, c.county
		FROM public_party p JOIN public_case c USING (case_id) WHERE p.party_id = as_id($1) ORDER BY c.filed DESC, c.number`, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var name string
	cases, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]string, error) {
		var caseID, number, caption, role, status, filed, county string
		err := r.Scan(&name, &caseID, &number, &caption, &role, &status, &filed, &county)
		return map[string]string{"caseId": caseID, "number": number, "caption": caption, "role": role, "status": status, "filed": filed, "county": county}, err
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if len(cases) == 0 {
		s.notFound(w, r, "not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "cases": cases})
}

func (s *Server) handlePublicHearing(w http.ResponseWriter, r *http.Request) {
	h, err := pgx.CollectExactlyOneRow(mustQuery(s.publicDB().Query(r.Context(), `SELECT `+publicHearingColumns+` WHERE h.hearing_id = as_id($1)`, r.PathValue("id"))), scanPublicHearing)
	if errors.Is(err, pgx.ErrNoRows) {
		s.notFound(w, r, "not found")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}
