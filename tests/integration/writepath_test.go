package integration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/migrate"
	"openxcms/internal/objstore"
	"openxcms/internal/processor"
	"openxcms/internal/queue"
	"openxcms/internal/store"
)

const (
	celia = "5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33" // fictional development users
	rosaU = "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11"
)

// writePath is the real write path in schemas of the test's own: the queue
// database, the primary with its seed users, and the replica that streams
// the primary.
type writePath struct {
	enforceRoles bool // refuse reads that only hidden views make, as cmd/api does
	ctx          context.Context
	primary      *store.Primary
	replica      *store.Replica
	queue        *store.Queue
	annot        *store.Annotation // the court's annotation database, when OPENXCMS_TEST_ANNOTATION_URL is set
	judges       *store.Annotation // the judges' annotation database (ADR 0065), when a test sets it
	public       *store.Public     // the public replica, once subscribePublicReplica sets it
	schema       string            // the test's own schema, the same name on every database
	objects      objstore.Dir
	lib          *forms.Library
	proc         *processor.Processor
	apiBase      string // set by startAPI
	// apiNow is the API's clock, if a test moves it with the processor's; nil is the wall clock.
	apiNow func() time.Time
}

func newWritePath(t *testing.T) *writePath {
	t.Helper()
	for _, env := range []string{"OPENXCMS_TEST_DATABASE_URL", "OPENXCMS_TEST_QUEUE_URL", "OPENXCMS_TEST_REPLICA_URL"} {
		if os.Getenv(env) == "" {
			t.Skip("set " + env + " to run write path tests (scripts/dev-db.sh env)")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	schema := fmt.Sprintf("natcms_wp_%d", time.Now().UnixNano())
	setup := func(env string, sets ...string) {
		conn, err := pgx.Connect(ctx, os.Getenv(env))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema+", public"); err != nil {
			t.Fatal(err)
		}
		for _, set := range sets {
			if _, err := migrate.Apply(ctx, conn, migrate.Dir("../.."), set); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() {
			_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
			conn.Close(context.Background())
		})
	}
	setup("OPENXCMS_TEST_DATABASE_URL", "primary", "dev-seed")
	setup("OPENXCMS_TEST_QUEUE_URL", "queue")
	o := store.Options{SearchPath: schema + ", public", Tracer: faults{}}
	wp := &writePath{ctx: ctx, objects: objstore.Dir{Root: t.TempDir()}, schema: schema}
	var err error
	if wp.primary, err = store.OpenPrimary(ctx, os.Getenv("OPENXCMS_TEST_DATABASE_URL"), o); err != nil {
		t.Fatal(err)
	}
	if wp.queue, err = store.OpenQueue(ctx, os.Getenv("OPENXCMS_TEST_QUEUE_URL"), o); err != nil {
		t.Fatal(err)
	}
	if wp.replica, err = store.OpenReplica(ctx, os.Getenv("OPENXCMS_TEST_REPLICA_URL"), o); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { wp.primary.Pool.Close(); wp.queue.Pool.Close(); wp.replica.Pool.Close() })
	if u := os.Getenv("OPENXCMS_TEST_ANNOTATION_URL"); u != "" {
		setup("OPENXCMS_TEST_ANNOTATION_URL", "annotation")
		if wp.annot, err = store.OpenAnnotation(ctx, "court", u, o); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(wp.annot.Pool.Close)
	}
	if wp.lib, err = forms.Load("../../definitions/forms"); err != nil {
		t.Fatal(err)
	}
	wp.proc = &processor.Processor{Primary: wp.primary, Queue: wp.queue, Objects: shaky{wp.objects}, Staging: shaky{wp.objects},
		Handlers: handlers(wp.lib), Worker: "test", Retry: queue.Retry{MaxAttempts: 2, Backoff: func(int) time.Duration { return 0 }}}
	return wp
}

