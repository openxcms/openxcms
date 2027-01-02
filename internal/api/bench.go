package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/bench"
	"openxcms/internal/calendar"
)

// The judges' bench (ADR 0065, internal/bench) is served by the court's API
// with the judges' own annotation database. This file gives it what the
// court's record says, always as the person asking.

func (s *Server) benchRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/cases/{id}/documents", s.handleCaseDocuments)
	if s.cfg.Judges == nil {
		return
	}
	h := bench.New(bench.Config{DB: s.cfg.Judges, Court: benchCourt{s}, Forms: s.cfg.Forms, Base: b + "/bench", Log: s.cfg.Log})
	s.mux.Handle(b+"/bench", h)
	s.mux.Handle(b+"/bench/", h)
}

// benchCourt answers the bench from the replica, and in development from
// the stand-in for the cases only it has.
type benchCourt struct{ s *Server }

func (c benchCourt) Today(ctx context.Context) (calendar.Date, *time.Location, time.Time, error) {
	return c.s.courtToday(ctx, c.s.cfg.Replica.Pool)
}

func (c benchCourt) Me(r *http.Request) (bench.Person, error) {
	id := c.s.cfg.Auth.User(r)
	if id == "" {
		return bench.Person{}, nil
	}
	people, err := c.People(r.Context())
	if err != nil {
		return bench.Person{}, err
	}
	i := slices.IndexFunc(people, func(p bench.Person) bool { return p.ID == id })
	if i < 0 {
		return bench.Person{}, nil
	}
	return people[i], nil
}

// People are the court's active staff. A judge is whoever holds the role,
// directly or through a group.
func (c benchCourt) People(ctx context.Context) ([]bench.Person, error) {
	rows, err := c.s.cfg.Replica.Pool.Query(ctx, `SELECT u.user_id::text, u.display_name, u.role_title, COALESCE($1 = ANY(viewer_roles(u.user_id::text)), false) FROM app_user u
		WHERE `+activeStaff+` ORDER BY u.display_name, u.user_id`, bench.Role)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p bench.Person, err error) {
		return p, r.Scan(&p.ID, &p.Name, &p.Title, &p.Judge)
	})
}

// answer keeps a read's answer instead of sending it.
type answer struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header         { return a.header }
func (a *answer) WriteHeader(code int)        { a.code = code }
func (a *answer) Write(b []byte) (int, error) { return a.body.Write(b) }

// read answers one of the API's own reads as the person asking, under the
// same role rules as if the browser had asked.
func (c benchCourt) read(r *http.Request, path string, query url.Values, out any) (int, error) {
	in := r.Clone(r.Context())
	in.Method, in.Body, in.ContentLength = http.MethodGet, http.NoBody, 0
	in.URL = &url.URL{Path: c.s.cfg.Base + "/api/v1" + path, RawQuery: query.Encode()}
	in.Pattern = ""
	w := &answer{header: http.Header{}, code: http.StatusOK}
	if c.s.mayRead(w, in) {
		c.s.mux.ServeHTTP(w, in)
	}
	switch {
	case w.code == http.StatusOK:
		return w.code, json.Unmarshal(w.body.Bytes(), out)
	case w.code == http.StatusNotFound || w.code == http.StatusForbidden || w.code == http.StatusUnauthorized:
		return w.code, nil
	}
	return w.code, fmt.Errorf("the court's %s read answered %d", strings.SplitN(path, "/", 3)[1], w.code)
}

