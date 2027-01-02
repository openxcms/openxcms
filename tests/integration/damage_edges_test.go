package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openxcms/internal/api"
	"openxcms/internal/forms"
)

// A database failure during sign-in is never told as the user's own: not as
// a sign-in that did not finish, and not as someone else's.
func TestSignInSurvivesAnyFailedQuery(t *testing.T) {
	e := newSignInEnv(t)
	inner := e.hs.Config.Handler
	var fail atomic.Int32
	var last atomic.Pointer[plan]
	e.hs.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := fail.Load(); n > 0 && (strings.HasSuffix(r.URL.Path, "/auth/callback") || r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/auth/session")) {
			ctx, p := withPlan(r.Context(), int(n))
			last.Store(p)
			r = r.WithContext(ctx)
		}
		inner.ServeHTTP(w, r)
	})
	rosa := e.browser()
	if s, _ := e.signIn(rosa, "rosa.okafor", ""); s != 303 {
		t.Fatalf("sign-in: %d", s)
	}
	for name, try := range map[string]func() int{
		"a new session": func() int { s, _ := e.signIn(e.browser(), "rosa.okafor", ""); return s },
		"another in the same browser": func() int {
			b := e.browser()
			fail, was := &fail, fail.Load()
			fail.Store(0)
			e.signIn(b, "rosa.okafor", "")
			fail.Store(was)
			s, _ := e.signIn(b, "rosa.okafor", "")
			return s
		},
		"the same session, proved again": func() int { s, _ := e.signIn(rosa, "rosa.okafor", "&stepUp=1"); return s },
		"still here":                     func() int { return e.post(rosa, "/api/v1/auth/session", e.hs.URL, "") },
	} {
		for i := int32(1); ; i++ {
			// Each query fails when it is sent, and then when it is read.
			hit := ""
			for range 2 {
				fail.Store(i)
				s := try()
				fail.Store(0)
				_, hit = last.Load().queries()
				if hit != "" && s < 500 {
					t.Errorf("%s: query %d failed and the answer was %d: %s", name, i, s, strings.Join(strings.Fields(hit), " "))
				} else if hit == "" && s >= 400 {
					t.Errorf("%s, with nothing failing: %d", name, s)
				}
			}
			if hit == "" {
				break
			}
		}
	}
}

// The API's listener stops with an error, to be started again, when it
// cannot listen or its connection is lost, and goes on through any other
// failure.
func TestTheAPIsListenerFails(t *testing.T) {
	wp := newWritePath(t)
	srv := func() *api.Server {
		return api.New(api.Config{Queue: wp.queue, Replica: wp.replica, Annotation: wp.annot, Auth: api.DevSessions{Replica: wp.replica}, Forms: wp.lib})
	}
	for i := 1; i <= 12; i++ {
		ctx, stop := context.WithTimeout(wp.ctx, 300*time.Millisecond)
		ctx, p := withPlan(ctx, i)
		err := srv().Run(ctx)
		if _, hit := p.queries(); err == nil && strings.Contains(hit, "openxcms_command_done") {
			t.Errorf("it went on without listening: %s", hit)
		}
		stop()
	}
	// A lost connection.
	ctx, stop := context.WithTimeout(wp.ctx, 20*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv().Run(ctx) }()
	const listeners = `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname = current_database() AND query = 'LISTEN openxcms_delivery_ready' AND pid <> pg_backend_pid()
		AND application_name = current_setting('application_name')
		AND backend_start > $1`
	began := time.Now().Add(-5 * time.Second)
	waitFor(t, func() bool { return wp.count(t, wp.queue.Pool, listeners, began) > 0 })
	select {
	case err := <-done:
		if err == nil {
			t.Error("a lost connection was not reported")
		}
	case <-ctx.Done():
		t.Error("it went on listening to a connection that was gone")
	}
}

