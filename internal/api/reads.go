package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The rest of the workspace's reads for records on the write path
// (roadmap step 4, ADR 0027): case filters and their options, search,
// record history, the hearing calendars, party detail, and deadlines. Each
// answer puts the write path's records first and the stand-in's after them.

func (s *Server) readRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/case-filter-options", s.handleCaseFilterOptions)
	s.mux.HandleFunc("GET "+b+"/search", s.handleSearch)
	s.mux.HandleFunc("GET "+b+"/cases/{id}/history", s.handleCaseHistory)
	s.mux.HandleFunc("GET "+b+"/hearings/{id}/history", s.handleHearingHistory)
	s.mux.HandleFunc("GET "+b+"/calendars", s.handleCalendars)
	s.mux.HandleFunc("GET "+b+"/calendar-filter-options", s.handleCalendarFilterOptions)
	s.mux.HandleFunc("GET "+b+"/calendars/{id}/settings", s.handleSettings)
	s.mux.HandleFunc("GET "+b+"/parties/{id}", s.handleParty)
	s.mux.HandleFunc("GET "+b+"/party-lists", s.handlePartyLists)
	s.mux.HandleFunc("GET "+b+"/party-lists/{id}/parties", s.handlePartyList)
	s.mux.HandleFunc("GET "+b+"/hearing-week", s.handleHearingWeek)
}

// caseFilters are the case lists' filters (the workspace's filter bar).
type caseFilters struct{ from, to, judge, county, status string }

func parseCaseFilters(w http.ResponseWriter, r *http.Request) (caseFilters, bool) {
	q := r.URL.Query()
	f := caseFilters{q.Get("filedFrom"), q.Get("filedTo"), q.Get("judge"), q.Get("county"), q.Get("status")}
	for _, d := range []string{f.from, f.to} {
		if _, err := time.Parse(time.DateOnly, d); d != "" && err != nil {
			fail(w, http.StatusBadRequest, "filing dates must use YYYY-MM-DD")
			return f, false
		}
	}
	return f, true
}

// fallbackJSON reads the stand-in's answer to the same request into out;
// it reports false when the stand-in answered with an error, which has
// then been passed on.
func (s *Server) fallbackJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	data, status, ok := s.fetchFallback(r)
	switch {
	case status == http.StatusServiceUnavailable && !ok:
		fail(w, status, "the data is not available; try again")
		return false
	case ok && status == http.StatusOK:
		_ = json.Unmarshal(data, out)
	case ok && status != http.StatusNotFound:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(data)
		return false
	}
	return true
}

func (s *Server) handleCaseFilterOptions(w http.ResponseWriter, r *http.Request) {
	if !s.consistent(w, r) {
		return
	}
	opts := map[string][]string{}
	if !s.fallbackJSON(w, r, &opts) {
		return
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	rows, err := s.cfg.Replica.Pool.Query(r.Context(), listRows+`SELECT DISTINCT judge,label FROM filtered`, (caseFilters{}).args(v)...)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var judge, label string
		if err := rows.Scan(&judge, &label); err != nil {
			s.readFailed(w, err)
			return
		}
		for field, value := range map[string]string{"judge": judge, "stateLabel": label} {
			if _, shown := opts[field]; (shown || s.proxy == nil) && value != "" && !slices.Contains(opts[field], value) {
				opts[field] = append(opts[field], value)
			}
		}
	}
	if err := rows.Err(); err != nil {
		s.readFailed(w, err)
		return
	}
	for k := range opts {
		slices.Sort(opts[k])
	}
	writeJSON(w, http.StatusOK, opts)
}

type searchResult struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	KindLabel string `json:"kindLabel"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle"`
	Icon      string `json:"icon"`
	CaseID    string `json:"caseId,omitempty"`
}

// searchLimit is how many results of the write path's records come first.
const searchLimit = 8

// handleSearch finds cases (by caption or number), parties (by name), and
// filings in the work queues (by receipt or caption) on the write path,
// each word a prefix of a word, before the stand-in's results.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	kind := r.URL.Query().Get("kind")
	out := []searchResult{}
	if q != "" && utf8.RuneCountInString(q) <= 200 && (kind == "" || kind == "case" || kind == "party" || kind == "task") {
		v, err := s.viewer(r.Context(), r)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		if out, err = s.search(r.Context(), v, kind, q); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	var more []searchResult
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	writeJSON(w, http.StatusOK, append(out, more...))
}

