// Package intake applies filing commands on the primary: a packet from the
// court forms page becomes a filing with its documents, each stored as the
// exact bytes received or generated (ADR 0020).
package intake

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/forms"
	"openxcms/internal/objstore"
	"openxcms/internal/processor"
)

// Target names the filing a filing.submit creates. The API assigns its ID,
// which is also the command's partition key, before the filing exists.
type Target struct {
	FilingID string `json:"filingId"`
}

// Result is what the filer is told: the filing and its receipt.
type Result struct {
	FilingID   string     `json:"filingId"`
	Receipt    string     `json:"receipt"`
	Caption    string     `json:"caption"`
	ReceivedAt string     `json:"receivedAt"`
	Documents  []Document `json:"documents"`
}

// Document is one filed document.
type Document struct {
	Position          int    `json:"position"`
	Kind              string `json:"kind"`
	Title             string `json:"title"`
	FileName          string `json:"fileName"`
	DocumentVersionID string `json:"documentVersionId"`
	SHA256            string `json:"sha256"`
}

// Handlers returns the intake command handlers.
func Handlers(lib *forms.Library) map[string]processor.Handler {
	return map[string]processor.Handler{"filing.submit": submit(lib), "task.assign": assign, "filing.return": giveBack,
		"review.recommend": review(true), "review.question": review(false)}
}

// rejections a filer can act on, in the words the forms page uses.
func reject(format string, args ...any) (any, string, error) {
	return nil, fmt.Sprintf(format, args...), nil
}

