package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/delivery"
	"openxcms/internal/processor"
	"openxcms/internal/queue"
)

// A database can fail between any two statements. These helpers repeat what
// the other tests do, with the first query failing, then the second, and so
// on, and check each time that the failure is reported: a command returns an
// error, so its transaction is rolled back and it is retried, and a page
// answers 5xx, never a partial record as if it were whole.
//
// A shape (a command type or route, and its queries in order) is swept once
// in a run. OPENXCMS_TEST_FAULTS=off leaves the sweeps out.

type faultKey struct{}

// plan fails the step numbered fail (from 1; 0 fails none). Sending a query is
// a step, and so is reading its answer (unreadable_test.go).
type plan struct {
	mu    sync.Mutex
	seen  int
	fail  int
	hit   string // the query that failed, or whose answer did
	shape hash.Hash
	again bool // the query has another way to fail: try the same step once more
}

func (p *plan) queries() (int, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seen, p.hit
}

// faults is the tracer of the tests' pools. A query whose context is already
// done is never sent, so the connection and its transaction stay usable.
type faults struct{}

func (faults) TraceQueryStart(ctx context.Context, c *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	p, _ := ctx.Value(faultKey{}).(*plan)
	if p == nil || strings.EqualFold(d.SQL, "rollback") || strings.HasPrefix(d.SQL, "rollback to") {
		return ctx
	}
	if !p.step(d.SQL, d.SQL) {
		lend(c, p, d.SQL)
		return ctx
	}
	// A query can fail when it is sent, or be given up, which the driver may
	// tell only when its rows are read. It fails each way in turn, and the
	// sweeps repeat a step so that each query has failed both ways.
	n, _ := failedBefore.LoadOrStore(d.SQL, new(atomic.Int32))
	if turn := n.(*atomic.Int32).Add(1); turn%2 == 1 {
		p.again = turn == 1
		if n := len(d.Args); n > 0 {
			if _, option := d.Args[n-1].(pgx.QueryExecMode); !option {
				was := d.Args[n-1]
				d.Args[n-1] = make(chan int) // no parameter of any type
				return context.WithValue(ctx, spoiledKey{}, func() { d.Args[n-1] = was })
			}
		} else if c.PgConn().TxStatus() != 'E' {
			_ = c.DeallocateAll(context.Background()) // it must be prepared again, which cannot be done
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	cancel(errors.New("the test made this query fail"))
	return ctx
}

// failedBefore counts how often each query was made to fail.
var failedBefore sync.Map

// spoiledKey carries what puts a spoiled parameter back, since the caller may
// use its list again.
type spoiledKey struct{}

func (faults) TraceQueryEnd(ctx context.Context, c *pgx.Conn, _ pgx.TraceQueryEndData) {
	if restore, ok := ctx.Value(spoiledKey{}).(func()); ok {
		restore()
	}
	takeBack(c)
}

func withPlan(ctx context.Context, fail int) (context.Context, *plan) {
	p := &plan{fail: fail, shape: sha256.New()}
	return context.WithValue(ctx, faultKey{}, p), p
}

var sweepsOff = os.Getenv("OPENXCMS_TEST_FAULTS") == "off"

// swept holds the shapes already swept in this run.
var swept sync.Map

func fresh(name string, p *plan) bool {
	_, old := swept.LoadOrStore(fmt.Sprintf("%s %x", name, p.shape.Sum(nil)), true)
	return !old
}

// sweepCommands makes every query of every command fail in turn, in a
// savepoint that is undone, before the command runs for real.
func sweepCommands(hs map[string]processor.Handler) map[string]processor.Handler {
	if sweepsOff {
		return hs
	}
	out := map[string]processor.Handler{}
	for kind, h := range hs {
		out[kind] = func(ctx context.Context, env *processor.Env) (any, string, error) {
			try := func(fail int) (*plan, error, error) {
				sp, err := env.Tx.Begin(ctx)
				if err != nil {
					return nil, nil, err
				}
				e := *env // the attempt's own changes and after-commit work
				e.Tx = sp
				c, p := withPlan(ctx, fail)
				_, _, herr := h(c, &e)
				return p, herr, sp.Rollback(ctx)
			}
			p, _, err := try(0)
			if err != nil {
				return nil, "", err
			}
			if n, _ := p.queries(); fresh(kind, p) {
				for i := 1; i <= n; i++ {
					q, herr, err := try(i)
					if err != nil {
						return nil, "", err
					}
					if _, hit := q.queries(); hit != "" && herr == nil {
						swallowed(kind, i, hit)
					}
					if q.again {
						i--
					}
				}
			}
			return h(ctx, env)
		}
	}
	return out
}

// lost collects failures that a command or page did not report.
var lost struct {
	sync.Mutex
	all []string
}

// failsSafe are the queries whose failure is not reported as one, on purpose:
// a development user who cannot be checked is not signed in, and a sign-in
// clears old rows as a courtesy.
var failsSafe = []string{
	"SELECT user_id::text FROM app_user WHERE user_id = as_id($1) AND status = 'active'",
	"SELECT * FROM (SELECT u.user_id::text, u.display_name, u.role_title,", // the configuration area's System Admin
	"DELETE FROM oidc_signin WHERE expires_at < now()",
	"DELETE FROM web_session WHERE expires_at < now()",
}

func swallowed(what string, i int, sql string) {
	sql = strings.Join(strings.Fields(sql), " ")
	if slices.ContainsFunc(failsSafe, func(q string) bool { return strings.HasPrefix(sql, q) }) {
		return
	}
	lost.Lock()
	defer lost.Unlock()
	lost.all = append(lost.all, fmt.Sprintf("%s, query %d: %s", what, i, sql))
}

func reportLost() int {
	lost.Lock()
	defer lost.Unlock()
	for _, l := range lost.all {
		fmt.Fprintln(os.Stderr, "a failed query was not reported:", l)
	}
	return len(lost.all)
}

type call struct {
	method, uri string
	header      http.Header // with the host under X-Test-Host
	body        []byte
}

func (c call) with(ctx context.Context, h http.Handler) *httptest.ResponseRecorder {
	r := httptest.NewRequest(c.method, c.uri, bytes.NewReader(c.body)).WithContext(ctx)
	r.Header = c.header.Clone()
	r.Host = r.Header.Get("X-Test-Host")
	r.Header.Del("X-Test-Host")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var reID = regexp.MustCompile(`/[^/]*[0-9][^/]*`)

func (c call) route() string {
	return c.method + " " + reID.ReplaceAllString(strings.SplitN(c.uri, "?", 2)[0], "/{id}")
}

// sweep repeats a page once whole, then once for each of its queries.
func (c call) sweep(ctx context.Context, h http.Handler) {
	pctx, p := withPlan(ctx, 0)
	c.with(pctx, h)
	n, _ := p.queries()
	if !fresh(c.route(), p) {
		return
	}
	for i := 1; i <= n; i++ {
		fctx, q := withPlan(ctx, i)
		w := c.with(fctx, h)
		if _, hit := q.queries(); hit != "" && w.Code < 500 {
			swallowed(c.route(), i, hit)
		}
		if q.again {
			i--
		}
	}
}

// save makes a write's queries fail in turn until an attempt meets no
// failure, and answers with that attempt: whatever the test checks next
// shows that the failed ones left nothing behind.
func (c call) save(ctx context.Context, h http.Handler) *httptest.ResponseRecorder {
	for i := 1; ; i++ {
		fctx, q := withPlan(ctx, i)
		w := c.with(fctx, h)
		_, hit := q.queries()
		if hit == "" {
			return w
		}
		if w.Code == http.StatusAccepted && strings.Contains(hit, "FROM command_status") {
			continue // accepted; only the early word of a finished command was lost
		}
		if w.Code < 500 {
			swallowed(c.route(), i, hit)
			if w.Code != http.StatusUnauthorized {
				return w // it may have been saved
			}
		}
		if q.again {
			i--
		}
	}
}

// sweepAll is sweepReads for a service that writes its own database.
func sweepAll(t *testing.T, h http.Handler) http.Handler {
	if sweepsOff {
		return h
	}
	return sweepReads(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			h.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			h.ServeHTTP(w, r)
			return
		}
		c := call{r.Method, r.URL.RequestURI(), r.Header.Clone(), body}
		c.header.Set("X-Test-Host", r.Host)
		a := c.save(r.Context(), h)
		for k, v := range a.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(a.Code)
		_, _ = w.Write(a.Body.Bytes())
	}))
}