// wordsPattern makes a case-insensitive regular expression in which each
// word of q starts a word of the text, in any order.
func wordsPattern(q string) []string {
	var pats []string
	for _, word := range strings.Fields(strings.ToLower(q)) {
		var b strings.Builder
		for _, r := range word {
			if strings.ContainsRune(`\.^$*+?()[]{}|`, r) {
				b.WriteRune('\\')
			}
			b.WriteRune(r)
		}
		pats = append(pats, `(^|[^[:alnum:]])`+b.String())
	}
	return pats
}

func (s *Server) search(ctx context.Context, v viewer, kind, q string) ([]searchResult, error) {
	pats := wordsPattern(q)
	if len(pats) == 0 {
		return []searchResult{}, nil
	}
	db := s.cfg.Replica.Pool
	out := []searchResult{}
	// The longest word narrows the rows through the word indexes; every word
	// is then checked on what is left.
	longest := slices.MaxFunc(pats, func(a, b string) int { return utf8.RuneCountInString(a) - utf8.RuneCountInString(b) })
	args := append(v.args(), pats, searchLimit, strings.TrimSpace(q))
	named := append(slices.Clone(args), longest)
	if kind == "" || kind == "case" {
		rows, err := db.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE `+visibleCases+`
			AND (c.case_id IN (SELECT case_id FROM case_caption_current WHERE upper_inf(valid_during) AND lower(caption) ~ $7
					UNION SELECT case_id FROM case_number WHERE lower(number) ~ $7)
				AND lower(COALESCE(cap.caption, '') || ' ' || COALESCE(n.number, '')) ~ ALL($4::text[])
				-- or by a number from outside the court, such as a citation's, given in full
				OR c.case_id IN (SELECT x.case_id FROM case_type_version xt
						CROSS JOIN LATERAL jsonb_array_elements(CASE jsonb_typeof(xt.definition->'fields') WHEN 'array' THEN xt.definition->'fields' ELSE '[]' END) fd
						JOIN court_case x USING (case_type_version_id)
						WHERE fd->>'publicSearch' = 'true' AND upper(x.fields->>(fd->>'code')) = upper($6))
					AND `+notSealed+`)
			AND (`+notSealed+` OR upper(n.number) = upper($6))
			ORDER BY c.opened_at DESC LIMIT $5`, named...)
		if err != nil {
			return nil, err
		}
		cs, err := pgx.CollectRows(rows, scanCase)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			out = append(out, searchResult{Kind: "case", ID: c.ID, KindLabel: "Case", Title: c.Caption, Subtitle: c.Number + " · " + c.StateLabel, Icon: "folder", CaseID: c.ID})
		}
	}
	if kind == "" || kind == "party" {
		rows, err := db.Query(ctx, `SELECT DISTINCT ON (p.party_id) p.party_id::text, pn.full_name, COALESCE(n.number, ''), c.case_id::text
			FROM case_participation p JOIN party_name_current pn ON pn.party_id = p.party_id AND upper_inf(pn.valid_during)
			JOIN court_case c ON c.case_id = p.case_id
			LEFT JOIN filing f ON f.filing_id = c.filing_id LEFT JOIN case_number n ON n.case_id = c.case_id
			WHERE `+visibleCases+` AND `+notSealed+` AND lower(pn.full_name) ~ $7 AND lower(pn.full_name) ~ ALL($4::text[]) AND $6 <> ''
			ORDER BY p.party_id, c.opened_at DESC LIMIT $5`, named...)
		if err != nil {
			return nil, err
		}
		err = forRows(rows, func(r pgx.Rows) error {
			var id, name, number, caseID string
			if err := r.Scan(&id, &name, &number, &caseID); err != nil {
				return err
			}
			out = append(out, searchResult{Kind: "party", ID: id, KindLabel: "Party", Title: name, Subtitle: number, Icon: "person", CaseID: caseID})
			return nil
		})
		if err != nil {
			return nil, err
		}
		at, err := s.searchAddresses(ctx, v, q)
		if err != nil {
			return nil, err
		}
		out = append(out, at...)
	}
	if kind == "task" {
		rows, err := db.Query(ctx, `SELECT f.filing_id::text, f.caption, f.receipt_number FROM filing f
			WHERE f.status = 'received' AND `+visibleFilings+`
			AND (SELECT bool_and(lower(f.caption || ' ' || f.receipt_number) ~ q) FROM unnest($4::text[]) q) AND $6 <> ''
			AND filing_disclosure(f.filing_id, $1, $2, $3) <> 'sealed' 
			ORDER BY f.received_at DESC LIMIT $5`, args...)
		if err != nil {
			return nil, err
		}
		err = forRows(rows, func(r pgx.Rows) error {
			var id, caption, receipt string
			if err := r.Scan(&id, &caption, &receipt); err != nil {
				return err
			}
			out = append(out, searchResult{Kind: "task", ID: FilingTaskPrefix + id, KindLabel: "Filing", Title: caption, Subtitle: receipt, Icon: "inbox"})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func forRows(rows pgx.Rows, fn func(pgx.Rows) error) error {
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// historyItem is one change to a record, as the history panel reads it.
type historyItem struct {
	At   time.Time `json:"at"`
	User string    `json:"user"`
	What string    `json:"what"`
}

// courtEventLabels name the practice-neutral court events (ADR 0025, 0027).
var courtEventLabels = map[string]string{
	"docket.addEntry":   "Added a docket entry",
	"hearing.set":       "Set a hearing",
	"hearing.vacated":   "Vacated a hearing",
	"hearing.continued": "Continued a hearing",
	"hearing.held":      "Recorded the hearing as held",
	"hearing.decided":   "Recorded the hearing as held and the matter decided",
	"deadline.satisfy":  "Marked a deadline met",
	"deadline.extend":   "Extended a deadline",
	"deadline.remind":   "Sent a reminder of an overdue deadline",
}

// caseHistory lists a case's events, newest first: the case type's events
// by their names in the pinned definition, and the court events.
func (s *Server) caseHistory(ctx context.Context, caseID uuid.UUID, hearing string) ([]historyItem, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT e.occurred_at, COALESCE(u.display_name, ''), e.event_code,
		COALESCE((SELECT ev->>'name' FROM jsonb_array_elements(t.definition->'events') ev WHERE ev->>'code' = e.event_code), '')
		FROM case_event e JOIN case_type_version t USING (case_type_version_id) LEFT JOIN app_user u ON u.user_id::text = e.actor
		WHERE e.case_id = $1 AND ($2 = '' OR e.outcome->>'hearing' = $2 OR e.outcome->>'to' = $2)
		ORDER BY e.revision DESC`, caseID, hearing)
	if err != nil {
		return nil, err
	}
	out := []historyItem{}
	err = forRows(rows, func(r pgx.Rows) error {
		var h historyItem
		var code, name string
		if err := r.Scan(&h.At, &h.User, &code, &name); err != nil {
			return err
		}
		h.What = courtEventLabels[code]
		if hearing != "" && code == "hearing.continued" {
			h.What = "Continued a hearing to this one"
		}
		if h.What == "" {
			h.What = name
		}
		if h.What == "" {
			h.What = code
		}
		out = append(out, h)
		return nil
	})
	return out, err
}

