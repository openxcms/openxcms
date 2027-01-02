package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/internal/delivery"
	"openxcms/internal/migrate"
	"openxcms/internal/olap"
	"openxcms/internal/publicreplica"
	"openxcms/internal/publicview"
	"openxcms/internal/queue"
	"openxcms/internal/store"
)

// eachFailure runs a background job with its first query failing, then its
// second, and so on. Every failure must come back as an error, or the job
// would seem done; the first run without one must succeed.
func eachFailure(t *testing.T, name string, job func(ctx context.Context) error) {
	t.Helper()
	step := 0
	for i := 1; i < 1e6; i += step { // every one of the first 20, then a sample
		ctx, p := withPlan(context.Background(), i)
		err := job(ctx)
		_, hit := p.queries()
		if step = 1 + i/20; p.again {
			step = 0
		}
		if hit == "" {
			if err != nil {
				t.Errorf("%s, with nothing failing: %v", name, err)
			}
			if i == 1 && step > 0 && p.fail == 1 {
				t.Errorf("%s made no query to fail", name)
			}
			return
		}
		if err == nil {
			t.Errorf("%s: query %d failed and nobody was told: %s", name, i, strings.Join(strings.Fields(hit), " "))
		}
	}
	t.Errorf("%s never ran whole", name)
}