// sweepReads repeats each page the test read, after the test, with each of
// its queries failing in turn.
func sweepReads(t *testing.T, h http.Handler) http.Handler {
	if sweepsOff {
		return h
	}
	var mu sync.Mutex
	calls := map[string]call{}
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, c := range calls {
			c.sweep(context.Background(), h)
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.Header.Get("Upgrade") == "" && !strings.HasSuffix(r.URL.Path, "/events") {
			c := call{method: r.Method, uri: r.URL.RequestURI(), header: r.Header.Clone()}
			c.header.Set("X-Test-Host", r.Host)
			mu.Lock()
			calls[r.URL.RequestURI()+r.Header.Get("Cookie")] = c
			mu.Unlock()
		}
		h.ServeHTTP(w, r)
	})
}

// Whichever of the processor's own queries fails, on either database, the
// filing ends up committed exactly once and its messages handed off once.
func TestFilingSurvivesAnyFailedQuery(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Retry.MaxAttempts = 1000
	for i := 1; ; i++ {
		req := fmt.Sprintf("req-fault-%d", i)
		cmd, err := wp.submit(t, celia, req, uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
		if err != nil {
			t.Fatal(err)
		}
		ctx, p := withPlan(wp.ctx, i)
		_, _ = wp.proc.RunOnce(ctx)
		n, hit := p.queries()
		for range 3 { // with the database back
			if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
				t.Fatalf("query %d (%s): %v", i, hit, err)
			}
		}
		if err := wp.proc.HandOff(wp.ctx); err != nil {
			t.Fatal(err)
		}
		if s := wp.status(t, cmd.ID); s.State != "committed" || s.CommitLSN == "" {
			t.Errorf("query %d (%s): %+v", i, hit, s)
		}
		if got := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing`); got != i {
			t.Fatalf("query %d (%s): %d filings after %d were sent", i, hit, got, i)
		}
		if got := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery WHERE command_id = $1 AND topic = 'filing.received'`, cmd.ID); got != 1 {
			t.Errorf("query %d (%s): %d receipts handed off", i, hit, got)
		}
		if hit == "" {
			if n < 20 {
				t.Errorf("only %d queries were made to fail", n)
			}
			return
		}
	}
}