// A court record that cannot be read is a failure to look into, never a
// change half made and never a reason given to the user.
func TestDamagedRecordsChangeNothing(t *testing.T) {
	wp := newWritePath(t)
	at := pacific("2027-03-01 09:00")
	var early atomic.Bool
	wp.proc.Now = func() time.Time {
		if early.Load() {
			return time.Date(1890, 1, 2, 12, 0, 0, 0, time.UTC) // before the court's first calendar
		}
		return at
	}
	base := startAPI(t, wp)
	filer, clerk, judge := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, celia)
	caseID, _ := openCase(t, wp, filer, clerk, wp.client(t, base, configManager))
	waiting := mustCommit(t, wp, filer, m{"type": "filing.submit", "requestId": "second", "input": wp.packet(t, "GC-PETITION-PACKET")})["filingId"].(string)
	mustCommit(t, wp, clerk, m{"type": "hearing.set", "requestId": "h", "target": m{"list": caseID}})
	one := func(q string, args ...any) (s string) {
		t.Helper()
		if err := wp.primary.Pool.QueryRow(wp.ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return s
	}
	fee := one(`SELECT obligation_id::text FROM obligation WHERE case_id::text = $1 LIMIT 1`, caseID)
	packet, _ := wp.lib.Packet("FW-ORDER-PACKET")
	form := wp.lib.Forms[packet.Forms[0].Form]
	order := m{"packet": packet.Code, "lang": "en", "forms": []forms.FormValues{{Code: form.Code, Edition: form.Edition, Values: map[string]forms.Value{"judge": {Text: "Test judge"},
		"ordered_on": {Text: "2027-03-01"}, "applicant_name": {Text: one(`SELECT payer_name FROM obligation WHERE obligation_id::text = $1`, fee)}, "decision": {Text: "granted"}}}}}
	signed := mustCommit(t, wp, judge, m{"type": "order.sign", "requestId": "sign", "target": m{"caseId": caseID}, "input": order})
	mustCommit(t, wp, clerk, m{"type": "payment.record", "requestId": "pay", "target": m{"list": fee}, "input": m{"amount": "1.00"}})
	paid := one(`SELECT transaction_id::text FROM ledger_transaction WHERE case_id::text = $1 AND kind = 'payment'`, caseID)
	hearing := one(`SELECT hearing_id::text FROM hearing WHERE case_id::text = $1`, caseID)
	events := func() int {
		return wp.count(t, wp.primary.Pool, `SELECT (SELECT count(*) FROM case_event) + (SELECT count(*) FROM docket_entry) + (SELECT count(*) FROM ledger_transaction)`)
	}
	onCase := m{"caseId": caseID}
	commands := []struct {
		who, typ, key string
		target, input any
	}{
		{rosaU, "filing.accept", waiting, m{"filingId": waiting}, m{}},
		{rosaU, "hearing.set", caseID, onCase, m{}},
		{rosaU, "hearing.outcome", caseID, m{"caseId": caseID, "hearingId": hearing}, m{"outcome": "held"}},
		{rosaU, "fee.assess", caseID, onCase, m{"fee": "GC-FIRST-PAPER", "payerName": "Zoë"}},
		{rosaU, "fee.waive", caseID, m{"caseId": caseID, "obligationId": fee}, m{"orderDocument": nowhere}},
		{rosaU, "ledger.reverse", caseID, m{"caseId": caseID, "obligationId": fee}, m{"transactionId": paid, "reason": "Corrección"}},
		{celia, "order.sign", caseID, onCase, order},
		{rosaU, "order.enter", caseID, onCase, m{"orderId": signed["orderId"]}},
		{rosaU, "deadline.remind", caseID, onCase, m{}},
	}
	nothing := func(what string) {
		t.Helper()
		was := events()
		for _, c := range commands {
			st := wp.settle(t, c.who, c.typ, c.key, c.target, c.input)
			if st.State == "committed" || events() != was {
				t.Errorf("%s: %s was done: %s, %d events for %d", what, c.typ, st.State, events(), was)
			}
		}
	}
	early.Store(true)
	nothing("before the first calendar")
	early.Store(false)

	change := func(q string, args ...any) {
		t.Helper()
		tx, err := wp.primary.Pool.Begin(wp.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(wp.ctx)
		// As a hand that went around the guards would.
		for _, table := range []string{"case_type_version", "filing_document", "document_version", "court_case"} {
			if _, err := tx.Exec(wp.ctx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx.Exec(wp.ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if err := tx.Commit(wp.ctx); err != nil {
			t.Fatal(err)
		}
	}
	good := one(`SELECT definition::text FROM case_type_version WHERE case_type_version_id = (SELECT case_type_version_id FROM court_case WHERE case_id::text = $1)`, caseID)
	where := ` WHERE case_type_version_id = (SELECT case_type_version_id FROM court_case WHERE case_id::text = $1)`
	first := commands[:1]
	commands = commands[:2] // every command reads the definition the same way
	for name, edit := range map[string]string{
		"no definition":            `'"ñ"'::jsonb`,
		"a definition of nothing":  `'{}'::jsonb`,
		"a definition not its own": `replace(definition::text, '"label": "', '"label": "Ñ ')::jsonb`,
	} {
		// The worker keeps the versions it has read, so each damaged one is read by a new worker.
		wp.proc.Handlers = nil
		change(`UPDATE case_type_version SET definition = `+edit+where, caseID)
		wp.proc.Handlers = handlers(wp.lib)
		nothing(name)
		change(`UPDATE case_type_version SET definition = $2::jsonb`+where, caseID, good)
	}
	commands = first

	// Papers that are not the packet's.
	change(`UPDATE filing SET packet_code = 'FW-ORDER-PACKET' WHERE filing_id::text = $1`, waiting)
	nothing("a packet that opens nothing")
	change(`UPDATE filing SET packet_code = 'Ñ' WHERE filing_id::text = $1`, waiting)
	nothing("a packet nobody has")
	change(`UPDATE filing SET packet_code = 'GC-PETITION-PACKET' WHERE filing_id::text = $1`, waiting)
	bad, err := wp.objects.Put(wp.ctx, []byte("ñ, no a form"))
	if err != nil {
		t.Fatal(err)
	}
	stored := one(`SELECT storage_ref FROM document_version v JOIN filing_document d USING (document_version_id) WHERE d.filing_id::text = $1 AND d.kind = 'form' ORDER BY position LIMIT 1`, waiting)
	point := `UPDATE document_version SET storage_ref = $2, sha256 = decode(substr($2, 8), 'hex') WHERE document_version_id = (SELECT document_version_id FROM filing_document WHERE filing_id::text = $1 AND kind = 'form' ORDER BY position LIMIT 1)`
	change(point, waiting, string(bad))
	nothing("a form that is no form")
	change(point, waiting, stored)

	// The court's own clock.
	change(`UPDATE court SET time_zone = 'Ñ/Nowhere'`)
	wp.waitReplica(t, wp.lastLSN(t))
	for path, want := range map[string]int{"/cases/" + caseID: 503, "/deadline-lists": 503, "/hearing-week": 200, "/reports/caseload": 503} {
		if code := clerk.do("GET", path, "", nil, nil); code != want {
			t.Errorf("%s in a court with no clock: %d, want %d", path, code, want)
		}
	}
}

// Word of a colleague's note, and of a change to the record, is passed on
// as well as it can be: a query that fails on the way loses that one word,
// and the listener goes on to the next.
func TestLiveWordSurvivesAnyFailedQuery(t *testing.T) {
	wp := newWritePath(t)
	at := pacific("2027-03-01 09:00")
	wp.proc.Now = func() time.Time { return at }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	for i := 1; i <= 24; i++ {
		ctx, stop := context.WithTimeout(wp.ctx, 20*time.Second)
		pctx, _ := withPlan(ctx, i)
		srv := api.New(api.Config{Queue: wp.queue, Replica: wp.replica, Annotation: wp.annot, Auth: api.DevSessions{Replica: wp.replica}, Forms: wp.lib, ReadWait: 50 * time.Millisecond})
		hs := httptest.NewServer(srv)
		done := make(chan error, 1)
		go func() { done <- srv.Run(pctx) }()
		judge := wp.client(t, hs.URL, celia)
		time.Sleep(100 * time.Millisecond)
		note := func(what string) {
			_, id := clerk.command(m{"type": "note.flag", "requestId": fmt.Sprint(what, i), "target": m{"list": caseID}, "input": m{"table": "court_case", "text": what + " ñ", "recipients": []any{m{"userId": celia}}}})
			clerk.outcome(id)
		}
		note("primera")
		note("segunda")
		wp.settle(t, rosaU, "deadline.remind", caseID, m{"caseId": caseID}, m{})
		time.Sleep(150 * time.Millisecond)
		stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("query %d: the listener did not stop", i)
		}
		judge.events.CloseNow()
		hs.Close()
	}
}
