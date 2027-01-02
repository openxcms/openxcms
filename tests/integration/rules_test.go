package integration

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/casework"
	"openxcms/internal/forms"
)

// step is a command and its answer: the reason it is refused for, or ""
// when it commits.
type step struct {
	name, who, typ string
	input          map[string]any
	reason         string
}

type m = map[string]any

// The court's rules, one refusal at a time, each with the reason a clerk
// reads. A refusal changes nothing, so the commands after it still work.
func TestCourtRules(t *testing.T) {
	if testFonts == nil {
		t.Skip("DejaVu fonts are not installed (set OPENXCMS_FONT_DIR)")
	}
	wp := newWritePath(t)
	var clock atomic.Value
	clock.Store(pacific("2027-03-01 09:00"))
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	base := startAPI(t, wp)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager))
	one := func(sql string, args ...any) (s string) {
		t.Helper()
		if err := wp.primary.Pool.QueryRow(wp.ctx, sql, args...).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	fee := one(`SELECT obligation_id::text FROM obligation WHERE case_id = $1`, caseID)
	key := one(`SELECT participant_key FROM case_participation WHERE case_id = $1 ORDER BY participant_key LIMIT 1`, caseID)
	name := func(n int) string { return strings.Repeat("ñ", n) }
	attorney := uuid.NewString()
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, kind) VALUES ($1, 'https://id.example.invalid', 'rules', 'Íñigo Fictional', 'ÍF', 'Attorney', 'external')`, attorney); err != nil {
		t.Fatal(err)
	}
	const nobody = "00000000-0000-4000-8000-000000000000"
	run := func(steps []step) {
		t.Helper()
		for _, s := range steps {
			t.Run(s.typ+"/"+s.name, func(t *testing.T) {
				target := m{"caseId": caseID}
				if s.typ == "fee.waive" || s.typ == "payment.record" {
					target["obligationId"] = fee
				}
				st := wp.settle(t, s.who, s.typ, caseID, target, s.input)
				if s.reason == "" {
					if st.State != "committed" {
						t.Errorf("%s %q %q", st.State, st.Reason, st.LastError)
					}
				} else if st.State != "rejected" || !strings.Contains(st.Reason, s.reason) {
					t.Errorf("%s %q %q, want %q", st.State, st.Reason, st.LastError, s.reason)
				}
			})
		}
	}
	served := func(over m) m {
		in := m{"method": "personal", "servedBy": "Zoë Fictional", "servedOn": "2027-02-28", "participantKey": key}
		for k, v := range over {
			in[k] = v
		}
		return in
	}
	run([]step{
		{"no such fee", rosaU, "fee.assess", m{"fee": "Ñ-FEE", "payerName": "x"}, `no fee "Ñ-FEE" in the schedule`},
		{"nobody owes it", rosaU, "fee.assess", m{"fee": "GC-FIRST-PAPER", "payerName": "\u00a0\t"}, "Name who owes the fee."},
		{"a name of 301 characters", rosaU, "fee.assess", m{"fee": "GC-FIRST-PAPER", "payerName": name(301)}, "Name who owes the fee."},
		{"a payer who is not in the case", rosaU, "fee.assess", m{"fee": "GC-FIRST-PAPER", "payerKey": "ñ"}, "Choose a participant"},
		{"a waiver that names no order", rosaU, "fee.waive", m{"orderDocument": "Order of March 1"}, "Name the order"},
		{"an amount in words", rosaU, "payment.record", m{"amount": "diez"}, "The amount is not valid"},
		{"three decimals", rosaU, "payment.record", m{"amount": "1.005"}, "The amount is not valid"},
		{"digits that are not ASCII", rosaU, "payment.record", m{"amount": "１０.00"}, "The amount is not valid"},
		{"a payer of 301 characters", rosaU, "payment.record", m{"amount": "1.00", "payerName": name(301)}, "payer's name is too long"},
		{"cash with a check number", rosaU, "payment.record", m{"amount": "1.00", "checkNumber": "7"}, "Only checks have a check number"},
		{"a check without one", rosaU, "payment.record", m{"amount": "1.00", "method": "check"}, "Enter the check number."},
		{"a kind of money nobody takes", rosaU, "payment.record", m{"amount": "1.00", "method": "Cash"}, "Choose cash, check, money order, or card."},
		{"cash, when nothing is said", rosaU, "payment.record", m{"amount": "1.00", "payerName": name(300)}, ""},
		{"a reason of four characters", rosaU, "ledger.reverse", m{"transactionId": nobody, "reason": " ñoño "}, "State why"},
		{"a transaction that is no ID", rosaU, "ledger.reverse", m{"transactionId": "1; --", "reason": "Corrección"}, "Choose a transaction on this case."},
		{"a transaction elsewhere", rosaU, "ledger.reverse", m{"transactionId": nobody, "reason": "Corrección"}, "Choose a transaction on this case."},
		{"served by no method", rosaU, "service.record", served(m{"method": "PERSONAL"}), "Choose how"},
		{"served by nobody", rosaU, "service.record", served(m{"servedBy": " \u2003 "}), "Name who served"},
		{"a server of 201 characters", rosaU, "service.record", served(m{"servedBy": name(201)}), "Name who served"},
		{"on a day that does not exist", rosaU, "service.record", served(m{"servedOn": "2027-02-29"}), "Enter the date of service."},
		{"tomorrow", rosaU, "service.record", served(m{"servedOn": "2027-03-02"}), "cannot be in the future"},
		{"on nobody", rosaU, "service.record", served(m{"participantKey": "nadie"}), "Choose the participant"},
		{"a paper that is no ID", rosaU, "service.record", served(m{"documentVersionId": "petición"}), "Document petición is not on file"},
		{"a paper from elsewhere", rosaU, "service.record", served(m{"documentVersionId": nobody}), "is not on file in this case"},
		{"a proof from elsewhere", rosaU, "service.record", served(m{"proofDocument": nobody}), "is not on file in this case"},
		{"a notice", rosaU, "service.record", served(m{"noticeId": nobody}), "mail service"},
		{"in time", rosaU, "service.record", served(nil), ""},
		{"mail with a notice that is no ID", casework.MailService, "service.record", m{"noticeId": "ñ"}, "The notice is not valid."},
		{"mail with a notice from elsewhere", casework.MailService, "service.record", m{"noticeId": nobody, "mailedOn": "2027-03-01"}, "There is no mailed notice"},
	})
	reversal := one(`SELECT transaction_id::text FROM ledger_transaction WHERE case_id = $1 AND kind = 'payment'`, caseID)
	run([]step{{"a payment", rosaU, "ledger.reverse", m{"transactionId": reversal, "reason": "Corrección"}, ""}})
	reversal = one(`SELECT transaction_id::text FROM ledger_transaction WHERE case_id = $1 AND kind = 'reversal' LIMIT 1`, caseID)
	run([]step{{"a reversal", rosaU, "ledger.reverse", m{"transactionId": reversal, "reason": "Corrección"}, "A reversal is not reversed"}})

	// Orders.
	packet, _ := wp.lib.Packet("FW-ORDER-PACKET")
	form := wp.lib.Forms[packet.Forms[0].Form]
	payer := one(`SELECT payer_name FROM obligation WHERE obligation_id = $1`, fee)
	order := func(applicant, decision, limit string) m {
		v := map[string]forms.Value{"judge": {Text: "Test judge"}, "ordered_on": {Text: "2027-03-01"}, "applicant_name": {Text: applicant}, "decision": {Text: decision}}
		if limit != "" {
			v["waiver_limit"] = forms.Value{Text: limit}
		}
		return m{"packet": packet.Code, "lang": "en", "forms": []forms.FormValues{{Code: form.Code, Edition: form.Edition, Values: v}}}
	}
	run([]step{
		{"no such packet", celia, "order.sign", m{"packet": "Ñ-PACKET", "lang": "en"}, "Choose an order to sign."},
		{"a packet that is no order", celia, "order.sign", m{"packet": "GC-PETITION-PACKET", "lang": "en"}, "Choose an order to sign."},
		{"a clerk", rosaU, "order.sign", order(payer, "granted", ""), "judicial officer"},
		{"a full waiver with a limit", celia, "order.sign", order(payer, "granted", "5.00"), "Only a partial waiver has a dollar limit."},
	})
	run([]step{
		{"an applicant who owes nothing", celia, "order.sign", order("Nadie Ñandú", "granted", ""), "No fees match this applicant"},
		{"an order that is no ID", rosaU, "order.enter", m{"orderId": "la primera"}, "Choose a signed order to enter."},
		{"an order from elsewhere", rosaU, "order.enter", m{"orderId": nobody}, "Choose a signed order on this case."},
		{"signed", celia, "order.sign", order(payer, "granted", ""), ""},
	})
	signed := one(`SELECT order_id::text FROM court_order WHERE case_id = $1`, caseID)
	run([]step{
		{"entered", rosaU, "order.enter", m{"orderId": signed}, ""},
		{"entered again", rosaU, "order.enter", m{"orderId": signed}, "already entered"},
	})
	doc := one(`SELECT document_version_id::text FROM court_order WHERE order_id = $1`, signed)
	run([]step{
		{"an amount in words", rosaU, "fee.waive", m{"orderDocument": doc, "amount": "todo"}, "The amount is not valid"},
		{"more than is owed", rosaU, "fee.waive", m{"orderDocument": doc, "amount": "99999.00"}, "is owed on"},
		{"all of it", rosaU, "fee.waive", m{"orderDocument": doc}, ""},
		{"nothing left", rosaU, "fee.waive", m{"orderDocument": doc}, "Nothing is owed on"},

		// Appearances.
		{"an attorney who does not exist", rosaU, "appearance.enter", m{"userId": nobody, "participantKey": key}, "There is no such attorney."},
		{"for nobody", rosaU, "appearance.enter", m{"userId": attorney, "participantKey": "nadie"}, "Choose a participant"},
		{"from tomorrow", rosaU, "appearance.enter", m{"userId": attorney, "participantKey": key, "effectiveOn": "2027-03-02"}, "no later than today"},
		{"limited", rosaU, "appearance.enter", m{"userId": attorney, "participantKey": key, "limitedTo": "la audiencia"}, ""},
		{"twice", rosaU, "appearance.enter", m{"userId": attorney, "participantKey": key}, "already appears"},

		// The presiding judge.
		{"by an examiner", danielU, "case.assignJudge", m{"judgeId": celia}, "role cannot do this"},
		{"to nobody", rosaU, "case.assignJudge", m{"judgeId": nobody}, "Choose an active judicial officer."},
		{"to a clerk", rosaU, "case.assignJudge", m{"judgeId": rosaU}, "Choose an active judicial officer."},

		// Hearings.
		{"none set", rosaU, "hearing.continue", m{"reason": "x"}, "This case has no hearing set."},
		{"set", rosaU, "hearing.set", m{}, ""},
		{"to a day that does not exist", rosaU, "hearing.continue", m{"reason": "ñ", "date": "2027-06-31"}, "Give the new date as a date."},
		{"to yesterday", rosaU, "hearing.continue", m{"reason": "ñ", "date": "2027-02-28"}, "The new date must be after"},
		{"to a Sunday", rosaU, "hearing.continue", m{"reason": "ñ", "date": "2027-08-01"}, "is not a court day."},
		{"without a date", rosaU, "hearing.continue", m{"reason": "Fictional: enfermedad"}, ""},

		// Restrictions.
		{"no seal to lift", rosaU, "case.unseal", m{"authority": "Regla 5"}, "This case is not sealed."},
		{"an authority one too long", rosaU, "case.seal", m{"authority": name(5000)}, "The authority is limited to"},
		{"an open case", danielU, "access.breakGlass", m{"reason": "Necesito revisar el expediente ficticio"}, "needs no break-glass"},
		{"an attorney", attorney, "access.breakGlass", m{"reason": "Necesito revisar el expediente ficticio"}, "role cannot do this"},
		{"a seal", rosaU, "case.seal", m{"authority": "Orden del 1 de marzo"}, ""},
		{"a second seal", rosaU, "case.seal", m{"authority": "Otra orden"}, "already sealed"},
		{"a sealed case", danielU, "access.breakGlass", m{"reason": "Necesito revisar el expediente ficticio"}, ""},
	})

	// Past the last published calendar, whatever needs a court day says so
	// and nothing is guessed.
	clock.Store(pacific("2199-03-01 09:00"))
	run([]step{
		{"no calendar", rosaU, "fee.assess", m{"fee": "GC-FIRST-PAPER", "payerName": "x"}, "calendar"},
		{"no calendar", rosaU, "payment.record", m{"amount": "1.00"}, "calendar"},
		{"no calendar", rosaU, "service.record", served(nil), "calendar"},
		{"no calendar", celia, "order.sign", order(payer, "granted", ""), "calendar"},
		{"no calendar", rosaU, "hearing.continue", m{"reason": "ñ"}, "calendar"},
		{"no calendar", rosaU, "deadline.remind", m{}, "calendar"},
	})
	clock.Store(pacific("2027-03-01 09:00"))
	run([]step{
		{"for good", rosaU, "case.expunge", m{"authority": "Orden final"}, ""},
		{"sealed after that", rosaU, "case.seal", m{"authority": "Orden"}, "expunged"},
		{"unsealed after that", rosaU, "case.unseal", m{"authority": "Orden"}, "expunged"},
		{"an expunged case", danielU, "access.breakGlass", m{"reason": "Necesito revisar el expediente ficticio"}, "There is no such case."},
	})
}

// User Admin's rules: what a stale screen, an unchanged form, or an unknown
// name is told.
func TestAdministrationRules(t *testing.T) {
	wp := newWritePath(t)
	startAPI(t, wp)
	send := func(typ, kind, id string, target, input any) (string, json.RawMessage) {
		t.Helper()
		st := wp.settle(t, moU, typ, kind+":"+id, target, input)
		if st.State != "committed" && st.State != "rejected" {
			t.Errorf("%s: %s %q", typ, st.State, st.LastError)
		}
		return st.Reason, st.Result
	}
	user, group := uuid.NewString(), uuid.NewString()
	person := m{"kind": "staff", "displayName": "Ñusta Ficticia", "initials": "ñf", "roleTitle": "Clerk", "issuer": "https://id.example.invalid", "subject": "ñusta"}
	with := func(base, over m) m {
		out := m{}
		for _, from := range []m{base, over} {
			for k, v := range from {
				out[k] = v
			}
		}
		return out
	}
	named := m{"displayName": "Ñusta Ficticia", "initials": "ñf", "roleTitle": "Clerk"}
	g := m{"name": "Guardia ñ", "description": "", "roles": []string{}, "members": []string{user}}
	steps := []struct {
		typ, kind, id string
		input         m
		want          string
	}{
		{"account.create", "account", user, with(person, m{"kind": "robot"}), "staff or an external reader"},
		{"account.create", "account", user, with(person, m{"initials": "ñfgh"}), "one to three initials"},
		{"account.create", "account", user, with(person, m{"email": "ñ@"}), "not an email address"},
		{"account.create", "account", user, with(person, m{"permissions": []string{"court.levitate"}}), "no such permission: court.levitate"},
		{"account.create", "account", user, person, ""},
		{"account.create", "account", user, with(person, m{"subject": "otra"}), "already exists"},
		{"account.create", "account", uuid.NewString(), person, "already linked"},
		{"account.link", "account", uuid.NewString(), m{"issuer": "https://id.example.invalid", "subject": "nadie"}, "no such account"},
		{"account.update", "account", user, with(named, m{"expectedRevision": 99}), "Someone else changed this"},
		{"account.update", "account", user, with(named, m{"expectedRevision": 1}), "Nothing changed."},
		{"account.setAccess", "account", user, m{"role": "", "groups": []string{uuid.NewString()}, "expectedRevision": 1}, "no longer exists"},
		{"account.setAccess", "account", user, m{"role": "", "expectedRevision": 1}, "Nothing changed."},
		{"account.setAccess", "account", user, m{"role": "clerk", "expectedRevision": 7}, "Someone else changed this"},
		{"account.enable", "account", user, m{"reason": "Vuelve"}, "already active"},
		{"group.create", "group", group, with(g, m{"name": strings.Repeat("ñ", 101)}), "up to 100 characters"},
		{"group.create", "group", group, g, ""},
		{"group.update", "group", group, m{"name": "Guardia ñ", "description": "", "roles": []string{}, "expectedRevision": 9}, "Someone else changed this"},
		{"group.update", "group", group, m{"name": "Guardia ñ", "description": "", "roles": []string{}, "expectedRevision": 2}, "Nothing changed."},
		{"group.update", "group", group, m{"name": "Guardia ñ", "description": "", "roles": []string{"clerk"}, "expectedRevision": 2}, ""},
		{"role.update", "role", "no_such", m{"label": "Ñ", "expectedRevision": "1"}, "no such role"},
	}
	for i, s := range steps {
		t.Run(fmt.Sprintf("%d %s", i, s.typ), func(t *testing.T) {
			target := map[string]string{"account": "userId", "group": "groupId", "role": "role"}[s.kind]
			why, _ := send(s.typ, s.kind, s.id, m{target: s.id}, s.input)
			if (s.want == "") != (why == "") || !strings.Contains(why, s.want) {
				t.Errorf("%q, want %q", why, s.want)
			}
		})
	}
}
