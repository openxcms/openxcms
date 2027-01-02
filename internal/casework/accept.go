package casework

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/objstore"
	"openxcms/internal/processor"
)

// CaseIDFor is the ID of the case that accepting the filing opens.
func CaseIDFor(filingID uuid.UUID) uuid.UUID { return intake.CaseIDFor(filingID) }

// filingWork is a waiting filing with what acceptance and issuing need.
type filingWork struct {
	*intake.Filing
	packet            *forms.Packet
	opening           *forms.Opens
	openingJudge      *uuid.UUID
	caption           string
	review            string
	caseID            *uuid.UUID
	caseNumber        string
	issued            bool
	originalID        *uuid.UUID
	originalIssueDate *string
	docs              []filedDoc
	sub               forms.Submission
}

func (w *worker) filingWork(ctx context.Context, env *processor.Env, verb string) (*filingWork, string, error) {
	f, why, err := intake.Waiting(ctx, env, verb)
	if f == nil {
		return nil, why, err
	}
	if w.cfg.Forms == nil || w.cfg.Court == "" {
		return nil, "", errors.New("casework: filing commands need the form library and the court")
	}
	fw := &filingWork{Filing: f}
	var packetCode string
	var number *string
	var issuedAt *time.Time
	if err := env.Tx.QueryRow(ctx, `SELECT f.packet_code, f.caption, f.review, f.case_id, f.case_number, f.issued_at, f.opening_judge,
		op.filing_id, (op.issued_at AT TIME ZONE ct.time_zone)::date::text
		FROM filing f LEFT JOIN court_case c ON c.case_id = f.case_id
		LEFT JOIN court ct ON ct.court_id = c.court_id
		LEFT JOIN filing op ON op.filing_id = c.filing_id AND op.case_id = c.case_id AND op.status = 'accepted'
		WHERE f.filing_id = $1`, f.ID).
		Scan(&packetCode, &fw.caption, &fw.review, &fw.caseID, &number, &issuedAt, &fw.openingJudge, &fw.originalID, &fw.originalIssueDate); err != nil {
		return nil, "", err
	}
	if number != nil {
		fw.caseNumber = *number
	}
	fw.issued = issuedAt != nil
	p, ok := w.cfg.Forms.Packet(packetCode)
	if !ok || (p.Opens == nil && p.Files == nil) {
		return nil, "Filings of this kind are not " + verb + "ed on the write path yet.", nil
	}
	fw.packet = p
	if fw.docs, err = filedDocuments(ctx, env, f.ID); err != nil {
		return nil, "", err
	}
	fw.sub, err = readFiledForms(ctx, env, fw.docs)
	if err != nil {
		return nil, "", err
	}
	fw.sub.Packet = packetCode
	if _, errs := w.cfg.Forms.Check(fw.sub); len(errs) > 0 {
		return nil, "The stored forms do not match the filing packet.", nil
	}
	fw.opening, _, err = w.cfg.Forms.Opening(p, fw.sub)
	if err != nil {
		return nil, err.Error(), nil
	}
	if (fw.opening != nil) != (fw.caseID == nil) {
		return nil, "The packet does not match the filing's case.", nil
	}
	return fw, "", nil
}

func readFiledForms(ctx context.Context, env *processor.Env, docs []filedDoc) (forms.Submission, error) {
	var sub forms.Submission
	for _, d := range docs {
		if d.kind != "form" {
			continue
		}
		data, err := env.Objects.Get(ctx, objstore.Ref(d.storage))
		if err != nil {
			return sub, err
		}
		doc, err := forms.ReadCompleted(data)
		if err != nil {
			return sub, err
		}
		sub.Forms = append(sub.Forms, forms.FormValues{Code: doc.Name, Edition: doc.Version, Values: doc.Values})
	}
	return sub, nil
}

// Compare only the configured text answers, preserving the filed originals.
// Never put either side of a mismatch in an outcome or log.
func (w *worker) matchesOpening(ctx context.Context, env *processor.Env, fw *filingWork, shared map[string]string) (bool, error) {
	if fw.originalID == nil {
		return false, nil
	}
	docs, err := filedDocuments(ctx, env, *fw.originalID)
	if err != nil {
		return false, err
	}
	sub, err := readFiledForms(ctx, env, docs)
	if err != nil {
		return false, err
	}
	return fw.packet.Files.Matches(w.cfg.Forms.SharedValues(sub), shared), nil
}