// packet fills every field of a packet's required forms with fictional values.
func (wp *writePath) packet(t *testing.T, code string) forms.Submission {
	t.Helper()
	p, ok := wp.lib.Packet(code)
	if !ok {
		t.Fatalf("no packet %s", code)
	}
	sub := forms.Submission{Packet: code, Lang: "en"}
	for _, pf := range p.Forms {
		if pf.Optional {
			continue
		}
		f := wp.lib.Forms[pf.Form]
		fv := forms.FormValues{Code: f.Code, Edition: f.Edition, Values: map[string]forms.Value{}}
		for _, fd := range f.AllFields() {
			if fd.CourtUse {
				continue
			}
			v := "Test " + fd.ID
			switch fd.Type {
			case "date":
				v = "1950-02-03"
			case "number":
				v = "2"
			case "money":
				v = "85000"
			case "email":
				v = "filer@example.test"
			case "tel":
				v = "555-0100"
			case "choice":
				v = fd.Options[0].Value
			case "check":
				v = "yes"
			case "checks":
				choice := fd.Options[0].Value
				// The common fixture exercises the estate conservatorship.
				if fd.Shared == "appointment.type" {
					choice = "conservator_estate"
				}
				fv.Values[fd.ID] = forms.Value{List: []string{choice}}
				continue
			}
			fv.Values[fd.ID] = forms.Value{Text: v}
		}
		sub.Forms = append(sub.Forms, fv)
	}
	return sub
}

// submit is what the API does for filing.submit: assign the filing ID,
// partition by it, and enqueue.
func (wp *writePath) submit(t *testing.T, authority, requestID string, filingID uuid.UUID, sub forms.Submission) (queue.Command, error) {
	t.Helper()
	in, _ := json.Marshal(sub)
	target, _ := json.Marshal(intake.Target{FilingID: filingID.String()})
	return queue.Enqueue(wp.ctx, wp.queue, queue.Submission{Authority: authority, RequestID: requestID, PartitionKey: filingID.String(),
		CorrelationID: "corr-" + requestID, Body: queue.Body{Type: "filing.submit", Target: target, Input: in}})
}

