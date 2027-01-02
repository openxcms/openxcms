package casework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/processor"
)

// Notices to case participants and service records (roadmap step 7, ADR
// 0032). A case type's notice effect names an audience of roles; each
// participant in those roles gets a party_notice. A participant with
// appearing counsel is served through counsel, electronically: the notice
// goes to the attorney's court notices at once, and that is its service.
// Anyone else is served by mail at the address of record: the notice goes
// to the outbox, the mail house prints and mails it, and the delivery
// worker's confirmation records the service (service.record). A
// participant with no address of record gets a notice with method none,
// which the clerk sees on the case. Service by others, such as personal
// service of a citation, is recorded by the clerk.

// MailService is the authority of the court's mail service: the delivery
// worker submits service.record with it once the mail house has mailed a
// notice. The queue database lets the delivery role submit nothing else.
const MailService = processor.MailServiceAuthority

// sendNotices records and sends the notices of one notice effect, to every
// participant in the audience's roles, or to one of them when only is set.
func sendNotices(ctx context.Context, env *processor.Env, caseID uuid.UUID, eventID int64, purpose string, audience []string, only *string, doc *uuid.UUID, text string, today calendar.Date) error {
	var number string
	if err := env.Tx.QueryRow(ctx, `SELECT number FROM case_number WHERE case_id = $1 ORDER BY issued_at LIMIT 1`, caseID).Scan(&number); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	// The mail house prints the archival rendition when there is one.
	printDoc := doc
	if doc != nil {
		var archival uuid.UUID
		if err := env.Tx.QueryRow(ctx, `SELECT document_version_id FROM document_version WHERE source_version_id = $1 AND rendition = 'archival'`, *doc).Scan(&archival); err == nil {
			printDoc = &archival
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	type recipient struct {
		key, role, name, address string
		party                    *uuid.UUID
	}
	rows, err := env.Tx.Query(ctx, `SELECT p.participant_key, p.role, p.party_id, COALESCE(n.full_name, p.participant_key), COALESCE(a.address, '')
		FROM case_participation p
		LEFT JOIN party_name_current n ON n.party_id = p.party_id AND n.name_type = 'legal' AND n.valid_during @> $3::date
		LEFT JOIN party_address_current a ON a.party_id = p.party_id AND a.purpose = 'mailing' AND a.valid_during @> $3::date
		WHERE p.case_id = $1 AND p.until_at IS NULL AND p.role = ANY($2) AND ($4::text IS NULL OR p.participant_key = $4)
		ORDER BY p.from_at, p.participant_key, p.role`, caseID, audience, today.String(), only)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (recipient, error) {
		var rc recipient
		var party uuid.UUID
		err := r.Scan(&rc.key, &rc.role, &party, &rc.name, &rc.address)
		rc.party = &party
		return rc, err
	})
	if err != nil {
		return err
	}
	type counsel struct{ user, name, key string }
	counselFor := func(key string) ([]counsel, error) {
		rows, err := env.Tx.Query(ctx, `SELECT a.user_id::text, u.display_name, a.participant_key FROM appearance a JOIN app_user u USING (user_id)
			WHERE a.case_id = $1 AND a.until_at IS NULL AND ($2 = '' OR a.participant_key = $2) ORDER BY a.from_at, u.display_name`, caseID, key)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (counsel, error) {
			var c counsel
			return c, r.Scan(&c.user, &c.name, &c.key)
		})
	}
	served := map[string]bool{} // attorneys already served for this effect
	electronic := func(c counsel) error {
		if served[c.user] {
			return nil
		}
		served[c.user] = true
		id := uuid.NewSHA1(env.Command.ID, []byte(fmt.Sprintf("notice\x00%d\x00%s\x00counsel\x00%s", eventID, c.key, c.user)))
		if _, err := env.Tx.Exec(ctx, `INSERT INTO party_notice (notice_id, case_id, case_event_id, purpose, participant_key, role, user_id, recipient_name, method, document_version_id, created_at, command_id)
			VALUES ($1, $2, $3, $4, $5, 'counsel', $6, $7, 'electronic', $8, $9, $10)`, id, caseID, eventID, purpose, c.key, c.user, c.name, doc, env.Now, env.Command.ID); err != nil {
			return err
		}
		if _, err := env.Tx.Exec(ctx, `INSERT INTO service_record (service_id, case_id, notice_id, participant_key, document_version_id, method, served_on, served_by, recorded_at, actor, command_id)
			VALUES ($1, $2, $3, $4, $5, 'electronic', $6::date, 'Court electronic service', $7, $8, $9)`,
			uuid.NewSHA1(id, []byte("service")), caseID, id, c.key, doc, today.String(), env.Now, env.Command.Authority, env.Command.ID); err != nil {
			return err
		}
		msg := fmt.Sprintf("Notice in case %s: %s You are served electronically as counsel of record.", number, strings.TrimSpace(text))
		return env.Notice(ctx, c.user, msg)
	}
	for _, rc := range list {
		lawyers, err := counselFor(rc.key)
		if err != nil {
			return err
		}
		if len(lawyers) > 0 {
			for _, c := range lawyers {
				if err := electronic(c); err != nil {
					return err
				}
			}
			continue
		}
		id := uuid.NewSHA1(env.Command.ID, []byte(fmt.Sprintf("notice\x00%d\x00%s\x00%s", eventID, rc.key, rc.role)))
		method, address := "none", (*string)(nil)
		if rc.address != "" {
			method, address = "mail", &rc.address
		}
		if _, err := env.Tx.Exec(ctx, `INSERT INTO party_notice (notice_id, case_id, case_event_id, purpose, participant_key, role, party_id, recipient_name, method, address, document_version_id, created_at, command_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`, id, caseID, eventID, purpose, rc.key, rc.role, rc.party, rc.name, method, address, doc, env.Now, env.Command.ID); err != nil {
			return err
		}
		if method == "mail" {
			// The mail house needs the recipient, the address, and the
			// document; the delivery worker logs only the IDs.
			if err := env.Publish(ctx, "party.notice.mail", map[string]any{"noticeId": id, "caseId": caseID, "caseNumber": number, "purpose": purpose,
				"recipient": rc.name, "address": rc.address, "documentVersionId": printDoc, "text": text}); err != nil {
				return err
			}
		}
	}
	if contains(audience, "counsel") {
		all, err := counselFor("")
		if err != nil {
			return err
		}
		for _, c := range all {
			if err := electronic(c); err != nil {
				return err
			}
		}
	}
	return env.RecordChanged(ctx, "court_case", caseID.String())
}