// accept accepts a waiting filing (filing.accept, roadmap step 4, ADR
// 0024 and 0025). A packet that opens a case runs its case type's creating
// event (opens); one filed in an open case runs the event its packet names
// there (files). The filed forms' shared answers become the event's input.
// The engine decides; the case and the filing's new status commit
// together, or nothing does. Documents not yet issued are issued first.
func (w *worker) accept(ctx context.Context, env *processor.Env) (any, string, error) {
	fw, why, err := w.filingWork(ctx, env, "accept")
	if fw == nil {
		return nil, why, err
	}
	if fw.packet.ReviewBeforeAccept && fw.review != "recommended" {
		return reject("An examiner must recommend approval before this filing is accepted.")
	}
	if !fw.issued && len(fw.packet.Issues) > 0 {
		if _, why, err := w.issueDocs(ctx, env, fw); why != "" || err != nil {
			return nil, why, err
		}
	}
	shared, checks := w.cfg.Forms.SharedAnswers(fw.sub)
	var items []any
	for _, d := range fw.docs {
		items = append(items, map[string]any{"lead": d.position == 1, "review": "accepted", "document": d.versionID, "kind": d.kind})
	}
	filing := map[string]any{"items": items}
	if fw.originalIssueDate != nil {
		filing["openingIssuedOn"] = *fw.originalIssueDate
	}
	input := map[string]any{"filing": filing}
	var fields []forms.OpensField
	if fw.opening != nil {
		fields = fw.opening.Fields
	} else {
		fields = fw.packet.Files.Fields // Files is nil when the packet opens a case
	}
	for _, fd := range fields {
		if selected, ok := checks[fd.Shared]; ok {
			input[fd.Field] = selected
			continue
		}
		v := shared[fd.Shared]
		if v == "" {
			continue
		}
		if fd.Currency != "" {
			cents, ok := forms.Cents(v)
			if !ok {
				return reject("The answer for %s is not an amount of money.", fd.Field)
			}
			v = fmt.Sprintf("%d.%02d %s", cents/100, cents%100, fd.Currency)
		}
		input[fd.Field] = v
	}
	filingID := fw.ID
	var res any
	var reason string
	var caseID uuid.UUID
	if o := fw.opening; o != nil {
		var participants []any
		for _, pp := range o.Participants {
			if name := strings.TrimSpace(shared[pp.Name]); name != "" {
				p := map[string]any{"id": pp.ID, "role": pp.Role, "name": name}
				if addr := strings.TrimSpace(shared[pp.Address]); pp.Address != "" && addr != "" {
					p["address"] = addr
				}
				participants = append(participants, p)
			}
		}
		input["participants"] = participants
		caseID = CaseIDFor(fw.ID)
		res, reason, err = w.openCase(ctx, env, caseID, w.cfg.Court, o.CaseType, eventInput{Event: o.Event, Caption: fw.caption, FilingID: &filingID, Input: input}, fw.caseNumber)
	} else {
		if fw.caseID == nil {
			return reject("The filing names no open case.")
		}
		caseID = *fw.caseID
		if len(fw.packet.Files.MatchOpening) > 0 {
			match, err := w.matchesOpening(ctx, env, fw, shared)
			if err != nil {
				return nil, "", err
			}
			if !match {
				return reject("The filing does not match the opening documents. Check the case number and the answers.")
			}
		}
		res, reason, err = w.caseEvent(ctx, env, caseID, eventInput{files: fw.packet.Files, FilingID: &filingID, Input: input})
	}
	if res == nil {
		return nil, reason, err
	}
	if fw.opening != nil && fw.openingJudge != nil {
		if err := recordAssignment(ctx, env, caseID, *fw.openingJudge); err != nil {
			return nil, "", err
		}
	}
	r := res.(Result)
	if r.CaseNumber == "" {
		r.CaseNumber = fw.caseNumber
	}
	if w.cfg.Fees != nil {
		c, err := w.court(ctx, env.Tx, "code = $1", w.cfg.Court)
		if err != nil {
			return nil, "", err
		}
		today, err := c.Calendar.Today(env.Now)
		if err != nil {
			why, err := uncovered(err)
			return nil, why, err
		}
		if err := w.assessFilingFees(ctx, env, caseID, fw.ID, fw.packet.Code, shared, today); err != nil {
			return nil, "", err
		}
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE filing SET status = 'accepted', decided_at = $2, case_id = $3, case_number = COALESCE(case_number, NULLIF($4, '')), revision = revision + 1 WHERE filing_id = $1`,
		fw.ID, env.Now, caseID, r.CaseNumber); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "filing.accept", "filing", fw.ID.String()); err != nil {
		return nil, "", err
	}
	if err := env.RecordChanged(ctx, "filing", fw.ID.String()); err != nil {
		return nil, "", err
	}
	return struct {
		Result
		FilingID string `json:"filingId"`
	}{r, fw.ID.String()}, "", nil
}

// issue generates the court documents a waiting filing calls for
// (filing.issue, Issue documents): a citation with the court's part
// completed, draft orders. The first time, a filing that opens a case gets
// the number its case will have, so the documents can name it.
func (w *worker) issue(ctx context.Context, env *processor.Env) (any, string, error) {
	fw, why, err := w.filingWork(ctx, env, "issue")
	if fw == nil {
		return nil, why, err
	}
	if fw.issued {
		return reject("The documents for this filing were already issued.")
	}
	if len(fw.packet.Issues) == 0 {
		return reject("This filing calls for no court documents.")
	}
	n, why, err := w.issueDocs(ctx, env, fw)
	if why != "" || err != nil {
		return nil, why, err
	}
	if err := env.Audit(ctx, "filing.issue", "filing", fw.ID.String()); err != nil {
		return nil, "", err
	}
	return map[string]any{"filingId": fw.ID.String(), "caseNumber": fw.caseNumber, "issued": n}, "", env.RecordChanged(ctx, "filing", fw.ID.String())
}

// uncovered turns a date past the court calendar's versions into a
// rejection the clerk can act on: the court's calendar must be extended
// first. Any other error stays an error.
func uncovered(err error) (string, error) {
	if errors.Is(err, calendar.ErrNoVersion) {
		return "The court calendar does not cover the dates this needs yet. Ask the calendar administrator to publish the next calendar year.", nil
	}
	return "", err
}

// issueDocs writes the issued documents and marks the filing issued.
func (w *worker) issueDocs(ctx context.Context, env *processor.Env, fw *filingWork) (int, string, error) {
	c, err := w.court(ctx, env.Tx, "code = $1", w.cfg.Court)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Sprintf("There is no court %s.", w.cfg.Court), nil
	} else if err != nil {
		return 0, "", err
	}
	today, err := c.Calendar.Today(env.Now)
	if err != nil {
		why, err := uncovered(err)
		return 0, why, err
	}
	if fw.caseNumber == "" {
		if fw.opening == nil {
			return 0, "The filing names no open case.", nil
		}
		if fw.caseNumber, err = reserveNumber(ctx, env.Tx, c.ID, fw.opening.CaseType, today.Year); err != nil {
			return 0, "", err
		}
	}
	day := func(key, rule string, days int) (forms.Value, error) {
		if !w.cfg.Forms.IssueNeeds(fw.sub, key) {
			return forms.Value{}, nil
		}
		t, err := calendar.Compute(c.Calendar, calendar.Request{From: today, Add: calendar.Offset{Days: days}, Roll: calendar.RollNext, Rule: rule})
		return forms.Value{Text: t.Due.String()}, err
	}
	hearing, err := day(forms.KeyHearingDate, "hearing setting", w.cfg.HearingAfterDays)
	if err != nil {
		why, err := uncovered(err)
		return 0, why, err
	}
	reportDue, err := day(forms.KeyReportDue, "report due", w.cfg.ReportAfterDays)
	if err != nil {
		why, err := uncovered(err)
		return 0, why, err
	}
	var clerk string
	if err := env.Tx.QueryRow(ctx, `SELECT display_name FROM app_user WHERE user_id = as_id($1)`, env.Command.Authority).Scan(&clerk); err != nil {
		return 0, "", err
	}
	judgeID := fw.openingJudge
	if fw.caseID != nil {
		// Serialize issuance with a reassignment, including when no judge exists yet.
		if _, err := env.Tx.Exec(ctx, `SELECT case_id FROM court_case WHERE case_id=$1 FOR SHARE`, fw.caseID); err != nil {
			return 0, "", err
		}
		err := env.Tx.QueryRow(ctx, `SELECT judge_id FROM judicial_assignment WHERE case_id=$1 AND until_at IS NULL`, fw.caseID).Scan(&judgeID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, "", err
		}
	}
	judge := "To be assigned"
	if judgeID != nil {
		if err := env.Tx.QueryRow(ctx, `SELECT display_name FROM app_user WHERE user_id=$1`, judgeID).Scan(&judge); err != nil {
			return 0, "", err
		}
	} else if fw.packet.RequireAssignedJudge {
		return 0, "Assign a judicial officer before issuing this packet's documents.", nil
	}
	context := map[string]forms.Value{
		forms.KeyCaseNumber:  {Text: fw.caseNumber},
		forms.KeyToday:       {Text: today.String()},
		forms.KeyClerk:       {Text: clerk},
		forms.KeyJudge:       {Text: judge},
		forms.KeyHearingDate: hearing,
		forms.KeyHearingTime: {Text: w.cfg.HearingTime},
		forms.KeyHearingRoom: {Text: w.cfg.HearingRoom},
		forms.KeyReportDue:   reportDue,
	}
	docs, err := w.cfg.Forms.IssueAll(fw.sub, context, nil)
	if err != nil {
		return 0, err.Error(), nil
	}
	pos := len(fw.docs)
	for _, d := range docs {
		doc := forms.NewCompleted(d.Form, d.Values, env.Command.ID.String())
		data := doc.Bytes()
		ref, err := env.Objects.Put(ctx, data)
		if err != nil {
			return 0, "", err
		}
		dv := uuid.New()
		digest, _ := hex.DecodeString(ref.Digest())
		if _, err := env.Tx.Exec(ctx, `INSERT INTO document_version (document_version_id, storage_ref, sha256, media_type, byte_size, file_name, command_id, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, dv, string(ref), digest, forms.FormMediaType, len(data), doc.FileName(), env.Command.ID, env.Now); err != nil {
			return 0, "", err
		}
		// Each issued document's archival copy is PDF/A, from its SVG.
		if _, err := w.archive(ctx, env, doc, dv, d.Form.Title+" ("+fw.caseNumber+")"); err != nil {
			return 0, "", err
		}
		label := "Issued"
		if d.Form.IssuedByCourt() {
			label = "Generated for signature"
		}
		pos++
		if _, err := env.Tx.Exec(ctx, `INSERT INTO filing_document (filing_id, position, kind, title, form_code, form_edition, confidential, document_version_id, issue_label)
			VALUES ($1, $2, 'issued', $3, $4, $5, $6, $7, $8)`, fw.ID, pos, d.Form.Title, d.Form.Code, d.Form.Edition, d.Confidential || fw.Confidential, dv, label); err != nil {
			return 0, "", err
		}
		fw.docs = append(fw.docs, filedDoc{position: pos, kind: "issued", versionID: dv.String(), mediaType: forms.FormMediaType, storage: string(ref)})
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE filing SET case_number = $2, issued_at = $3, hearing_on = NULLIF($4::text, '')::date, revision = revision + 1 WHERE filing_id = $1`,
		fw.ID, fw.caseNumber, env.Now, hearing.Text); err != nil {
		return 0, "", err
	}
	fw.issued = true
	return len(docs), "", nil
}

type filedDoc struct {
	position                            int
	kind, versionID, mediaType, storage string
}

func filedDocuments(ctx context.Context, env *processor.Env, filingID uuid.UUID) ([]filedDoc, error) {
	rows, err := env.Tx.Query(ctx, `SELECT d.position, d.kind, d.document_version_id::text, v.media_type, v.storage_ref
		FROM filing_document d JOIN document_version v USING (document_version_id) WHERE d.filing_id = $1 ORDER BY d.position`, filingID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (filedDoc, error) {
		var d filedDoc
		return d, r.Scan(&d.position, &d.kind, &d.versionID, &d.mediaType, &d.storage)
	})
}