func TestJobsReportEveryFailedQuery(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager))

	n := 0
	eachFailure(t, "rebuild the public projection", func(ctx context.Context) error {
		n++ // another county each time, so there is always something to build
		_, err := publicview.Policy{Practices: pilotPolicy.Practices, County: fmt.Sprintf("Ñandú %d", n)}.Rebuild(ctx, wp.primary.Pool, time.Now())
		return err
	})
	if got := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM public_case WHERE case_id::text = $1 AND county = $2`, caseID, fmt.Sprintf("Ñandú %d", n)); got != 1 {
		t.Errorf("%d public cases under the last policy", got)
	}

	st := configStore(t, wp.ctx)
	replica, err := store.OpenReplica(wp.ctx, os.Getenv("OPENXCMS_REPLICA_URL"), store.Options{Tracer: faults{}})
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Pool.Close()
	config := &store.Config{Pool: st.Pool}
	eachFailure(t, "copy the schema", func(ctx context.Context) error {
		if _, err := st.Pool.Exec(wp.ctx, `UPDATE editor_column SET data_type = 'ñ' WHERE relation_name = 'court'`); err != nil {
			t.Fatal(err)
		}
		_, err := dataarea.SyncSchema(ctx, replica, config)
		return err
	})
	if got := wp.count(t, st.Pool, `SELECT count(*) FROM editor_column WHERE data_type = 'ñ'`); got != 0 {
		t.Errorf("%d columns were not brought up to date", got)
	}
	eachFailure(t, "sync the catalog", st.Sync)
	item := st.Catalog.Item("primary")
	eachFailure(t, "read an item's history", func(ctx context.Context) error {
		_, err := st.History(ctx, item, 5)
		return err
	})
	if _, err := queue.Enqueue(wp.ctx, wp.queue, queue.Submission{Authority: rosaU, RequestID: "medida-ñ", PartitionKey: "ñ", Body: queue.Body{Type: "nothing.runs"}}); err != nil {
		t.Fatal(err)
	}
	eachFailure(t, "measure the queue", func(ctx context.Context) error {
		_, err := queue.Measure(ctx, wp.queue)
		return err
	})
	now := time.Now()
	eachFailure(t, "set up the examples", func(ctx context.Context) error {
		if _, err := st.Pool.Exec(wp.ctx, `TRUNCATE integration_revision, integration_run CASCADE`); err != nil {
			t.Fatal(err)
		}
		return dataarea.Demo(ctx, st.Pool, time.UTC, now)
	})
	runs := &dataarea.Runs{Pool: st.Pool, Zone: time.UTC, Run: dataarea.Simulate, Simulated: true}
	later := now
	eachFailure(t, "run the integrations", func(ctx context.Context) error {
		later = later.AddDate(0, 0, 32) // everything is due again
		return runs.Tick(ctx, later)
	})
	eachFailure(t, "list the staff", func(ctx context.Context) error {
		_, err := configarea.DevAdmin{Replica: wp.replica}.Users(ctx)
		return err
	})

	// A queue message's text, however it failed, is stored and counted.
	cmd, err := wp.submit(t, celia, "req-garbled", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wp.queue.Pool.Exec(wp.ctx, `UPDATE delivery SET state = 'sent', sent_at = now(); INSERT INTO delivery (outbox_id, topic, payload, command_id, created_at) VALUES (900001, 'ñ', '{}', $1, now())`, pgx.QueryExecModeSimpleProtocol, cmd.ID.String()); err != nil {
		t.Fatal(err)
	}
	w := &delivery.Worker{Queue: wp.queue, Retry: queue.Retry{MaxAttempts: 1, Backoff: func(int) time.Duration { return 0 }}, Senders: map[string]delivery.Sender{"ñ": delivery.SenderFunc(func(context.Context, delivery.Message) error {
		return errors.New("rechazado \xff\x00 " + strings.Repeat("字", 3000))
	})}}
	if did, err := w.Once(wp.ctx); !did || err != nil {
		t.Fatal(did, err)
	}
	if got := wp.count(t, wp.queue.Pool, `SELECT char_length(error) FROM delivery_attempt WHERE outbox_id = 900001`); got != 2000 {
		t.Errorf("%d characters of the failure were kept", got)
	}
}

// The delivery worker sends what is waiting, wakes for what comes later,
// goes on after a failed query, and stops when it is told to.
func TestDeliveryRunsUntilStopped(t *testing.T) {
	wp := newWritePath(t)
	cmd, err := wp.submit(t, celia, "req-run", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(id int) {
		if _, err := wp.queue.Pool.Exec(wp.ctx, `INSERT INTO delivery (outbox_id, topic, payload, command_id, created_at) VALUES ($1, 'ñ', '{}', $2, now())`, id, cmd.ID); err != nil {
			t.Fatal(err)
		}
	}
	sent := make(chan int64, 10)
	log := &syncBuffer{}
	w := &delivery.Worker{Queue: wp.queue, Poll: 50 * time.Millisecond, Log: slog.New(slog.NewTextHandler(log, nil)),
		Senders: map[string]delivery.Sender{"ñ": delivery.SenderFunc(func(_ context.Context, m delivery.Message) error { sent <- m.OutboxID; return nil })}}
	add(1)
	ctx, stop := context.WithCancel(wp.ctx)
	ctx, _ = withPlan(ctx, 3) // after LISTEN: the worker's own first queries
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	next := func(want int64) {
		t.Helper()
		for {
			select {
			case got := <-sent:
				if got == want {
					return // an earlier one may come twice, after the failed query
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("message %d was not sent", want)
			}
		}
	}
	next(1)
	add(2)
	next(2)
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("stopped with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not stop")
	}
	if err := (&delivery.Worker{Queue: wp.queue}).Run(ctx); err == nil {
		t.Error("a worker that could not listen reported nothing")
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// A mailed notice is confirmed once, whatever day it is sent again.
func TestMailedNoticeIsConfirmedOnce(t *testing.T) {
	wp := newWritePath(t)
	notice, caseID := uuid.NewString(), uuid.NewString()
	payload, _ := json.Marshal(map[string]string{"noticeId": notice, "caseId": caseID})
	day := "2027-02-01"
	printed := 0
	var refuse error
	s := delivery.MailSender{Queue: wp.queue, Today: func() string { return day }, Print: func(context.Context, delivery.Message) error { printed++; return refuse }}
	sent := func() int {
		return wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE request_id = $1`, "mail-"+notice)
	}
	refuse = errors.New("sin papel")
	if err := s.Send(wp.ctx, delivery.Message{Payload: payload}); !errors.Is(err, refuse) || sent() != 0 {
		t.Errorf("service was confirmed for a letter that was not printed: %v, %d", err, sent())
	}
	refuse = nil
	for _, day = range []string{"2027-02-01", "2027-02-01", "2027-02-02"} {
		if err := s.Send(wp.ctx, delivery.Message{Payload: payload}); err != nil || sent() != 1 {
			t.Errorf("%s: %v, %d confirmations", day, err, sent())
		}
	}
	for _, bad := range []string{``, `[]`, `{}`, `{"noticeId":"ñ"}`, `{"caseId":"ñ"}`, `{"noticeId":5,"caseId":"x"}`} {
		if err := s.Send(wp.ctx, delivery.Message{Payload: json.RawMessage(bad)}); err == nil {
			t.Errorf("%q was mailed", bad)
		}
	}
	if printed != 4 {
		t.Errorf("printed %d times", printed)
	}
}