// serviceInput is service.record's input: from the mail service, the
// notice it mailed; from the clerk, a proof of service.
type serviceInput struct {
	NoticeID       string `json:"noticeId"`
	MailedOn       string `json:"mailedOn"`
	ParticipantKey string `json:"participantKey"`
	Method         string `json:"method"`
	ServedOn       string `json:"servedOn"`
	ServedBy       string `json:"servedBy"`
	Document       string `json:"documentVersionId"`
	Proof          string `json:"proofDocument"`
}

// recordService (service.record, target { caseId }) records that a notice
// was mailed (the mail service), or that a document was served on a
// participant (the clerk, from a proof of service, with a docket entry).
func (w *worker) recordService(ctx context.Context, env *processor.Env) (any, string, error) {
	var in serviceInput
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	if env.Command.Authority == MailService {
		return w.mailed(ctx, env, in)
	}
	sc, why, err := w.caseFor(ctx, env, "record service", "staff")
	if sc == nil {
		return nil, why, err
	}
	in.ServedBy = strings.TrimSpace(in.ServedBy)
	if in.NoticeID != "" {
		return reject("Mailed notices are recorded by the court's mail service.")
	}
	switch in.Method {
	case "personal", "substituted", "mail":
	default:
		return reject("Choose how the document was served: personal, substituted, or mail.")
	}
	if in.ServedBy == "" || utf8.RuneCountInString(in.ServedBy) > 200 {
		return reject("Name who served the document.")
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	on, err := calendar.ParseDate(strings.TrimSpace(in.ServedOn))
	if err != nil {
		return reject("Enter the date of service.")
	}
	if day.Before(on) {
		return reject("The date of service cannot be in the future.")
	}
	var name string
	var party uuid.UUID
	err = env.Tx.QueryRow(ctx, `SELECT p.party_id, COALESCE(n.full_name, p.participant_key) FROM case_participation p
		LEFT JOIN party_name_current n ON n.party_id = p.party_id AND n.name_type = 'legal' AND n.valid_during @> $3::date
		WHERE p.case_id = $1 AND p.participant_key = $2 LIMIT 1`, sc.id, strings.TrimSpace(in.ParticipantKey), day.String()).Scan(&party, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("Choose the participant who was served.")
	} else if err != nil {
		return nil, "", err
	}
	docOnCase := func(ref string) (*uuid.UUID, string, error) {
		if strings.TrimSpace(ref) == "" {
			return nil, "", nil
		}
		id, err := uuid.Parse(ref)
		if err != nil {
			return nil, "Document " + ref + " is not on file in this case.", nil
		}
		var title string
		err = env.Tx.QueryRow(ctx, `SELECT d.title FROM filing_document d JOIN filing f USING (filing_id) WHERE f.case_id = $1 AND d.document_version_id = $2
			UNION ALL SELECT o.title FROM court_order o WHERE o.case_id = $1 AND $2 IN (o.document_version_id, o.archival_version_id)
			UNION ALL SELECT 'Document' FROM docket_entry_document WHERE case_id = $1 AND document_version_id = $2 LIMIT 1`, sc.id, id).Scan(&title)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "Document " + ref + " is not on file in this case.", nil
		}
		return &id, title, err
	}
	doc, title, err := docOnCase(in.Document)
	if doc == nil && (title != "" || err != nil) {
		return nil, title, err
	}
	proof, why, err := docOnCase(in.Proof)
	if proof == nil && (why != "" || err != nil) {
		return nil, why, err
	}
	if title == "" {
		title = "Papers"
	}
	id := uuid.NewSHA1(env.Command.ID, []byte("service"))
	if _, err := env.Tx.Exec(ctx, `INSERT INTO service_record (service_id, case_id, participant_key, party_id, document_version_id, method, served_on, served_by, proof_document, recorded_at, actor, command_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8, $9, $10, $11, $12)`,
		id, sc.id, strings.TrimSpace(in.ParticipantKey), party, doc, in.Method, on.String(), in.ServedBy, proof, env.Now, env.Command.Authority, env.Command.ID); err != nil {
		return nil, "", err
	}
	how := map[string]string{"personal": "personally", "substituted": "by substituted service", "mail": "by mail"}[in.Method]
	text := fmt.Sprintf("Proof of service: %s served on %s %s on %s by %s.", title, name, how, on, in.ServedBy)
	eventID, err := courtEvent(ctx, env, sc, "service_recorded", map[string]any{"serviceId": id, "participantKey": in.ParticipantKey, "method": in.Method, "servedOn": on.String()})
	if err != nil {
		return nil, "", err
	}
	var docs []uuid.UUID
	if proof != nil {
		docs = append(docs, *proof)
	}
	n, err := docketEntry(ctx, env, sc.id, eventID, text, docs...)
	if err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "service.record", "service_record", id.String()); err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// mailed records the mail service's confirmation that a notice was mailed.