func (s *Server) handleCaseHistory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such case")
		return
	}
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	level, err := s.caseDisclosure(ctx, v, id.String())
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if level == "hidden" {
		s.notFound(w, r, "no such case")
		return
	}
	if audited(level) && !s.auditRead(w, r, v, id.String(), "caseId", "history", id.String(), level) {
		return
	}
	hs, err := s.caseHistory(ctx, id, "")
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hs)
}

func (s *Server) handleHearingHistory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such hearing")
		return
	}
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var caseID uuid.UUID
	level := "hidden"
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT case_id FROM hearing WHERE hearing_id = $1`, id).Scan(&caseID)
	if err == nil {
		level, err = s.caseDisclosure(ctx, v, caseID.String())
	}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && level == "hidden" {
		s.notFound(w, r, "no such hearing")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	if audited(level) && !s.auditRead(w, r, v, caseID.String(), "caseId", "history", caseID.String(), level) {
		return
	}
	hs, err := s.caseHistory(ctx, caseID, id.String())
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hs)
}

// caseDeadlines lists a case's deadlines, soonest first; a deadline an
// extension superseded is left out.
func (s *Server) caseDeadlines(ctx context.Context, caseID uuid.UUID) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT deadline_id::text, rule, due::text, COALESCE(responsible_role, ''), COALESCE(responsible_participant, ''), status
		FROM deadline WHERE case_id = $1 AND status <> 'superseded' ORDER BY due, rule`, caseID)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	err = forRows(rows, func(r pgx.Rows) error {
		var id, rule, due, responsible, who, status string
		if err := r.Scan(&id, &rule, &due, &responsible, &who, &status); err != nil {
			return err
		}
		out = append(out, map[string]any{"id": id, "rule": rule, "ruleLabel": humanize(rule), "due": due, "responsible": humanize(responsible), "participant": who,
			"status": status, "statusLabel": map[string]string{"open": "Open", "satisfied": "Met"}[status]})
		return nil
	})
	return out, err
}