func (wp *writePath) status(t *testing.T, id uuid.UUID) queue.Status {
	t.Helper()
	s, err := queue.GetStatus(wp.ctx, wp.queue, id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (wp *writePath) count(t *testing.T, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(wp.ctx, q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// A new filing goes API → queue database → processor → primary → replica:
// enqueued once, applied in one primary transaction with its documents,
// receipt, audit entries, and outbox rows, its outcome and commit LSN
// recorded in the queue database, and read back from the replica.
func TestFilingThroughTheQueueToThePrimary(t *testing.T) {
	wp := newWritePath(t)
	ctx := wp.ctx
	pdf := []byte("%PDF-1.7\n% fictional physician's declaration\n%%EOF\n")
	up, err := wp.objects.Stage(ctx, celia, "declaration.pdf", "application/pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	sub := wp.packet(t, "GC-PETITION-PACKET")
	sub.Attachments = []forms.Attachment{{Upload: up.ID, SHA256: up.SHA256, Title: "Physician's declaration"}}
	filingID := uuid.New()

	// Wake-up: a processor listening on the queue database hears of it.
	listener := listenOn(t, ctx, "OPENXCMS_TEST_QUEUE_URL", "openxcms_command_ready", "openxcms_command_done")
	cmd, err := wp.submit(t, celia, "req-1", filingID, sub)
	if err != nil {
		t.Fatal(err)
	}
	if p := listener.wait(t, "openxcms_command_ready"); p != fmt.Sprint(queue.Partition(filingID.String())) {
		t.Errorf("woken for partition %s", p)
	}
	if s := wp.status(t, cmd.ID); s.State != "pending" {
		t.Fatalf("accepted command is %s", s.State)
	}
	// Nothing reaches the primary until the processor runs.
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing`); n != 0 {
		t.Fatalf("%d filings before processing", n)
	}
	// A retry of the same request returns the same command.
	again, err := wp.submit(t, celia, "req-1", filingID, sub)
	if err != nil || again.ID != cmd.ID {
		t.Fatalf("retry: %v %v", again.ID, err)
	}

	if n, err := wp.proc.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("processed %d: %v", n, err)
	}
	if id := listener.wait(t, "openxcms_command_done"); id != cmd.ID.String() {
		t.Errorf("done for %s", id)
	}
	s := wp.status(t, cmd.ID)
	if s.State != "committed" || s.CommitLSN == "" || s.Attempts != 1 {
		t.Fatalf("status %+v", s)
	}
	var res intake.Result
	if err := json.Unmarshal(s.Result, &res); err != nil {
		t.Fatal(err)
	}
	if res.FilingID != filingID.String() || !strings.HasPrefix(res.Receipt, "WEB-") || len(res.Documents) != len(sub.Forms)+1 {
		t.Fatalf("result %+v", res)
	}

	// Read your own write: the replica waits for the commit LSN.
	if err := wp.replica.WaitFor(ctx, s.CommitLSN, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	var caption, receipt, by, packet string
	var cmdID uuid.UUID
	if err := wp.replica.Pool.QueryRow(ctx, `SELECT caption, receipt_number, submitted_by::text, packet_code, command_id FROM filing WHERE filing_id = $1`, filingID).
		Scan(&caption, &receipt, &by, &packet, &cmdID); err != nil {
		t.Fatalf("the replica does not have the filing: %v", err)
	}
	if receipt != res.Receipt || by != celia || packet != "GC-PETITION-PACKET" || cmdID != cmd.ID || caption == "" {
		t.Errorf("filing %q %q %q %q %v", caption, receipt, by, packet, cmdID)
	}

	// Its documents: each .form names the transaction; the PDF is the bytes
	// received. Every version's bytes are in the store under its digest.
	rows, err := wp.replica.Pool.Query(ctx, `SELECT d.kind, d.title, v.storage_ref, v.media_type, v.file_name, encode(v.sha256, 'hex')
		FROM filing_document d JOIN document_version v USING (document_version_id) WHERE d.filing_id = $1 ORDER BY d.position`, filingID)
	if err != nil {
		t.Fatal(err)
	}
	type docRow struct{ Kind, Title, Ref, Media, Name, SHA string }
	docs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[docRow])
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range docs {
		data, err := wp.objects.Get(ctx, objstore.Ref(d.Ref))
		if err != nil {
			t.Fatalf("%s: %v", d.Title, err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != d.SHA {
			t.Errorf("%s: digest", d.Title)
		}
		if i < len(sub.Forms) {
			done, err := forms.ReadCompleted(data)
			if err != nil || d.Kind != "form" || d.Media != forms.FormMediaType || done.TransactionID != cmd.ID.String() || done.Name != sub.Forms[i].Code {
				t.Errorf("form %d: %+v %v", i, d, err)
			}
			if _, pages, err := done.Render(wp.lib, nil); err != nil || pages < 1 {
				t.Errorf("form %d does not render: %v", i, err)
			}
		} else if d.Kind != "attachment" || d.Title != "Physician's declaration" || d.Name != "declaration.pdf" || string(data) != string(pdf) {
			t.Errorf("attachment %+v", d)
		}
	}
	if _, err := wp.objects.Lookup(ctx, celia, up.ID); !errors.Is(err, objstore.ErrNotFound) {
		t.Error("the used upload is still staged")
	}

	// Audit and outbox, written with the change; the outbox handed off to
	// the queue database's delivery table.
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM audit_entry WHERE command_id = $1 AND actor = $2 AND correlation_id = 'corr-req-1'`, cmd.ID, celia); n != len(docs)+1 {
		t.Errorf("%d audit entries", n)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM outbox WHERE command_id = $1 AND handed_off_at IS NOT NULL`, cmd.ID); n != 2 {
		t.Errorf("%d outbox rows handed off", n)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery WHERE command_id = $1 AND topic IN ('filing.received', 'record.changed')`, cmd.ID); n != 2 {
		t.Errorf("%d deliveries", n)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM command_receipt WHERE command_id = $1 AND outcome = 'committed'`, cmd.ID); n != 1 {
		t.Error("no receipt")
	}

	// Reusing the request ID for different content is a conflict, and the
	// original stays.
	other := sub
	other.Lang = "es"
	if _, err := wp.submit(t, celia, "req-1", filingID, other); !errors.Is(err, queue.ErrConflict) {
		t.Errorf("reuse with other content: %v", err)
	}
	// The same request ID from another user is another command.
	if _, err := wp.submit(t, rosaU, "req-1", uuid.New(), wp.packet(t, "GC-PETITION-PACKET")); err != nil {
		t.Errorf("another user's request: %v", err)
	}
}

// A crash after the primary commits but before the outcome reaches the
// queue database redelivers the command. The receipt on the primary
// returns the outcome already committed; nothing is applied twice.
func TestRedeliveryAfterACrashBetweenCommits(t *testing.T) {
	wp := newWritePath(t)
	filingID := uuid.New()
	cmd, err := wp.submit(t, celia, "req-crash", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	crashed := false
	wp.proc.Fault = func(point string, _ queue.Command) error {
		if point == processor.FaultAfterCommit && !crashed {
			crashed = true
			return errors.New("simulated crash between the primary and queue commits")
		}
		return nil
	}
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	if s := wp.status(t, cmd.ID); s.State != "pending" || !strings.Contains(s.LastError, "simulated crash") {
		t.Fatalf("after the crash: %+v", s)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing WHERE filing_id = $1`, filingID); n != 1 {
		t.Fatalf("%d filings after the crash", n)
	}
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	s := wp.status(t, cmd.ID)
	if s.State != "committed" || s.Attempts != 2 || len(s.Result) == 0 {
		t.Fatalf("after redelivery: %+v", s)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM filing`:                                     1,
		`SELECT count(*) FROM command_receipt`:                            1,
		`SELECT count(*) FROM audit_entry WHERE action = 'filing.submit'`: 1,
		`SELECT count(*) FROM outbox`:                                     2,
	} {
		if n := wp.count(t, wp.primary.Pool, q); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery`); n != 2 {
		t.Errorf("%d deliveries", n)
	}
}

// A filing the court cannot accept is rejected with a reason the filer can
// act on; nothing of it stays on the primary but the receipt, so a
// redelivery gives the same answer.
func TestRejectedFilingLeavesNoRecord(t *testing.T) {
	wp := newWritePath(t)
	sub := wp.packet(t, "GC-PETITION-PACKET")
	sub.Attachments = []forms.Attachment{{Upload: "AAAAAAAAAAAAAAAAAAAAAAAAAA", SHA256: strings.Repeat("0", 64), Title: "Missing"}}
	bad, _ := wp.submit(t, celia, "req-missing", uuid.New(), sub)
	empty, _ := wp.submit(t, celia, "req-empty", uuid.New(), forms.Submission{Packet: "GC-PETITION-PACKET"})
	stranger, _ := wp.submit(t, "00000000-0000-4000-8000-000000000000", "req-stranger", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	for c, want := range map[uuid.UUID]string{bad.ID: "no longer on the court's server", empty.ID: "", stranger.ID: "may not file"} {
		s := wp.status(t, c)
		if s.State != "rejected" || s.Reason == "" || !strings.Contains(s.Reason, want) || s.CommitLSN == "" {
			t.Errorf("%+v", s)
		}
	}
	for _, q := range []string{`SELECT count(*) FROM filing`, `SELECT count(*) FROM document_version`, `SELECT count(*) FROM outbox`, `SELECT count(*) FROM audit_entry`} {
		if n := wp.count(t, wp.primary.Pool, q); n != 0 {
			t.Errorf("%s: %d after rejections", q, n)
		}
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM command_receipt WHERE outcome = 'rejected'`); n != 3 {
		t.Errorf("%d rejection receipts", n)
	}
}

// Commands of one partition are applied in acceptance order, and a failing
// command holds back the commands behind it until it succeeds or dies.
// A dead command stays for reconciliation; the partition then moves on.
func TestPartitionOrderRetriesAndDeadCommands(t *testing.T) {
	wp := newWritePath(t)
	filingID := uuid.New()
	first, _ := wp.submit(t, celia, "req-a", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	second, _ := wp.submit(t, celia, "req-b", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	if first.Partition != second.Partition || second.Seq != first.Seq+1 {
		t.Fatalf("one filing, one partition, in order: %+v %+v", first, second)
	}
	var order []string
	broken := true
	wp.proc.Handlers["filing.submit"] = func(next processor.Handler) processor.Handler {
		return func(ctx context.Context, env *processor.Env) (any, string, error) {
			order = append(order, env.Command.RequestID)
			if broken && env.Command.RequestID == "req-a" {
				return nil, "", errors.New("the object store is unavailable")
			}
			return next(ctx, env)
		}
	}(wp.proc.Handlers["filing.submit"])

	_, _ = wp.proc.RunOnce(wp.ctx) // attempt 1 of req-a fails; req-b waits
	if s := wp.status(t, second.ID); s.State != "pending" || s.Attempts != 0 {
		t.Fatalf("req-b ran ahead of req-a: %+v", s)
	}
	_, _ = wp.proc.RunOnce(wp.ctx) // attempt 2 of 2: req-a dies; req-b runs
	if s := wp.status(t, first.ID); s.State != "dead" || s.LastError != "the object store is unavailable" {
		t.Fatalf("req-a: %+v", s)
	}
	if s := wp.status(t, second.ID); s.State != "committed" {
		t.Fatalf("req-b: %+v", s)
	}
	if strings.Join(order, ",") != "req-a,req-a,req-b" {
		t.Errorf("order %v", order)
	}
	m, err := queue.Measure(wp.ctx, wp.queue)
	if err != nil || m.Dead != 1 || len(m.OldestPendingAge) != 0 {
		t.Errorf("metrics %+v %v", m, err)
	}
	// Retention purges what finished, never the dead command.
	if n, err := queue.Purge(wp.ctx, wp.queue, 0); err != nil || n != 1 {
		t.Errorf("purged %d: %v", n, err)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE command_id = $1`, first.ID); n != 1 {
		t.Error("the dead command was purged")
	}
}

// A processor that takes a partition over fences the old owner: the old
// one cannot lease it while it is held, and once it is taken over, a stale
// worker's commit is refused even though its primary session is alive.
func TestPartitionTakeoverFencesTheStaleWorker(t *testing.T) {
	wp := newWritePath(t)
	filingID := uuid.New()
	cmd, _ := wp.submit(t, celia, "req-fence", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	old, err := wp.proc.Take(wp.ctx, cmd.Partition)
	if err != nil || old == nil {
		t.Fatalf("take: %v", err)
	}
	if other, err := wp.proc.Take(wp.ctx, cmd.Partition); err != nil || other != nil {
		t.Fatalf("a second processor leased a held partition: %v", err)
	}
	claimed, err := queue.Next(wp.ctx, old, "old")
	if err != nil {
		t.Fatal(err)
	}
	// The old worker loses its queue session; a new one takes over.
	old.Release(wp.ctx)
	fresh, err := wp.proc.Take(wp.ctx, cmd.Partition)
	if err != nil || fresh == nil || fresh.Generation <= old.Generation {
		t.Fatalf("takeover: %+v %v", fresh, err)
	}
	defer fresh.Release(wp.ctx)
	if err := wp.proc.Process(wp.ctx, old, claimed); !errors.Is(err, processor.ErrFenced) {
		t.Fatalf("the stale worker committed: %v", err)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing`); n != 0 {
		t.Fatal("the stale worker's filing reached the primary")
	}
	if n, err := wp.proc.Drain(wp.ctx, fresh); err != nil || n != 1 {
		t.Fatalf("new owner drained %d: %v", n, err)
	}
	if s := wp.status(t, cmd.ID); s.State != "committed" {
		t.Fatalf("%+v", s)
	}
}

// listenOn listens on a test database URL's channels.
func listenOn(t *testing.T, ctx context.Context, env string, channels ...string) *listener {
	t.Helper()
	conn, err := pgx.Connect(ctx, os.Getenv(env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	for _, c := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+c); err != nil {
			t.Fatal(err)
		}
	}
	return &listener{conn: conn, ctx: ctx}
}
