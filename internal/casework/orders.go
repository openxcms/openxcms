package casework

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/forms"
	"openxcms/internal/ledger"
	"openxcms/internal/objstore"
	"openxcms/internal/pdfa"
	"openxcms/internal/processor"
)

// Signed orders (roadmap step 7, ADR 0032). A judicial officer completes an
// order packet's court form in the workspace and signs it (order.sign):
// the processor fills in the court's values, stamps the signature, and
// keeps the order as a .form document with its archival PDF/A rendition.
// The clerk then enters the signed order (order.enter), which runs the
// packet's case type event with the order as input, or, for an order
// without an event, records it on the docket.

// storeDocument writes document bytes and their document_version row.
func storeDocument(ctx context.Context, env *processor.Env, data []byte, mediaType, fileName string, source *uuid.UUID, rendition string) (uuid.UUID, error) {
	ref, err := env.Objects.Put(ctx, data)
	if err != nil {
		return uuid.Nil, err
	}
	dv := uuid.New()
	digest, _ := hex.DecodeString(ref.Digest())
	var r *string
	if rendition != "" {
		r = &rendition
	}
	_, err = env.Tx.Exec(ctx, `INSERT INTO document_version (document_version_id, storage_ref, sha256, media_type, byte_size, file_name, command_id, created_at, source_version_id, rendition)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, dv, string(ref), digest, mediaType, len(data), fileName, env.Command.ID, env.Now, source, r)
	return dv, err
}

// archive makes a document's archival PDF/A rendition from its SVG and
// links it to the source version. Without fonts it makes none.
func (w *worker) archive(ctx context.Context, env *processor.Env, doc forms.Completed, source uuid.UUID, title string) (*uuid.UUID, error) {
	if w.cfg.Fonts == nil {
		return nil, nil
	}
	svg, _, err := doc.Render(w.cfg.Forms, nil)
	if err != nil {
		return nil, err
	}
	f := w.cfg.Forms.Forms[doc.Name]
	pdf, err := pdfa.FromSVG([]byte(svg), w.cfg.Fonts, pdfa.Meta{Title: title, Author: f.Court, Subject: f.Code + ", edition " + itoa(f.Edition), Created: env.Now})
	if err != nil {
		return nil, err
	}
	dv, err := storeDocument(ctx, env, pdf, pdfa.MediaType, doc.Name+".pdf", &source, "archival")
	if err != nil {
		return nil, err
	}
	return &dv, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

type signInput struct {
	Packet string             `json:"packet"`
	Lang   string             `json:"lang"`
	Forms  []forms.FormValues `json:"forms"`
	Stamp  string             `json:"stamp"`
}

// signOrder (order.sign, target { caseId }, input { packet, lang, forms })
// signs an order for a case. Only a judicial officer of the case type may
// sign. The case number, the judicial officer, and the date are the
// court's, whatever the form said. A packet whose court allows a stamp also
// takes stamp, the ruling drawn above the signature.
func (w *worker) signOrder(ctx context.Context, env *processor.Env) (any, string, error) {
	var in signInput
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The order could not be read.")
	}
	sc, why, err := w.caseFor(ctx, env, "sign orders", "judicial_officer")
	if sc == nil {
		return nil, why, err
	}
	roles, err := workspaceRoles(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	judicial := false
	for _, r := range sc.def.Def.Roles {
		judicial = judicial || (r.Kind == "judicial_officer" && contains(roles, r.Code))
	}
	if !judicial {
		return reject("Only a judicial officer may sign orders.")
	}
	if w.cfg.Forms == nil {
		return nil, "", errors.New("casework: order.sign needs the form library")
	}
	if w.cfg.Fonts == nil {
		return reject("The court cannot make archival copies of orders right now. Try again later.")
	}
	p, ok := w.cfg.Forms.Packet(in.Packet)
	if !ok || p.Order == nil {
		return reject("Choose an order to sign.")
	}
	if len(p.Order.Stamps) > 0 && !contains(p.Order.Stamps, in.Stamp) {
		return reject("Choose the ruling to stamp on the order.")
	} else if len(p.Order.Stamps) == 0 && in.Stamp != "" {
		return reject("This order takes no stamp.")
	}
	sub := forms.Submission{Packet: in.Packet, Forms: in.Forms}
	if _, errs := w.cfg.Forms.Check(sub); len(errs) > 0 {
		return reject("%s", errs[0].Message)
	}
	f := w.cfg.Forms.Forms[p.Forms[0].Form]
	values := map[string]forms.Value{}
	for k, v := range in.Forms[0].Values {
		values[k] = v
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	var number, signer string
	if err := env.Tx.QueryRow(ctx, `SELECT number FROM case_number WHERE case_id = $1 ORDER BY issued_at LIMIT 1`, sc.id).Scan(&number); err != nil {
		return nil, "", err
	}
	if err := env.Tx.QueryRow(ctx, `SELECT display_name FROM app_user WHERE user_id = as_id($1)`, env.Command.Authority).Scan(&signer); err != nil {
		return nil, "", err
	}
	court := map[string]string{forms.KeyCaseNumber: number, forms.KeyJudge: signer, forms.KeyToday: day.String()}
	for _, fd := range f.AllFields() {
		if v, ok := court[fd.Shared]; ok {
			values[fd.ID] = forms.Value{Text: v}
		}
	}
	loc, err := sc.court.Calendar.Location(day)
	if err != nil {
		return nil, "", err
	}
	var scope []string
	var decision string
	var limit *int64
	if waiver := p.Order.Waiver; waiver != nil {
		decision = values[waiver.Decision].Text
		amount := strings.TrimSpace(values[waiver.Limit].Text)
		switch decision {
		case "granted_partly":
			m, err := ledger.ParseAmount(amount, "USD")
			if err != nil {
				return reject("Enter a positive dollar limit for a partial waiver.")
			}
			limit = &m.Amount
		case "granted", "denied":
			if amount != "" {
				return reject("Only a partial waiver has a dollar limit.")
			}
		default:
			return reject("Choose the fee waiver decision.")
		}
		if decision != "denied" {
			rows, err := env.Tx.Query(ctx, `SELECT obligation_id::text FROM obligation
				WHERE case_id = $1 AND payer_key = $2 AND payer_name = $3 AND currency = 'USD'`,
				sc.id, waiver.PayerKey, strings.TrimSpace(values[waiver.Applicant].Text))
			if err != nil {
				return nil, "", err
			}
			scope, err = pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return nil, "", err
			}
			if len(scope) == 0 {
				return reject("No fees match this applicant on this case.")
			}
		}
	}
	local := env.Now.In(loc)
	doc := forms.NewCompleted(f, values, env.Command.ID.String())
	doc.Signature = &forms.Signature{UserID: env.Command.Authority, Name: signer, Date: day.String(), Time: local.Format("3:04 PM MST"), At: env.Now.UTC().Format("2006-01-02T15:04:05Z07:00"), Stamp: in.Stamp}
	dv, err := storeDocument(ctx, env, doc.Bytes(), forms.FormMediaType, doc.FileName(), nil, "")
	if err != nil {
		return nil, "", err
	}
	title := f.Title
	if in.Stamp != "" {
		title += ": " + forms.StampLabels[in.Stamp]
	}
	archival, err := w.archive(ctx, env, doc, dv, title+" ("+number+")")
	if err != nil {
		return nil, "", err
	}
	order := uuid.NewSHA1(env.Command.ID, []byte("order"))
	eventID, err := courtEvent(ctx, env, sc, "order_signed", map[string]any{"orderId": order, "packet": p.Code, "form": f.Code, "document": dv})
	if err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `INSERT INTO court_order (order_id, case_id, packet_code, form_code, form_edition, event_code, title, confidential, document_version_id, archival_version_id,
		signed_by, signature, signed_at, signed_event_id, command_id, waiver_decision, waiver_limit_usd_cents) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
		order, sc.id, p.Code, f.Code, f.Edition, nullable(p.Order.Event), title, f.Confidential, dv, *archival, env.Command.Authority, "/s/ "+signer, env.Now, eventID, env.Command.ID, nullable(decision), limit); err != nil {
		return nil, "", err
	}
	if len(scope) > 0 {
		if _, err := env.Tx.Exec(ctx, `INSERT INTO waiver_scope (order_id, obligation_id)
			SELECT $1, unnest($2::text[])::uuid`, order, scope); err != nil {
			return nil, "", err
		}
	}
	if err := env.Audit(ctx, "order.sign", "court_order", order.String()); err != nil {
		return nil, "", err
	}
	res := map[string]any{"caseId": sc.id, "caseNumber": number, "caption": title, "orderId": order, "documentVersionId": dv, "archivalVersionId": archival, "revision": sc.revision + 1}
	return res, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// enterOrder (order.enter, target { caseId }, input { orderId }) enters a
// signed order. With a case type event, the engine decides: the event's
// guard, docket entry, records, deadlines, and notices. Without one, the
// order is docketed as a practice-neutral court event.
func (w *worker) enterOrder(ctx context.Context, env *processor.Env) (any, string, error) {
	var in struct {
		OrderID string `json:"orderId"`
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	sc, why, err := w.caseFor(ctx, env, "enter orders", "staff")
	if sc == nil {
		return nil, why, err
	}
	id, err := uuid.Parse(strings.TrimSpace(in.OrderID))
	if err != nil {
		return reject("Choose a signed order to enter.")
	}
	var packet, title, event, storage string
	var dv uuid.UUID
	var confidential, entered bool
	err = env.Tx.QueryRow(ctx, `SELECT o.packet_code, o.title, COALESCE(o.event_code, ''), o.document_version_id, v.storage_ref, o.confidential, o.entered_event_id IS NOT NULL
		FROM court_order o JOIN document_version v USING (document_version_id) WHERE o.order_id = $1 AND o.case_id = $2 FOR UPDATE OF o`, id, sc.id).
		Scan(&packet, &title, &event, &dv, &storage, &confidential, &entered)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return reject("Choose a signed order on this case.")
	case err != nil:
		return nil, "", err
	case entered:
		return reject("That order is already entered.")
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	var res Result
	var eventID int64
	if event != "" {
		p, ok := w.cfg.Forms.Packet(packet)
		if !ok || p.Order == nil {
			return reject("The court no longer has the order packet %s.", packet)
		}
		data, err := env.Objects.Get(ctx, objstore.Ref(storage))
		if err != nil {
			return nil, "", err
		}
		doc, err := forms.ReadCompleted(data)
		if err != nil {
			return nil, "", err
		}
		input := p.Order.OrderInput(doc.Values, day.String(), dv.String())
		out, reason, err := w.caseEvent(ctx, env, sc.id, eventInput{Event: event, Input: input})
		if out == nil {
			return nil, reason, err
		}
		res = out.(Result)
		if err := env.Tx.QueryRow(ctx, `SELECT max(case_event_id) FROM case_event WHERE case_id = $1 AND command_id = $2`, sc.id, env.Command.ID).Scan(&eventID); err != nil {
			return nil, "", err
		}
	} else {
		if eventID, err = courtEvent(ctx, env, sc, "order_entered", map[string]any{"orderId": id, "document": dv}); err != nil {
			return nil, "", err
		}
		// A confidential order, such as one on a fee waiver, is docketed
		// without its title or document.
		text, docs := "Order entered: "+title+".", []uuid.UUID{dv}
		if confidential {
			text, docs = "Order entered (confidential).", nil
		}
		n, err := docketEntry(ctx, env, sc.id, eventID, text, docs...)
		if err != nil {
			return nil, "", err
		}
		res = Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}
		if err := env.Audit(ctx, "case.order_entered", "court_case", sc.id.String()); err != nil {
			return nil, "", err
		}
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE court_order SET entered_event_id = $2, entered_at = $3 WHERE order_id = $1`, id, eventID, env.Now); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "order.enter", "court_order", id.String()); err != nil {
		return nil, "", err
	}
	return res, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