// A message is not lost when a query of the delivery worker fails. It may be
// sent again if the record of its sending was what failed.
func TestDeliverySurvivesAnyFailedQuery(t *testing.T) {
	wp := newWritePath(t)
	cmd, err := wp.submit(t, celia, "req-deliver-fault", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	sent := map[string]int{}
	w := &delivery.Worker{Queue: wp.queue, Retry: queue.Retry{MaxAttempts: 1000, Backoff: func(int) time.Duration { return 0 }},
		Senders: map[string]delivery.Sender{"filing.received": delivery.SenderFunc(func(_ context.Context, m delivery.Message) error {
			sent[string(m.Payload)]++
			return nil
		})}}
	for i := 1; ; i++ {
		body := fmt.Sprintf(`{"n": %d}`, i)
		if _, err := wp.queue.Pool.Exec(wp.ctx, `INSERT INTO delivery (outbox_id, topic, payload, command_id, created_at) VALUES ($1, 'filing.received', $2, $3, now())`, 900000+i, body, cmd.ID); err != nil {
			t.Fatal(err)
		}
		ctx, p := withPlan(wp.ctx, i)
		_, _ = w.Once(ctx)
		_, hit := p.queries()
		for range 3 {
			if _, err := w.Once(wp.ctx); err != nil {
				t.Fatalf("query %d (%s): %v", i, hit, err)
			}
		}
		if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery WHERE topic = 'filing.received' AND state <> 'sent'`); n != 0 || sent[body] < 1 || sent[body] > 2 {
			t.Errorf("query %d (%s): %d messages waiting, this one sent %d times", i, hit, n, sent[body])
		}
		if hit == "" {
			return
		}
	}
}