// Data mail goes only to an active staff member's own address.
func TestDataMailAddress(t *testing.T) {
	wp := newWritePath(t)
	e := dataarea.Email{Endpoint: "https://127.0.0.1:1/mail", Token: "ficha-ficticia", From: "tribunal@example.test", Origin: "https://court.example.invalid", Replica: wp.replica}
	if err := e.Send(wp.ctx, "c", rosaU, "k"); err == nil || strings.Contains(err.Error(), e.Token) {
		t.Errorf("a mail service that is down: %v", err)
	}
	if err := e.Send(wp.ctx, "c", uuid.NewString(), "k"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("nobody: %v", err)
	}
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE app_user SET email = 'Zoë sin arroba' WHERE user_id = $1`, rosaU); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM app_user WHERE email = 'Zoë sin arroba'`) == 1
	})
	if err := e.Send(wp.ctx, "c", rosaU, "k"); err == nil || err.Error() != "invalid staff email" {
		t.Errorf("an address that is not one: %v", err)
	}
}

// Following the schema copies a change without a restart, and reports a
// replica that does not answer.
func TestFollowSchema(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	u := os.Getenv("OPENXCMS_REPLICA_URL")
	if u == "" {
		t.Skip("requires replica")
	}
	st := configStore(t, ctx)
	replica, err := store.OpenReplica(ctx, u, store.Options{Tracer: faults{}})
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Pool.Close()
	log := &syncBuffer{}
	fctx, _ := withPlan(ctx, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		dataarea.FollowSchema(fctx, replica, &store.Config{Pool: st.Pool}, 20*time.Millisecond, slog.New(slog.NewTextHandler(log, nil)))
	}()
	waitFor(t, func() bool { return strings.Contains(log.String(), "editor schema refreshed") })
	stop()
	<-done
	if !strings.Contains(log.String(), "sync editor schema") {
		t.Errorf("the failed first copy was not logged: %s", log)
	}
}

// Migrations that fail leave their file unrecorded, and one changed after
// it was applied is refused.
func TestMigrationsThatFail(t *testing.T) {
	conn, ctx := connect(t)
	file := func(sql string) fstest.MapFS {
		return fstest.MapFS{"primary/0001_ñ.sql": {Data: []byte("CREATE TABLE señal (id int);")}, "primary/0002_b.sql": {Data: []byte(sql)}}
	}
	files := func(sql string) (migrate.Result, error) { return migrate.Apply(ctx, conn, file(sql), "primary") }
	r, err := files("CREATE TABLE otra (id int); SELECT 1/0;")
	if err == nil || !strings.Contains(err.Error(), "0002_b.sql") || len(r.Applied) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = files("CREATE TABLE otra (id int);"); err != nil || len(r.Applied) != 1 || len(r.Skipped) != 1 {
		t.Fatalf("after the repair: %+v %v", r, err)
	}
	if _, err = files("CREATE TABLE otra (id bigint);"); err == nil || !strings.Contains(err.Error(), "changed after it was applied") {
		t.Errorf("a changed file: %v", err)
	}
	if _, err := migrate.Apply(ctx, conn, fstest.MapFS{}, "nada"); err == nil {
		t.Error("a set that does not exist was applied")
	}
	t.Setenv("OPENXCMS_ENV", "PROD")
	if _, err := migrate.Apply(ctx, nil, migrate.Dir("../.."), "dev-seed"); err == nil || !strings.Contains(err.Error(), "OPENXCMS_ENV=DEV") {
		t.Errorf("fictional data outside development: %v", err)
	}
}

// Names go into the replication statements as they are, so only plain ones do.
func TestReplicationNames(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []string{"", "ñ", "a; DROP TABLE x", `a"b`, "a b", "A-1"} {
		for what, err := range map[string]error{"publish": publicreplica.Publish(ctx, nil, bad), "unpublish": publicreplica.Unpublish(ctx, nil, bad), "unsubscribe": publicreplica.Unsubscribe(ctx, nil, bad),
			"subscribe": publicreplica.Subscribe(ctx, nil, bad, "ok", ""), "subscribe to": publicreplica.Subscribe(ctx, nil, "ok", bad, "")} {
			if err == nil {
				t.Errorf("%s %q was accepted", what, bad)
			}
		}
	}
}