// humanize turns a code such as annual_accounting_due into "Annual accounting due".
func humanize(code string) string {
	t := strings.ReplaceAll(code, "_", " ")
	if t == "" {
		return t
	}
	_, n := utf8.DecodeRuneInString(t)
	return strings.ToUpper(t[:n]) + t[n:]
}

// sessionLabel names a calendar session: "Department 12 · Mon 22 Feb".
func sessionLabel(room string, start time.Time) string {
	return room + " · " + start.Format("Mon 2 Jan")
}

// handleCalendars lists the calendar sessions on the write path with the
// viewer's hearings in them, before the stand-in's calendars.
func (s *Server) handleCalendars(w http.ResponseWriter, r *http.Request) {
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	filters, ok := parseCalendarFilters(r.URL.Query())
	if !ok {
		fail(w, http.StatusBadRequest, "from and to must be dates, YYYY-MM-DD")
		return
	}
	out := []map[string]any{}
	if v.staff() {
		rows, err := s.cfg.Replica.Pool.Query(r.Context(), `SELECT cs.session_id::text, cs.location, cs.starts_at, ct.time_zone, COALESCE(u.display_name, ''),
			count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM hearing_outcome o WHERE o.hearing_id = h.hearing_id))
			FROM calendar_session cs JOIN court ct USING (court_id) JOIN hearing h USING (session_id) JOIN court_case c ON c.case_id = h.case_id
			LEFT JOIN filing f ON f.filing_id = c.filing_id LEFT JOIN app_user u ON u.user_id = cs.judicial_officer
			WHERE `+visibleCases+` GROUP BY cs.session_id, ct.time_zone, u.display_name ORDER BY cs.starts_at`, v.args()...)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		err = forRows(rows, func(r pgx.Rows) error {
			var id, room, zone, judge string
			var start time.Time
			var n int
			if err := r.Scan(&id, &room, &start, &zone, &judge, &n); err != nil {
				return err
			}
			if loc, err := time.LoadLocation(zone); err == nil {
				start = start.In(loc)
			}
			if len(out) == 200 || !filters.keep(judge, room, start) {
				return nil
			}
			out = append(out, map[string]any{"id": id, "label": sessionLabel(room, start), "count": n, "icon": "calendar"})
			return nil
		})
		if err != nil {
			s.readFailed(w, err)
			return
		}
	}
	var more []map[string]any
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	out = append(out, more...)
	writeJSON(w, http.StatusOK, out)
}

