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
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/configarea"
	"openxcms/internal/reports"
)

// Apply permissions AFTER selecting the newest revision. Filtering the
// history first would resurrect grants the owner has revoked.
const latest = `SELECT DISTINCT ON(copy_id) copy_id::text AS id, revision, template, owner_id::text,
 name, initial_view, figures, charts, columns_shown, view_roles, edit_roles, listing_sql, backlinks, CASE WHEN standalone THEN '@custom' ELSE COALESCE(integration_id,'') END AS integration,
 CASE WHEN method IS NOT NULL THEN json_build_object('frequency',frequency,'method',method,'at',at_local,'weekday',weekday,'ordinal',ordinal) END,
 next_run,last_sent,retry_at
 FROM report_copy LEFT JOIN data_schedule USING(copy_id,revision) ORDER BY copy_id,revision DESC`

func scan(row pgx.Row) (Copy, error) {
	var c Copy
	err := row.Scan(c.destinations()...)
	return c, err
}

func (c *Copy) destinations() []any {
	return []any{&c.ID, &c.Revision, &c.Template, &c.ownerID, &c.Name, &c.Mode, &c.Figures, &c.Charts, &c.Columns, &c.ViewRoles, &c.EditRoles, &c.SQL, &c.Backlinks, &c.Integration, &c.Schedule, &c.NextRun, &c.LastSent, &c.RetryAt}
}

// originalID is where the published changes to a built-in report are kept: in
// report_copy, under an ID made from the report's own.
func originalID(template string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("openxcms:report:"+template)).String()
}

func originalIDs() []string {
	ids := []string{}
	for _, id := range reports.IDs {
		ids = append(ids, originalID(id))
	}
	return ids
}

// originals are the built-in reports a System Admin has changed, which every
// viewer of the binder opens in place of the standard ones.
func (s *Server) originals(ctx context.Context) ([]Copy, error) {
	rows, err := s.pool.Query(ctx, "SELECT * FROM ("+latest+") current_copies WHERE id=ANY($1) ORDER BY template", originalIDs())
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Copy, error) { return scan(row) })
	for i := range out {
		out[i].ID, out[i].CanEdit = out[i].Template, true
	}
	return out, err
}

func (s *Server) list(ctx context.Context, v configarea.Viewer) ([]Copy, error) {
	rows, err := s.pool.Query(ctx, `SELECT current_copies.*,
  (SELECT max(sent_at) FROM data_link WHERE copy_id=current_copies.id::uuid AND revision=current_copies.revision AND user_id=$1::text::uuid)
  FROM (`+latest+`) current_copies
  WHERE (owner_id=$1 OR view_roles && $2::text[] OR edit_roles && $2::text[])
    AND (integration IN ('','@custom') OR EXISTS (SELECT FROM config_item WHERE item_id=integration AND kind='integration' AND retired_at IS NULL))
  ORDER BY lower(name), id`, v.UserID, v.Roles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Copy{}
	for rows.Next() {
		var c Copy
		err := rows.Scan(append(c.destinations(), &c.Delivered)...)
		if err != nil {
			return nil, err
		}
		if c.authorize(v) && reports.Known(c.Template) && c.ID != originalID(c.Template) {
			if c.Schedule != nil && !c.Owner {
				c.CanEdit = false
			}
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

type save struct {
	AdminCreate bool      `json:"adminCreate,omitempty"`
	Schedule    *Schedule `json:"schedule,omitempty"`
	RequestID   string    `json:"requestId"`
	Revision    *int      `json:"revision"`
	Layout
}

func (s *Server) save(ctx context.Context, v configarea.Viewer, source string, clone bool, in save) (string, int) {
	if in.Revision == nil || *in.Revision < 0 || uuid.Validate(in.RequestID) != nil {
		return "", http.StatusBadRequest
	}
	if in.AdminCreate && (!clone || !reports.Known(source)) {
		return "", http.StatusBadRequest
	}
	if in.Schedule != nil && (!in.Schedule.valid() || !s.enabled(in.Schedule.Method)) {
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
		// A new report starts from the standard one, at revision 0.
		if !clone || *in.Revision > 0 {
			c, err = scan(tx.QueryRow(ctx, "SELECT * FROM ("+latest+") current_copies WHERE id=$1", originalID(source)))
			if errors.Is(err, pgx.ErrNoRows) {
				c, err = Copy{ID: originalID(source), Template: source, ownerID: v.UserID}, nil
			}
			if err != nil {
				return "", http.StatusServiceUnavailable
			}
		}
		if !clone {
			// The original keeps its name and is open to every admin.
			if in.Schedule != nil || in.Integration != "" || len(in.ViewRoles)+len(in.EditRoles) > 0 {
				return "", http.StatusBadRequest
			}
			for _, item := range s.catalog["en"].Items {
				if item.ID == source {
					in.Name = item.Label
				}
			}
		}
		for _, cat := range s.catalog {
			for _, item := range cat.Items {
				if clone && item.ID == source && strings.EqualFold(item.Label, in.Name) {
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
		if !c.authorize(v) || c.ID == originalID(c.Template) {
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
	if !clone && (c.Schedule != nil || in.Schedule != nil) && !c.Owner {
		return "", http.StatusForbidden
	}
	if in.Integration != "" && in.Integration != "@custom" {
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
 figures,charts,columns_shown,view_roles,edit_roles,changed_by,request_id,request_digest,listing_sql,backlinks,integration_id,standalone)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,COALESCE($15::text,''),$16,NULLIF(NULLIF($17,''),'@custom'),$17='@custom') ON CONFLICT DO NOTHING`,
		c.ID, c.Revision+1, c.ownerID, c.Template, in.Name, in.Mode, in.Figures, in.Charts, in.Columns, in.ViewRoles, in.EditRoles, v.UserID, in.RequestID, digest[:], in.SQL, in.Backlinks, in.Integration)
	if err != nil {
		return "", http.StatusServiceUnavailable
	}
	if tag.RowsAffected() != 1 {
		return "", http.StatusConflict
	}
	if in.Schedule != nil {
		loc, err := time.LoadLocation(s.catalog["en"].Zone)
		if err != nil {
			return "", http.StatusServiceUnavailable
		}
		plan := in.Schedule
		due := plan.next(time.Now(), loc)
		_, err = tx.Exec(ctx, `INSERT INTO data_schedule(copy_id,revision,method,frequency,at_local,weekday,ordinal,next_run)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, c.ID, c.Revision+1, plan.Method, plan.Frequency, plan.At, plan.Weekday, plan.Ordinal, due)
		if err != nil {
			return "", http.StatusServiceUnavailable
		}
	}
	if tx.Commit(ctx) != nil {
		return "", http.StatusServiceUnavailable
	}
	return c.ID, http.StatusOK
}
