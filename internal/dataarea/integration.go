package dataarea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/configarea"
	"openxcms/internal/reports"
)

// An integration's page (ADR 0053) shows and publishes three parts for one
// direction: its definition, the other party, and its schedule.

const (
	outgoing = "outgoing"
	incoming = "incoming"
)

// definition is a query for an outgoing integration, and the name of the
// process that consumes an incoming one.
type definition struct {
	Source  string `json:"source,omitempty"`
	SQL     string `json:"sql,omitempty"`
	Process string `json:"process,omitempty"`
}

// party is the recipient of an outgoing integration or the sender of an
// incoming one, and how the exchange travels. Credential names a secret in
// the secret store, never the secret.
type party struct {
	Organization string `json:"organization"`
	Contact      string `json:"contact"`
	Email        string `json:"email"`
	Mechanism    string `json:"mechanism"` // sftp, link (outgoing), or rest (incoming)
	Host         string `json:"host,omitempty"`
	Port         int    `json:"port,omitempty"`
	Path         string `json:"path,omitempty"`
	Username     string `json:"username,omitempty"`
	Credential   string `json:"credential,omitempty"`
	Endpoint     string `json:"endpoint,omitempty"`
	Auth         string `json:"auth,omitempty"`
	ExpiresHours int    `json:"expiresHours,omitempty"`
}

var (
	hostName   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	secretName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:-]{0,199}$`)
)

func text(s string, limit int, required bool) bool {
	return utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0 && (!required || strings.TrimSpace(s) != "")
}

// problem names the first field that is not acceptable, or "".
func (p party) problem(direction string) string {
	if !text(p.Organization, 200, true) {
		return "organization"
	}
	if !text(p.Contact, 200, false) {
		return "contact"
	}
	if p.Email != "" {
		if a, err := mail.ParseAddress(p.Email); err != nil || a.Address != p.Email || !text(p.Email, 254, true) {
			return "email"
		}
	}
	sftp := p.Mechanism == "sftp"
	link := p.Mechanism == "link" && direction == outgoing
	rest := p.Mechanism == "rest" && direction == incoming
	switch {
	case !sftp && !link && !rest:
		return "mechanism"
	case sftp && !hostName.MatchString(p.Host):
		return "host"
	case sftp && (p.Port < 1 || p.Port > 65535):
		return "port"
	case sftp && !text(p.Path, 500, true):
		return "path"
	case sftp && !text(p.Username, 100, true):
		return "username"
	case !link && !secretName.MatchString(p.Credential):
		return "credential"
	case link && p.Email == "":
		return "email"
	case link && (p.ExpiresHours < 1 || p.ExpiresHours > 720):
		return "expiresHours"
	}
	if rest {
		u, err := url.Parse(p.Endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !text(p.Endpoint, 500, true) {
			return "endpoint"
		}
		if !slices.Contains([]string{"oauth", "mtls", "key"}, p.Auth) {
			return "auth"
		}
	}
	// Nothing of the other mechanisms is kept.
	if !sftp && (p.Host+p.Path+p.Username != "" || p.Port != 0) || !rest && p.Endpoint+p.Auth != "" || link && p.Credential != "" || !link && p.ExpiresHours != 0 {
		return "mechanism"
	}
	return ""
}

func (s *Server) definitionProblem(ctx context.Context, d definition, direction string) (string, error) {
	if direction == incoming {
		if !text(d.Process, 200, true) || d.SQL+d.Source != "" {
			return "process", nil
		}
		return "", nil
	}
	if !isQuery(strings.TrimSpace(d.SQL)) || utf8.RuneCountInString(d.SQL) > maxSQL || strings.ContainsRune(d.SQL, 0) || d.Process != "" {
		return "sql", nil
	}
	known := reports.Known(d.Source)
	if !known {
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM editor_column WHERE relation_name=$1)`, d.Source).Scan(&known); err != nil {
			return "", err
		}
	}
	if !known {
		return "source", nil
	}
	return "", nil
}

type run struct {
	Due       time.Time `json:"due"`
	Attempt   int       `json:"attempt"`
	Started   time.Time `json:"started"`
	Finished  time.Time `json:"finished"`
	Succeeded bool      `json:"succeeded"`
	Records   int       `json:"records"`
	Problem   string    `json:"problem"`
	Simulated bool      `json:"simulated"`
}

type part struct {
	Revision  int             `json:"revision"`
	ChangedAt *time.Time      `json:"changedAt,omitempty"`
	Body      json.RawMessage `json:"body,omitempty"`
}

