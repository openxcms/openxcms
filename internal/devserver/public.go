package devserver

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"openxcms/internal/devdata"
	"openxcms/internal/plaintext"
)

// The public portal's API (schemas/public.openapi.yaml). It reads only the
// public projection (devdata.Public), never the session or the court's own
// records, so a record the policy does not publish answers 404 exactly as
// one that does not exist.

const (
	publicSuggestLimit  = 10
	publicResultsLimit  = 50
	publicAdvancedLimit = 100
	maxQuery            = 200
)

var publicKinds = []string{"case", "party", "hearing", "po"}

type publicResults struct {
	Total   int                 `json:"total"`
	Results []devdata.PublicHit `json:"results"`
}

func (s *Server) publicHandler() http.Handler {
	mux := http.NewServeMux()
	api := s.cfg.Base + "/api/v1/public/"
	if s.cfg.FormFinder != nil {
		mux.Handle("POST "+api+formFinderPath, s.cfg.FormFinder)
	}
	mux.HandleFunc("GET "+api+"search", s.handlePublicSearch)
	mux.HandleFunc("GET "+api+"search/advanced", s.handlePublicAdvanced)
	mux.HandleFunc("GET "+api+"counties", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, devdata.Counties) })
	mux.HandleFunc("GET "+api+"cases/{id}", func(w http.ResponseWriter, r *http.Request) {
		if c, ok := s.public.Case(r.PathValue("id")); ok {
			writeJSON(w, 200, c)
			return
		}
		fail(w, http.StatusNotFound, "not found")
	})
	mux.HandleFunc("GET "+api+"parties/{id}", func(w http.ResponseWriter, r *http.Request) {
		publicRecord(w, s.public.Parties[r.PathValue("id")])
	})
	mux.HandleFunc("GET "+api+"hearings/{id}", func(w http.ResponseWriter, r *http.Request) {
		publicRecord(w, s.public.Hearings[r.PathValue("id")])
	})
	mux.HandleFunc("GET "+api+"protective-orders/{number}", func(w http.ResponseWriter, r *http.Request) {
		publicRecord(w, s.public.Orders[strings.ToUpper(r.PathValue("number"))])
	})
	mux.HandleFunc(api, func(w http.ResponseWriter, r *http.Request) { fail(w, http.StatusNotFound, "not found") })
	return mux
}

func publicRecord[T any](w http.ResponseWriter, rec *T) {
	if rec == nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, 200, rec)
}

func query(r *http.Request, key string) string {
	return plaintext.Cut(strings.TrimSpace(r.URL.Query().Get(key)), maxQuery)
}

// handlePublicSearch answers the search box: ?q= with ?limit=suggest (a few
// suggestions on each keypress) or a results page.
func (s *Server) handlePublicSearch(w http.ResponseWriter, r *http.Request) {
	limit := publicResultsLimit
	if r.URL.Query().Get("limit") == "suggest" {
		limit = publicSuggestLimit
	}
	hits, total := s.public.Search(query(r, "q"), limit)
	writeJSON(w, 200, publicResults{Total: total, Results: hits})
}

func (s *Server) handlePublicAdvanced(w http.ResponseWriter, r *http.Request) {
	q := devdata.AdvancedQuery{Kind: query(r, "type"), Text: query(r, "q"), County: query(r, "county")}
	if q.Kind == "" {
		q.Kind = "case"
	}
	if !slices.Contains(publicKinds, q.Kind) {
		fail(w, http.StatusBadRequest, "type must be case, party, hearing, or po")
		return
	}
	if q.County != "" && !slices.Contains(devdata.Counties, q.County) {
		fail(w, http.StatusBadRequest, "unknown county")
		return
	}
	for key, dst := range map[string]*time.Time{"filedFrom": &q.From, "filedTo": &q.To} {
		if v := query(r, key); v != "" {
			d, err := time.ParseInLocation("2006-01-02", v, devdata.CourtZone)
			if err != nil {
				fail(w, http.StatusBadRequest, key+" must be a date (YYYY-MM-DD)")
				return
			}
			*dst = d
		}
	}
	if q.Text == "" && q.From.IsZero() && q.To.IsZero() && q.County == "" {
		fail(w, http.StatusBadRequest, "give search text, a filing date, or a county")
		return
	}
	hits, total := s.public.Advanced(q, publicAdvancedLimit)
	writeJSON(w, 200, publicResults{Total: total, Results: hits})
}