func submit(lib *forms.Library) processor.Handler {
	return func(ctx context.Context, env *processor.Env) (any, string, error) {
		c := env.Command
		var target Target
		if err := json.Unmarshal(c.Body.Target, &target); err != nil || target.FilingID != c.PartitionKey {
			return reject("The filing has no filing ID.")
		}
		filingID, err := uuid.Parse(target.FilingID)
		if err != nil {
			return reject("The filing has no filing ID.")
		}
		var sub forms.Submission
		dec := json.NewDecoder(strings.NewReader(string(c.Body.Input)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&sub); err != nil {
			return reject("The filing is not in the expected format.")
		}

		// The filer must be an active user. (Authority from roles and
		// assignments comes with the case engine; any user may file.)
		var status string
		err = env.Tx.QueryRow(ctx, `SELECT status FROM app_user WHERE user_id = as_id($1)`, c.Authority).Scan(&status)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, "", err
		}
		if status != "active" {
			return reject("Your account may not file with the court.")
		}

		packet, errs := lib.Check(sub)
		if len(errs) > 0 {
			msgs := make([]string, 0, 4)
			for i, e := range errs {
				if i == 3 {
					msgs = append(msgs, fmt.Sprintf("and %d more", len(errs)-3))
					break
				}
				msgs = append(msgs, e.Message)
			}
			return reject("%s", strings.Join(msgs, " "))
		}
		shared := lib.SharedValues(sub)
		// A filing into an open case names it by its number (ADR 0025).
		// Any active user may file into a case for now; who may file in
		// which case comes with access control (roadmap step 5).
		var caseID *uuid.UUID
		var caseNumber *string
		if packet.ExistingCase {
			var id uuid.UUID
			var number string
			err := env.Tx.QueryRow(ctx, `SELECT case_id, number FROM case_number WHERE upper(number) = upper($1)`, strings.TrimSpace(shared[forms.KeyCaseNumber])).Scan(&id, &number)
			if errors.Is(err, pgx.ErrNoRows) {
				return reject("Choose an existing case you can access.")
			} else if err != nil {
				return nil, "", err
			}
			caseID, caseNumber = &id, &number
		}
		review := ""
		if packet.ReviewBeforeAccept {
			review = "pending"
		}

		var exists bool
		if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM filing WHERE filing_id = $1)`, filingID).Scan(&exists); err != nil {
			return nil, "", err
		}
		if exists {
			return reject("This filing was already submitted.")
		}

		confidential := false
		for _, fv := range sub.Forms {
			confidential = confidential || lib.Forms[fv.Code].Confidential
		}
		var seq int64
		if err := env.Tx.QueryRow(ctx, `SELECT nextval('filing_receipt_seq')`).Scan(&seq); err != nil {
			return nil, "", err
		}
		receipt := fmt.Sprintf("WEB-%s-%04d", env.Now.Format("20060102"), seq)
		caption := strings.TrimSpace(forms.FillTemplate(packet.Caption, shared))
		if _, err := env.Tx.Exec(ctx, `INSERT INTO filing (filing_id, receipt_number, packet_code, caption, filer_name, lang, submitted_by, queue, confidential, received_at, command_id, review, case_id, case_number)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7::uuid, $8, $9, $10, $11, $12, $13, $14)`,
			filingID, receipt, packet.Code, caption, shared[packet.Filer], sub.Lang, c.Authority, packet.Queue, confidential, env.Now, c.ID, review, caseID, caseNumber); err != nil {
			return nil, "", err
		}
		res := Result{FilingID: filingID.String(), Receipt: receipt, Caption: caption, ReceivedAt: env.Now.UTC().Format("2006-01-02T15:04:05Z")}

		add := func(kind, title, fileName, mediaType string, ref objstore.Ref, size int64, form *forms.FormValues, conf bool) error {
			dv := uuid.New()
			digest, _ := hex.DecodeString(ref.Digest())
			if _, err := env.Tx.Exec(ctx, `INSERT INTO document_version (document_version_id, storage_ref, sha256, media_type, byte_size, file_name, command_id, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, dv, string(ref), digest, mediaType, size, fileName, c.ID, env.Now); err != nil {
				return err
			}
			pos := len(res.Documents) + 1
			var code *string
			var edition *int
			if form != nil {
				code, edition = &form.Code, &form.Edition
			}
			if _, err := env.Tx.Exec(ctx, `INSERT INTO filing_document (filing_id, position, kind, title, form_code, form_edition, confidential, document_version_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, filingID, pos, kind, title, code, edition, conf, dv); err != nil {
				return err
			}
			res.Documents = append(res.Documents, Document{Position: pos, Kind: kind, Title: title, FileName: fileName, DocumentVersionID: dv.String(), SHA256: ref.Digest()})
			return env.Audit(ctx, "document.store", "document_version", dv.String())
		}

		// Each completed form becomes a .form document stamped with this
		// command's ID, the filing's transaction ID.
		for i := range sub.Forms {
			fv := &sub.Forms[i]
			f := lib.Forms[fv.Code]
			doc := forms.NewCompleted(f, fv.Values, c.ID.String())
			data := doc.Bytes()
			ref, err := env.Objects.Put(ctx, data)
			if err != nil {
				return nil, "", err
			}
			if err := add("form", f.Title, doc.FileName(), forms.FormMediaType, ref, int64(len(data)), fv, f.Confidential || confidential); err != nil {
				return nil, "", err
			}
		}
		// Attachments: each upload must still be the filer's, with the
		// digest the filer's page verified. Its bytes move to the store.
		for i, a := range sub.Attachments {
			title := strings.TrimSpace(a.Title)
			up, ref, err := env.Staging.Claim(ctx, c.Authority, a.Upload, a.SHA256)
			switch {
			case errors.Is(err, objstore.ErrNotFound):
				return reject("Attachment %d (%s) is no longer on the court's server. Add it again.", i+1, title)
			case errors.Is(err, objstore.ErrMismatch):
				return reject("Attachment %d (%s) does not match the file the court received. Add it again.", i+1, title)
			case err != nil:
				return nil, "", err
			}
			if err := add("attachment", title, up.Name, up.MediaType, ref, up.Size, nil, confidential); err != nil {
				return nil, "", err
			}
			id := a.Upload
			env.AfterCommit(func(ctx context.Context) { _ = env.Staging.Release(ctx, id) })
		}

		if err := env.Audit(ctx, "filing.submit", "filing", filingID.String()); err != nil {
			return nil, "", err
		}
		if err := env.Publish(ctx, "filing.received", map[string]any{"filingId": res.FilingID, "receipt": receipt, "queue": packet.Queue}); err != nil {
			return nil, "", err
		}
		if err := env.RecordChanged(ctx, "filing", res.FilingID); err != nil {
			return nil, "", err
		}
		return res, "", nil
	}
}