func (c benchCourt) Cases(r *http.Request, ids []string) (map[string]bench.Case, error) {
	ctx, out := r.Context(), map[string]bench.Case{}
	v, err := c.s.viewer(ctx, r)
	if err == nil && v.ID == "" { // the bench has already asked who this is
		err = errors.New("the session could not be read")
	}
	if err != nil || !v.staff() {
		return out, err
	}
	if c.s.cfg.EnforceRoles {
		held, err := access.Of(ctx, c.s.cfg.Replica.Pool, v.ID)
		if err != nil || !held.Reads("/api/v1/cases/x") {
			return out, err
		}
	}
	rows, err := c.s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id::text = ANY($4) AND `+visibleCases, append(v.args(), ids)...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanCase)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		out[x.ID] = bench.Case{ID: x.ID, Number: x.Number, Caption: x.Caption}
	}
	if c.s.cfg.Fallback == nil {
		return out, nil
	}
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		var d caseDocuments
		if code, err := c.read(r, "/cases/"+id+"/documents", nil, &d); err != nil {
			return nil, err
		} else if code == http.StatusOK {
			out[id] = bench.Case{ID: id, Number: d.CaseNumber, Caption: d.Caption}
		}
	}
	return out, nil
}

func (c benchCourt) Docket(r *http.Request, id string) (int, string, error) {
	if u, err := uuid.Parse(id); err == nil {
		v, err := c.s.viewer(r.Context(), r)
		if err != nil {
			return 0, "", err
		}
		level, err := c.s.caseDisclosure(r.Context(), v, id)
		if err != nil {
			return 0, "", err
		}
		if level != "hidden" {
			docket, err := c.s.caseDocket(r.Context(), v, u)
			if err != nil || len(docket) == 0 {
				return 0, "", err
			}
			last := docket[len(docket)-1]
			return last["number"].(int), last["entered"].(string), nil
		}
	}
	var d caseDocuments
	_, err := c.read(r, "/cases/"+id+"/documents", nil, &d)
	return d.LastEntry, d.LastEntered, err
}

func (c benchCourt) Hearings(r *http.Request, from, to calendar.Date) ([]bench.Hearing, error) {
	_, loc, _, err := c.Today(r.Context())
	if err != nil {
		return nil, err
	}
	out := []bench.Hearing{}
	for week := from; week.Before(to); week = week.AddDays(7) {
		var in struct {
			Items []bench.Hearing `json:"items"`
		}
		if _, err := c.read(r, "/hearing-week", url.Values{"week": {week.String()}}, &in); err != nil {
			return nil, err
		}
		for _, h := range in.Items {
			if on := calendar.In(h.Start, loc); !on.Before(from) && on.Before(to) {
				out = append(out, h)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b bench.Hearing) int {
		if n := a.Start.Compare(b.Start); n != 0 {
			return n
		}
		return strings.Compare(a.Courtroom+a.ID, b.Courtroom+b.ID)
	})
	return out, nil
}

// caseDocuments is what a case holds to read, with the last docket entry
// the viewer may see.
type caseDocuments struct {
	CaseID      string         `json:"caseId"`
	CaseNumber  string         `json:"caseNumber"`
	Caption     string         `json:"caption"`
	LastEntry   int            `json:"lastEntry"`
	LastEntered string         `json:"lastEntered"`
	Documents   []caseDocument `json:"documents"`
}

type caseDocument struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind: order (signed by a judge), form, or filing.
	Kind         string `json:"kind"`
	Entry        int    `json:"entry,omitempty"` // the docket entry, once there is one
	Date         string `json:"date"`
	MediaType    string `json:"mediaType"`
	Confidential bool   `json:"confidential"`
	Href         string `json:"href"`
}

// handleCaseDocuments lists a case's docketed documents and signed orders,
// newest first. A sealed case's caption is masked, as in every list, and
// opening a document is what makes an audit entry. A confidential document
// is listed for its filer, those who work confidential filings, and judges.
func (s *Server) handleCaseDocuments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such case")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	c, err := pgx.CollectExactlyOneRow(mustQuery(s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id = $4 AND `+visibleCases, append(v.args(), id)...)), scanCase)
	if errors.Is(err, pgx.ErrNoRows) {
		s.notFound(w, r, "no such case")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	out := caseDocuments{CaseID: c.ID, CaseNumber: c.Number, Caption: c.Caption, Documents: []caseDocument{}}
	docket, err := s.caseDocket(ctx, v, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if n := len(docket); n > 0 {
		out.LastEntry, _ = docket[n-1]["number"].(int)
		out.LastEntered, _ = docket[n-1]["entered"].(string)
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `WITH docs AS (
			SELECT de.document_version_id AS id, min(de.entry_number) AS entry, min(e.entered_at) AS at
			FROM docket_entry_document de JOIN docket_entry e USING (case_id, entry_number) WHERE de.case_id = $1 GROUP BY 1
			UNION ALL
			SELECT o.document_version_id, NULL, o.signed_at FROM court_order o WHERE o.case_id = $1
				AND NOT EXISTS (SELECT 1 FROM docket_entry_document de WHERE de.case_id = $1 AND de.document_version_id = o.document_version_id))
		SELECT d.id::text, COALESCE(o.title, f.title, v.file_name), CASE WHEN o.order_id IS NOT NULL THEN 'order' WHEN f.kind = 'form' THEN 'form' ELSE 'filing' END,
			COALESCE(d.entry, 0), d.at, v.media_type, COALESCE(o.confidential, f.confidential, false)
		FROM docs d JOIN document_version v ON v.document_version_id = d.id
		LEFT JOIN court_order o ON o.case_id = $1 AND o.document_version_id = d.id
		LEFT JOIN LATERAL (SELECT bool_or(fd.confidential) AS confidential, min(fd.title) AS title, min(fd.kind) AS kind, bool_or(fl.submitted_by::text = $2) AS mine
			FROM filing_document fd JOIN filing fl USING (filing_id) WHERE fd.document_version_id = d.id) f ON true
		WHERE $4 AND ($3 OR NOT COALESCE(o.confidential, f.confidential, false) OR COALESCE(f.mine, false))
		ORDER BY d.at DESC, d.entry DESC NULLS FIRST, d.id LIMIT 1000`,
		id, v.ID, v.seesRestricted("") || slices.Contains(v.Roles, bench.Role), v.staff())
	if err != nil {
		s.readFailed(w, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (d caseDocument, err error) {
		var at time.Time
		err = r.Scan(&d.ID, &d.Title, &d.Kind, &d.Entry, &at, &d.MediaType, &d.Confidential)
		d.Date, d.Href = at.Format(time.DateOnly), "/api/v1/cases/"+c.ID+"/documents/"+d.ID
		return d, err
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if c.Disclosure != levelSealed { // a sealed case's titles are only for its audited read
		out.Documents = append(out.Documents, list...)
	} else if len(list) > 0 && s.auditRead(w, r, v, c.ID, "caseId", "documents", c.ID, c.Disclosure) {
		out.Documents = append(out.Documents, list...)
	} else if len(list) > 0 {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
