package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/domain"
	"openxcms/internal/forms"
	"openxcms/internal/objstore"
)

// What a filed form's figures show its reviewer (docs/requirements/ui.md,
// UI-41). A concern is computed when the task is read and is not part of the
// court's record. A reviewer clears one with a reason, which is kept in the
// court's annotation database as an annotation of the filing.

const concernColumn = "concern."

// filedForm is one form of a filing whose figures are compared.
type filedForm struct {
	code, storage string
	confidential  bool
}

func (s *Server) concernForm(ctx context.Context, v viewer, where, order string, args ...any) (*filedForm, error) {
	f, err := pgx.CollectExactlyOneRow(mustQuery(s.cfg.Replica.Pool.Query(ctx, `SELECT d.form_code, dv.storage_ref, d.confidential
		FROM filing f JOIN filing_document d USING (filing_id) JOIN document_version dv USING (document_version_id)
		WHERE d.kind = 'form' AND d.form_code = ANY($4) AND (NOT d.confidential OR $2 OR f.submitted_by::text = $1) AND `+visibleFilings+` AND `+where+order+` LIMIT 1`,
		append(v.args(), args...)...)), func(r pgx.CollectableRow) (filedForm, error) {
		var f filedForm
		return f, r.Scan(&f.code, &f.storage, &f.confidential)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &f, err
}

func (s *Server) formTexts(ctx context.Context, f filedForm) (map[string]string, error) {
	data, err := s.cfg.Objects.Get(ctx, objstore.Ref(f.storage))
	if err != nil {
		return nil, err
	}
	doc, err := forms.ReadCompleted(data)
	return forms.Texts(doc.Values), err
}

// addConcerns adds a filing's concerns to its task, those cleared apart. It
// reports false when it has answered the request itself, because reading a
// confidential form could not be audited.
func (s *Server) addConcerns(w http.ResponseWriter, r *http.Request, v viewer, filing, level string, d map[string]any) bool {
	ctx := r.Context()
	open, cleared := []map[string]any{}, []map[string]any{}
	d["concerns"], d["clearedConcerns"], d["hasConcerns"] = open, cleared, len(open) > 0
	if !v.staff() || s.cfg.Objects == nil {
		return true
	}
	f, err := s.concernForm(ctx, v, `f.filing_id = $5`, ` ORDER BY d.position`, domain.ConcernForms(), filing)
	if err != nil {
		s.readFailed(w, err)
		return false
	} else if f == nil {
		return true
	}
	// What a confidential form says is released only after its audited read.
	if f.confidential && !audited(level) && !s.auditRead(w, r, v, filing, "filingId", "document", filing+"/concerns", levelConfidential) {
		return false
	}
	values, err := s.formTexts(ctx, *f)
	if err != nil {
		s.readFailed(w, err)
		return false
	}
	var before map[string]string
	prior, err := s.concernForm(ctx, v, `f.status = 'accepted' AND f.filing_id <> $6 AND f.case_id = (SELECT case_id FROM filing WHERE filing_id = $6)
		AND d.form_code = $5 AND f.received_at < (SELECT received_at FROM filing WHERE filing_id = $6)`, ` ORDER BY f.received_at DESC, d.position`, domain.ConcernForms(), f.code, filing)
	if err == nil && prior != nil && (!prior.confidential || f.confidential) {
		before, err = s.formTexts(ctx, *prior)
	}
	if err != nil {
		s.readFailed(w, err)
		return false
	}
	notes, err := s.recordAnnotations(ctx, "task", uuid.MustParse(filing))
	if err != nil {
		s.readFailed(w, err)
		return false
	}
	for _, c := range domain.Concerns(f.code, values, before) {
		row := map[string]any{"code": c.Code, "text": c.Text}
		if n, ok := notes[concernColumn+c.Code].(map[string]any); ok {
			row["reason"], row["by"], row["at"] = n["value"], n["by"], n["at"]
			cleared = append(cleared, row)
		} else {
			open = append(open, row)
		}
	}
	d["concerns"], d["clearedConcerns"], d["hasConcerns"] = open, cleared, len(open) > 0
	return true
}

// ConcernInput checks a concern.clear command's input.
func ConcernInput(in map[string]any) (code, reason, why string) {
	code, _ = in["concern"].(string)
	reason, _ = in["reason"].(string)
	reason = strings.TrimSpace(reason)
	switch {
	case code == "" || len(code) > 60 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_") != "":
		why = "Choose what to clear."
	case reason == "":
		why = "Say why it is cleared."
	case utf8.RuneCountInString(reason) > MaxAnnotationRunes:
		why = "The reason is limited to 500 characters."
	}
	return code, reason, why
}

func (s *Server) clearConcern(ctx context.Context, tx pgx.Tx, v viewer, row uuid.UUID, in map[string]any, id uuid.UUID) (string, error) {
	code, reason, why := ConcernInput(in)
	if why != "" {
		return why, nil
	}
	// Colleagues rely on what is cleared, so the reviewer's role must allow it.
	held, err := access.Of(ctx, s.cfg.Replica.Pool, v.ID)
	if err != nil {
		return "", err
	} else if why := held.Denies("concern.clear"); why != "" {
		return why, nil
	}
	var own bool
	if err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT submitted_by::text = $2 FROM filing WHERE filing_id = $1`, row, v.ID).Scan(&own); err != nil {
		return "", err
	} else if own {
		return "Someone else reviews a filing you submitted.", nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, column_name) VALUES ($1, 'task', $2, $3, $4, $1, $5)`,
		id, row, reason, v.ID, concernColumn+code)
	return "", err
}