// integrationKnown checks that the integration exists in that direction. An
// extract saved on its own is outgoing, and must be one the viewer may
// open, or edit to change it.
func (s *Server) integrationKnown(ctx context.Context, v configarea.Viewer, id, direction string, change bool) (bool, error) {
	if uuid.Validate(id) == nil {
		c, err := scan(s.pool.QueryRow(ctx, "SELECT * FROM ("+latest+") current_copies WHERE id=$1", id))
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return err == nil && direction == outgoing && c.Integration != "" && c.authorize(v) && (c.CanEdit || !change), err
	}
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM config_item WHERE item_id=$1 AND kind='integration' AND retired_at IS NULL AND $2=ANY(directions))`, id, direction).Scan(&ok)
	return ok, err
}

// The most attempts one page shows.
const maxRuns = 400

func (s *Server) getIntegration(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	id, direction := r.PathValue("id"), r.PathValue("direction")
	ctx := r.Context()
	known, err := s.integrationKnown(ctx, v, id, direction, false)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if !known {
		w.WriteHeader(404)
		return
	}
	out := struct {
		Parts   map[string]part `json:"parts"`
		NextRun *time.Time      `json:"nextRun,omitempty"`
		Attempt int             `json:"attempt,omitempty"`
		Runs    []run           `json:"runs"`
	}{Parts: map[string]part{"definition": {}, "party": {}, "schedule": {}}, Runs: []run{}}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (part) part, revision, changed_at, body FROM integration_revision
 WHERE integration_id=$1 AND direction=$2 ORDER BY part, revision DESC`, id, direction)
	if err == nil {
		var name string
		var p part
		_, err = pgx.ForEachRow(rows, []any{&name, &p.Revision, &p.ChangedAt, &p.Body}, func() error {
			out.Parts[name] = p
			p = part{}
			return nil
		})
	}
	if err == nil {
		err = s.pool.QueryRow(ctx, `SELECT run_at, attempt FROM integration_next WHERE integration_id=$1 AND direction=$2 AND run_at IS NOT NULL`, id, direction).Scan(&out.NextRun, &out.Attempt)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
	}
	if err == nil {
		rows, err = s.pool.Query(ctx, `SELECT due, attempt, started_at, finished_at, succeeded, records, problem, simulated FROM integration_run
 WHERE integration_id=$1 AND direction=$2 ORDER BY due DESC, attempt DESC LIMIT $3`, id, direction, maxRuns)
	}
	if err == nil {
		out.Runs, err = pgx.AppendRows(out.Runs, rows, pgx.RowToStructByPos[run])
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	json.NewEncoder(w).Encode(out)
}

// publish adds a revision of one part. A new schedule replaces the time of
// the next run and any retry that was waiting.
func (s *Server) publish(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	id, direction, name := r.PathValue("id"), r.PathValue("direction"), r.PathValue("part")
	ctx := r.Context()
	refuse := func(field string) {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"field": field})
	}
	var in struct {
		Revision *int            `json:"revision"`
		Body     json.RawMessage `json:"body"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Revision == nil || *in.Revision < 0 {
		refuse("")
		return
	}
	known, err := s.integrationKnown(ctx, v, id, direction, true)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if !known {
		w.WriteHeader(404)
		return
	}
	body := json.NewDecoder(bytes.NewReader(in.Body))
	body.DisallowUnknownFields()
	var value any
	var bad string
	var plan RunSchedule
	switch name {
	case "definition":
		var d definition
		if uuid.Validate(id) == nil { // its definition is the saved extract
			w.WriteHeader(404)
			return
		}
		if err := body.Decode(&d); err != nil {
			refuse("")
			return
		}
		if bad, err = s.definitionProblem(ctx, d, direction); err != nil {
			w.WriteHeader(503)
			return
		}
		value = d
	case "party":
		var p party
		if err := body.Decode(&p); err != nil {
			refuse("")
			return
		}
		bad, value = p.problem(direction), p
	case "schedule":
		if err := body.Decode(&plan); err != nil {
			refuse("")
			return
		}
		bad, value = plan.problem(), plan
	default:
		w.WriteHeader(404)
		return
	}
	if bad != "" {
		refuse(bad)
		return
	}
	raw, _ := json.Marshal(value)
	now := time.Now()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO integration_revision SELECT $1::text,$2::text,$3::text,$4::integer+1,$5::jsonb,$6::uuid,$7::timestamptz
 WHERE $4::integer=coalesce((SELECT max(revision) FROM integration_revision WHERE integration_id=$1 AND direction=$2 AND part=$3),0) ON CONFLICT DO NOTHING`,
			id, direction, name, *in.Revision, raw, v.UserID, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errStale
		}
		if name == "schedule" {
			return setNext(ctx, tx, id, direction, plan, now, s.zone)
		}
		return nil
	})
	switch {
	case errors.Is(err, errStale):
		w.WriteHeader(409)
	case err != nil:
		w.WriteHeader(503)
	default:
		json.NewEncoder(w).Encode(*in.Revision + 1)
	}
}

var errStale = errors.New("someone else published first")