// A repeated confirmation is the same service, not a second one.
func (w *worker) mailed(ctx context.Context, env *processor.Env, in serviceInput) (any, string, error) {
	var target struct {
		CaseID uuid.UUID `json:"caseId"`
	}
	if err := json.Unmarshal(env.Command.Body.Target, &target); err != nil || target.CaseID.String() != env.Command.PartitionKey {
		return reject("The target is not valid.")
	}
	notice, err := uuid.Parse(in.NoticeID)
	if err != nil {
		return reject("The notice is not valid.")
	}
	var key, method string
	var party, doc *uuid.UUID
	err = env.Tx.QueryRow(ctx, `SELECT participant_key, method, party_id, document_version_id FROM party_notice WHERE notice_id = $1 AND case_id = $2`, notice, target.CaseID).
		Scan(&key, &method, &party, &doc)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && method != "mail") {
		return reject("There is no mailed notice %s on this case.", notice)
	} else if err != nil {
		return nil, "", err
	}
	var existing uuid.UUID
	if err := env.Tx.QueryRow(ctx, `SELECT service_id FROM service_record WHERE notice_id = $1`, notice).Scan(&existing); err == nil {
		return map[string]any{"caseId": target.CaseID, "serviceId": existing, "noticeId": notice}, "", nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	on, err := calendar.ParseDate(in.MailedOn)
	if err != nil {
		return reject("The mailing date is not valid.")
	}
	id := uuid.NewSHA1(notice, []byte("service"))
	if _, err := env.Tx.Exec(ctx, `INSERT INTO service_record (service_id, case_id, notice_id, participant_key, party_id, document_version_id, method, served_on, served_by, recorded_at, actor, command_id)
		VALUES ($1, $2, $3, $4, $5, $6, 'mail', $7::date, 'Court mail service', $8, $9, $10)`,
		id, target.CaseID, notice, key, party, doc, on.String(), env.Now, env.Command.Authority, env.Command.ID); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "service.mailed", "service_record", id.String()); err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": target.CaseID, "serviceId": id, "noticeId": notice}, "", env.RecordChanged(ctx, "court_case", target.CaseID.String())
}

// docketEntry adds a docket entry for a court event, with its documents.
func docketEntry(ctx context.Context, env *processor.Env, caseID uuid.UUID, eventID int64, text string, docs ...uuid.UUID) (int, error) {
	var n int
	if err := env.Tx.QueryRow(ctx, `INSERT INTO docket_entry (case_id, entry_number, text, entered_at, case_event_id, command_id)
		SELECT $1, COALESCE(max(entry_number), 0) + 1, $2, $3, $4, $5 FROM docket_entry WHERE case_id = $1 RETURNING entry_number`,
		caseID, text, env.Now, eventID, env.Command.ID).Scan(&n); err != nil {
		return 0, err
	}
	for _, d := range docs {
		if _, err := env.Tx.Exec(ctx, `INSERT INTO docket_entry_document (case_id, entry_number, document_version_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, caseID, n, d); err != nil {
			return 0, err
		}
	}
	return n, nil
}
