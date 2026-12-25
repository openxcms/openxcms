package dataarea

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/configarea"
	"openxcms/internal/reports"
)

// Apply permissions AFTER selecting the newest revision. Filtering the
// history first would resurrect grants the owner has revoked.
const latest = `SELECT DISTINCT ON(copy_id) copy_id::text AS id, revision, template, owner_id::text,
 name, initial_view, figures, charts, columns_shown, view_roles, edit_roles, listing_sql, backlinks, COALESCE(integration_id,'') AS integration
 FROM report_copy ORDER BY copy_id,revision DESC`

func scan(row pgx.Row) (Copy, error) {
	var c Copy
	err := row.Scan(&c.ID, &c.Revision, &c.Template, &c.ownerID, &c.Name, &c.Mode, &c.Figures, &c.Charts, &c.Columns, &c.ViewRoles, &c.EditRoles, &c.SQL, &c.Backlinks, &c.Integration)
	return c, err
}

func (s *Server) list(ctx context.Context, v configarea.Viewer) ([]Copy, error) {
	rows, err := s.pool.Query(ctx, "SELECT * FROM ("+latest+`) current_copies
  WHERE (owner_id=$1 OR view_roles && $2::text[] OR edit_roles && $2::text[])
    AND (integration='' OR EXISTS (SELECT FROM config_item WHERE item_id=integration AND kind='integration' AND retired_at IS NULL))
  ORDER BY lower(name), id`, v.UserID, v.Roles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Copy{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		if c.authorize(v) && reports.Known(c.Template) {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

type save struct {
	RequestID string `json:"requestId"`
	Revision  *int   `json:"revision"`
	Layout
}

func (s *Server) save(ctx context.Context, v configarea.Viewer, source string, clone bool, in save) (string, int) {
	if in.Revision == nil || *in.Revision < 0 || uuid.Validate(in.RequestID) != nil {
		return "", http.StatusBadRequest
	}
	in.Name = strings.TrimSpace(in.Name)
	// Preserve earlier request digests. An explicit empty list clears links,
	// whereas omitting the field inherits them.
	payload := []any{source, clone, in}
	if in.Backlinks != nil && len(in.Backlinks) == 0 {
		payload = append(payload, "clearBacklinks")
	}
	raw, _ := json.Marshal(payload)
	digest := sha256.Sum256(raw)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", http.StatusServiceUnavailable
	}
	defer tx.Rollback(ctx)
	// Serialize the permission check and append with changes to that copy.
	// The revision key and per-actor request key also guard concurrent inserts.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, source); err != nil {
		return "", http.StatusServiceUnavailable
	}
	var id string
	var prior []byte
	err = tx.QueryRow(ctx, `SELECT copy_id::text, request_digest FROM report_copy WHERE changed_by=$1 AND request_id=$2`, v.UserID, in.RequestID).Scan(&id, &prior)
	if err == nil {
		if !bytes.Equal(prior, digest[:]) {
			return "", http.StatusConflict
		}
		return id, http.StatusOK
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", http.StatusServiceUnavailable
	}
	c := Copy{Template: source}
	if reports.Known(source) {
		if !clone {
			return "", http.StatusForbidden
		}
		for _, cat := range s.catalog {
			for _, item := range cat.Items {
				if item.ID == source && strings.EqualFold(item.Label, in.Name) {
					return "", http.StatusBadRequest
				}
			}
		}
	} else {
		if uuid.Validate(source) != nil {
			return "", http.StatusNotFound
		}
		c, err = scan(tx.QueryRow(ctx, "SELECT * FROM ("+latest+") current_copies WHERE id=$1", source))
		if errors.Is(err, pgx.ErrNoRows) {
			return "", http.StatusNotFound
		}
		if err != nil {
			return "", http.StatusServiceUnavailable
		}
		if !c.authorize(v) {
			return "", http.StatusNotFound
		}
		if !clone {
			grantsChanged := !slices.Equal(c.ViewRoles, in.ViewRoles) || !slices.Equal(c.EditRoles, in.EditRoles)
			if !c.CanEdit || (!c.Owner && grantsChanged) {
				return "", http.StatusForbidden
			}
		}
		if clone && strings.EqualFold(c.Name, in.Name) {
			return "", http.StatusBadRequest
		}
	}
	if *in.Revision != c.Revision {
		return "", http.StatusConflict
	}
	if !reports.Known(source) && c.Integration != in.Integration {
		return "", http.StatusBadRequest
	}
	if in.Integration != "" {
		var active bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM config_item WHERE item_id=$1 AND kind='integration' AND retired_at IS NULL)`, in.Integration).Scan(&active)
		if err != nil {
			return "", http.StatusServiceUnavailable
		}
		if !active {
			return "", http.StatusBadRequest
		}
	}
	if in.SQL == nil {
		in.SQL = c.SQL
	}
	if in.Backlinks == nil {
		in.Backlinks = c.Backlinks
	}
	if in.Backlinks == nil {
		in.Backlinks = []string{}
	}
	if !s.catalog["en"].valid(c.Template, in.Layout) {
		return "", http.StatusBadRequest
	}
	if clone {
		c.ID = uuid.NewString()
		c.ownerID = v.UserID
		c.Revision = 0
	}
	tag, err := tx.Exec(ctx, `INSERT INTO report_copy(copy_id,revision,owner_id,template,name,initial_view,
 figures,charts,columns_shown,view_roles,edit_roles,changed_by,request_id,request_digest,listing_sql,backlinks,integration_id)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,COALESCE($15::text,''),$16,NULLIF($17,'')) ON CONFLICT DO NOTHING`,
		c.ID, c.Revision+1, c.ownerID, c.Template, in.Name, in.Mode, in.Figures, in.Charts, in.Columns, in.ViewRoles, in.EditRoles, v.UserID, in.RequestID, digest[:], in.SQL, in.Backlinks, in.Integration)
	if err != nil {
		return "", http.StatusServiceUnavailable
	}
	if tag.RowsAffected() != 1 {
		return "", http.StatusConflict
	}
	if tx.Commit(ctx) != nil {
		return "", http.StatusServiceUnavailable
	}
	return c.ID, http.StatusOK
}