// warehouse stands in for ClickHouse: it takes the loader's statements over
// HTTP, counts the rows, and can answer one statement with an error.
type warehouse struct {
	mu       sync.Mutex
	rows     []string
	log      []string
	fail     string // the start of the statement to refuse
	miscount bool
}

func (h *warehouse) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	q, body := r.URL.Query().Get("query"), ""
	if b, err := io.ReadAll(r.Body); err == nil {
		body = string(b)
	}
	verb := strings.Join(strings.Fields(q)[:min(3, len(strings.Fields(q)))], " ")
	h.log = append(h.log, verb)
	if h.fail != "" && strings.HasPrefix(strings.TrimSpace(q), h.fail) {
		http.Error(w, "fila privada "+body, http.StatusInternalServerError)
		return
	}
	switch {
	case strings.HasPrefix(q, "INSERT"):
		h.rows = append(h.rows, strings.Split(strings.TrimSpace(body), "\n")...)
	case strings.HasPrefix(q, "SELECT count()"):
		hearings, ids := 0, map[string]bool{}
		for _, l := range h.rows {
			var f struct {
				ID string  `json:"case_id"`
				H  []int64 `json:"hearing_us"`
			}
			if json.Unmarshal([]byte(l), &f) == nil {
				hearings += len(f.H)
				ids[f.ID] = true
			}
		}
		n := len(h.rows)
		if h.miscount {
			n++
		}
		fmt.Fprintf(w, "%d\t%d\t%d\n", n, len(ids), hearings)
	}
}

func TestWarehouseLoad(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "h", "target": map[string]string{"list": caseID}})["lsn"].(string))
	h := &warehouse{}
	srv := httptest.NewServer(h)
	defer srv.Close()
	l, err := olap.NewLoader(olap.Config{URL: srv.URL + "/analytics", User: "loader", Dev: true})
	if err != nil {
		t.Fatal(err)
	}
	load := func(ctx context.Context) (olap.Snapshot, error) {
		h.mu.Lock()
		h.rows, h.log = nil, nil
		h.mu.Unlock()
		return l.Refresh(ctx, wp.replica)
	}
	s, err := load(wp.ctx)
	if err != nil || s.Rows != 1 || s.Hearings != 1 || s.ReplayLSN == "" || len(h.rows) != 1 || !strings.Contains(h.rows[0], caseID) {
		t.Fatalf("%+v %v, rows %v", s, err, h.rows)
	}
	if last := h.log[len(h.log)-2:]; !strings.HasPrefix(last[0], "EXCHANGE TABLES") || !strings.HasPrefix(last[1], "DROP TABLE") {
		t.Errorf("the load ended with %v", last)
	}
	for _, stmt := range []string{"CREATE", "INSERT", "SELECT count()", "EXCHANGE", "DROP"} {
		h.fail = stmt
		_, err := load(wp.ctx)
		if err == nil || strings.Contains(err.Error(), "privada") || strings.Contains(err.Error(), caseID) {
			t.Errorf("%s refused: %v", stmt, err)
		}
		if stmt != "EXCHANGE" && stmt != "DROP" && strings.Contains(strings.Join(h.log, "\n"), "EXCHANGE") {
			t.Errorf("%s refused, and the half-made table was published", stmt)
		}
	}
	h.fail, h.miscount = "", true
	if _, err := load(wp.ctx); err == nil || !strings.Contains(err.Error(), "mismatch") || strings.Contains(strings.Join(h.log, "\n"), "EXCHANGE") {
		t.Errorf("a wrong count: %v", err)
	}
	h.miscount = false
	if _, err := l.Refresh(wp.ctx, &store.Replica{Pool: wp.primary.Pool}); err == nil || !strings.Contains(err.Error(), "streaming reporting replica") {
		t.Errorf("loading from the primary: %v", err)
	}
	eachFailure(t, "load the warehouse", func(ctx context.Context) error { _, err := load(ctx); return err })
}