// handleSettings lists a session's hearings the viewer may see.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such calendar")
		return
	}
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var zone string
	if err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT ct.time_zone FROM calendar_session cs JOIN court ct USING (court_id) WHERE cs.session_id = $1`, id).Scan(&zone); errors.Is(err, pgx.ErrNoRows) {
		s.notFound(w, r, "no such calendar")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	loc, _ := time.LoadLocation(zone)
	hs, err := s.caseHearings(ctx, "cs.session_id = $1", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []map[string]any{}
	cases, err := s.casesByID(ctx, v, hs)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	for _, h := range hs {
		c, ok := cases[h["caseId"].(string)]
		if !ok {
			continue
		}
		start, _ := time.Parse(time.RFC3339, h["start"].(string))
		if loc != nil {
			start = start.In(loc)
		}
		day := "Morning"
		if start.Hour() >= 12 {
			day = "Afternoon"
		}
		h["caseCaption"], h["caseNumber"], h["day"], h["interpreterNeeded"], h["start"] = c.Caption, c.Number, day, false, start.Format(time.RFC3339)
		out = append(out, h)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleParty is a party on the write path: its name and its cases the
// viewer may see.
func (s *Server) handleParty(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such party")
		return
	}
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+`, p.role `+caseFrom+` JOIN case_participation p ON p.case_id = c.case_id
		WHERE p.party_id = $4 AND `+visibleCases+` ORDER BY c.opened_at DESC`, append(v.args(), id)...)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	cases := []map[string]any{}
	var latest string
	err = forRows(rows, func(r pgx.Rows) error {
		var c caseRow
		var role string
		if err := r.Scan(&c.ID, &c.Caption, &c.Number, &c.State, &c.StateLabel, &c.TypeLabel, &c.Practice, &c.Opened, &c.Confidential, &c.Filed, &c.Judge, &c.Disclosure, &role); err != nil {
			return err
		}
		c.mask()
		if latest == "" {
			latest = c.Number
		}
		cases = append(cases, map[string]any{"caseId": c.ID, "caption": c.Caption, "caseNumber": c.Number, "role": humanize(role), "stateLabel": c.StateLabel, "opened": c.Opened.Format(time.DateOnly)})
		return nil
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if len(cases) == 0 {
		s.notFound(w, r, "no such party")
		return
	}
	var name string
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT full_name FROM party_name_current WHERE party_id = $1 AND upper_inf(valid_during) ORDER BY name_type <> 'legal' LIMIT 1`, id).Scan(&name)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err)
		return
	}
	notes, err := s.recordNotes(ctx, v, "party", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	annotations, err := s.recordAnnotations(ctx, "party", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id.String(), "name": name, "caseCount": len(cases), "latestCase": latest, "cases": cases,
		"notes": notes, "annotations": annotations})
}

// weekStart is the first day of the week a calendar pane shows: the
// ?week= date as given, or else the Monday of now's week in loc.
func weekStart(r *http.Request, now time.Time, loc *time.Location) (time.Time, bool) {
	if w := r.URL.Query().Get("week"); w != "" {
		d, err := time.ParseInLocation(time.DateOnly, w, loc)
		return d, err == nil
	}
	n := now.In(loc)
	d := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)), true
}

// monthSpan is the month that holds a day, or now's: its first day and the
// first day of the next.
func monthSpan(given string, now time.Time, loc *time.Location) (from, to time.Time, ok bool) {
	d := now.In(loc)
	if given != "now" {
		var err error
		if d, err = time.ParseInLocation(time.DateOnly, given, loc); err != nil {
			return from, to, false
		}
	}
	from = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, loc)
	return from, from.AddDate(0, 1, 0), true
}

// handleHearingWeek is the Hearing week view's grid: the hearings of seven
// days from ?week= (or this week), or a month with ?month=, the viewer may see, the write path's
// first, then the stand-in's for the same week.
func (s *Server) handleHearingWeek(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	zone := "UTC"
	if err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT time_zone FROM court ORDER BY court_id LIMIT 1`).Scan(&zone); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err)
		return
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now
	if s.cfg.Now != nil {
		now = s.cfg.Now
	}
	from, ok := weekStart(r, now(), loc)
	to := from.AddDate(0, 0, 7)
	month := r.URL.Query().Get("month")
	if month != "" {
		from, to, ok = monthSpan(month, now(), loc)
	}
	if !ok {
		fail(w, http.StatusBadRequest, "week and month must be a date, YYYY-MM-DD")
		return
	}
	items := []map[string]any{}
	if v.staff() {
		span := "[" + from.Format(time.RFC3339) + "," + to.Format(time.RFC3339) + ")"
		hs, err := s.caseHearings(ctx, "cs.starts_at <@ $1::tstzrange", span)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		cases, err := s.casesByID(ctx, v, hs)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		for _, h := range hs {
			c, ok := cases[h["caseId"].(string)]
			if !ok {
				continue
			}
			h["caseCaption"], h["caseNumber"] = c.Caption, c.Number
			items = append(items, h)
		}
	}
	// The stand-in answers for the same week, whatever its own clock says.
	week := from.Format(time.DateOnly)
	fr := r.Clone(ctx)
	q := fr.URL.Query()
	out := map[string]any{"week": week}
	if month != "" {
		q.Set("month", week)
		out["month"] = week[:7]
	} else {
		q.Set("week", week)
	}
	fr.URL.RawQuery = q.Encode()
	var more struct {
		Items []map[string]any `json:"items"`
	}
	if !s.fallbackJSON(w, fr, &more) {
		return
	}
	items = append(items, more.Items...)
	out["items"] = items
	writeJSON(w, http.StatusOK, out)
}
