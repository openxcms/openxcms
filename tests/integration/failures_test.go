package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/processor"
	"openxcms/internal/queue"
)

var errInjected = errors.New("injected failure")

// The failures in operations.md, "Open work before enabling production
// writes": an interrupted primary commit.
func TestInterruptedPrimaryCommit(t *testing.T) {
	wp := newWritePath(t)
	filingID := uuid.New()
	first, _ := wp.submit(t, celia, "req-before", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	next, _ := wp.submit(t, celia, "req-next", filingID, wp.packet(t, "GC-PETITION-PACKET"))

	// Interrupted before COMMIT: nothing of it stays.
	fail := true
	wp.proc.Fault = func(point string, c queue.Command) error {
		if point == processor.FaultBeforeCommit && fail {
			return errInjected
		}
		return nil
	}
	_, _ = wp.proc.RunOnce(wp.ctx)
	for _, q := range []string{`SELECT count(*) FROM filing`, `SELECT count(*) FROM command_receipt`, `SELECT count(*) FROM audit_entry`, `SELECT count(*) FROM outbox`, `SELECT count(*) FROM document_version`} {
		if n := wp.count(t, wp.primary.Pool, q); n != 0 {
			t.Errorf("after a rollback, %s: %d", q, n)
		}
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery`); n != 0 {
		t.Errorf("a rolled-back command produced %d deliveries", n)
	}
	if s := wp.status(t, next.ID); s.Attempts != 0 {
		t.Fatal("the next command ran ahead of an unresolved one")
	}
	fail = false
	_, _ = wp.proc.RunOnce(wp.ctx)
	if s := wp.status(t, first.ID); s.State != "committed" {
		t.Fatalf("%+v", s)
	}
	// The next command, in order, sees the first one's filing.
	if s := wp.status(t, next.ID); s.State != "rejected" || s.Reason != "This filing was already submitted." {
		t.Fatalf("next: %+v", s)
	}
}

// Committed, but the reply or the outcome update is lost every time: the
// command dies after its attempts, and stays, with its effects applied
// once, for reconciliation. The partition then moves on.
func TestAmbiguousCommitStaysForReconciliation(t *testing.T) {
	wp := newWritePath(t)
	filingID := uuid.New()
	cmd, _ := wp.submit(t, celia, "req-ambiguous", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	after, _ := wp.submit(t, celia, "req-after", filingID, wp.packet(t, "GC-PETITION-PACKET"))
	wp.proc.Fault = func(point string, c queue.Command) error {
		if point == processor.FaultAfterCommit && c.ID == cmd.ID {
			return errInjected
		}
		return nil
	}
	_, _ = wp.proc.RunOnce(wp.ctx)
	_, _ = wp.proc.RunOnce(wp.ctx)
	if s := wp.status(t, cmd.ID); s.State != "dead" || s.Attempts != 2 {
		t.Fatalf("%+v", s)
	}
	for q, want := range map[string]int{`SELECT count(*) FROM filing`: 1, `SELECT count(*) FROM command_receipt WHERE outcome = 'committed'`: 1, `SELECT count(*) FROM audit_entry WHERE action = 'filing.submit'`: 1} {
		if n := wp.count(t, wp.primary.Pool, q); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	if s := wp.status(t, after.ID); s.State != "rejected" {
		t.Errorf("the partition did not move on: %+v", s)
	}
	actor := wp.client(t, startAPI(t, wp), celia)
	var outcome map[string]any
	if code := actor.do("GET", "/commands/"+cmd.ID.String(), "", nil, &outcome); code != 200 || outcome["outcome"] != "reconciliationPending" {
		t.Fatalf("ambiguous commit: HTTP %d, %v", code, outcome)
	}
	if n, _ := queue.Purge(wp.ctx, wp.queue, 0); n != 1 {
		t.Errorf("purged %d; the dead command must stay", n)
	}
}

// A claim on another queue connection may still hold the head row
// when the new owner takes over. Skip the partition, never the head.
func TestLockedHeadDuringTakeover(t *testing.T) {
	wp := newWritePath(t)
	id := uuid.New()
	first, err := wp.submit(t, celia, "first", id, wp.packet(t, "GC-PETITION-PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := wp.submit(t, celia, "second", id, wp.packet(t, "GC-PETITION-PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := wp.proc.Take(wp.ctx, first.Partition)
	if err != nil || a == nil {
		t.Fatal(err)
	}
	defer a.Release(wp.ctx)
	tx, err := wp.queue.Pool.Begin(wp.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(wp.ctx)
	if _, err = tx.Exec(wp.ctx, "SELECT FROM command_status WHERE command_id=$1 FOR UPDATE", first.ID); err != nil {
		t.Fatal(err)
	}
	a.Release(wp.ctx)
	b, err := wp.proc.Take(wp.ctx, first.Partition)
	if err != nil || b == nil {
		t.Fatal(err)
	}
	defer b.Release(wp.ctx)
	if _, err := queue.Next(wp.ctx, b, "B"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("locked head skipped: %v", err)
	}
	if err := tx.Rollback(wp.ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := wp.proc.Drain(wp.ctx, b); err != nil || n != 2 {
		t.Fatalf("drain: %d %v", n, err)
	}
	if wp.status(t, first.ID).State != "committed" || wp.status(t, second.ID).State != "rejected" {
		t.Error("filings out of order")
	}
}

// The outbox copy reaches the queue database but the primary's handoff
// marker does not: replaying copies it again, and the outbox ID keeps one
// delivery per message.
func TestLostOutboxHandoff(t *testing.T) {
	wp := newWritePath(t)
	cmd, _ := wp.submit(t, celia, "req-outbox", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	lost := 0
	wp.proc.Fault = func(point string, _ queue.Command) error {
		if point == processor.FaultAfterDelivery && lost < 2 {
			lost++
			return errInjected
		}
		return nil
	}
	_, _ = wp.proc.RunOnce(wp.ctx)
	if s := wp.status(t, cmd.ID); s.State != "committed" {
		t.Fatalf("a lost handoff held back the outcome: %+v", s)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM outbox WHERE handed_off_at IS NULL`); n != 2 {
		t.Fatalf("%d outbox rows waiting", n)
	}
	_ = wp.proc.HandOff(wp.ctx) // lost again
	if err := wp.proc.HandOff(wp.ctx); err != nil {
		t.Fatal(err)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery`); n != 2 {
		t.Errorf("%d deliveries for 2 messages", n)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM outbox WHERE handed_off_at IS NULL`); n != 0 {
		t.Errorf("%d outbox rows still waiting", n)
	}
}

// A worker loses its queue session while its primary transaction is open.
// The new owner's takeover waits on the primary fence row, so the old
// transaction either finishes first (and its outcome stands) or rolls back
// (and the new owner applies the command); the stale worker can record
// nothing once the partition has moved on.
func TestStaleWorkerWithAnOpenPrimaryTransaction(t *testing.T) {
	for _, commits := range []bool{true, false} {
		name := map[bool]string{true: "stale worker commits", false: "stale worker rolls back"}[commits]
		t.Run(name, func(t *testing.T) {
			wp := newWritePath(t)
			filingID := uuid.New()
			cmd, _ := wp.submit(t, celia, "req-open", filingID, wp.packet(t, "GC-PETITION-PACKET"))
			a, err := wp.proc.Take(wp.ctx, cmd.Partition)
			if err != nil || a == nil {
				t.Fatal(err)
			}
			claimed, err := queue.Next(wp.ctx, a, "A")
			if err != nil {
				t.Fatal(err)
			}
			paused, resume := make(chan struct{}), make(chan struct{})
			var once sync.Once
			wp.proc.Fault = func(point string, c queue.Command) error {
				var err error
				if point == processor.FaultBeforeCommit && c.Seq == claimed.Seq {
					once.Do(func() {
						close(paused)
						<-resume
						if !commits {
							err = errInjected
						}
					})
				}
				return err
			}
			aDone := make(chan error, 1)
			go func() { aDone <- wp.proc.Process(wp.ctx, a, claimed) }()
			<-paused
			a.Release(wp.ctx) // A's queue session is gone; its primary transaction is not

			var b *queue.Lease
			bTook := make(chan error, 1)
			go func() {
				var err error
				b, err = wp.proc.Take(wp.ctx, cmd.Partition)
				bTook <- err
			}()
			select {
			case <-bTook:
				t.Fatal("B took over while A's primary transaction held the fence")
			case <-time.After(200 * time.Millisecond):
			}
			close(resume)
			aErr := <-aDone
			if err := <-bTook; err != nil || b == nil {
				t.Fatalf("B: %v", err)
			}
			defer b.Release(wp.ctx)
			if commits != (aErr == nil) {
				t.Fatalf("A: %v", aErr)
			}
			if !commits {
				// A's failure is not recorded against B's partition; B applies it.
				if n, err := wp.proc.Drain(wp.ctx, b); err != nil || n != 1 {
					t.Fatalf("B drained %d: %v", n, err)
				}
			}
			s := wp.status(t, cmd.ID)
			if s.State != "committed" {
				t.Fatalf("%+v", s)
			}
			if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing`); n != 1 {
				t.Errorf("%d filings", n)
			}
			// Once B owns the partition, a stale outcome from A changes nothing,
			// and A can commit nothing more.
			if err := queue.Finish(wp.ctx, wp.queue, claimed, a.Generation, queue.Outcome{State: "rejected", Reason: "stale"}); err != nil {
				t.Fatal(err)
			}
			if s := wp.status(t, cmd.ID); s.State != "committed" {
				t.Errorf("a stale outcome was recorded: %+v", s)
			}
			later, _ := wp.submit(t, celia, "req-later", filingID, wp.packet(t, "GC-PETITION-PACKET"))
			if err := wp.proc.Process(wp.ctx, a, later); !errors.Is(err, processor.ErrFenced) {
				t.Errorf("the stale worker processed a later command: %v", err)
			}
		})
	}
}

// Two processors share the queue: every command is applied once, and the
// commands of one filing in order.
func TestTwoProcessorsShareTheQueue(t *testing.T) {
	wp := newWritePath(t)
	second := *wp.proc
	second.Worker = "second"
	second.Handlers = wp.proc.Handlers
	type pair struct{ first, again queue.Command }
	var pairs []pair
	for i := range 12 {
		id := uuid.New()
		a, err := wp.submit(t, celia, "req-p"+uuid.NewString()[:8], id, wp.packet(t, "GC-PETITION-PACKET"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := wp.submit(t, rosaU, "req-q"+uuid.NewString()[:8], id, wp.packet(t, "GC-PETITION-PACKET"))
		if err != nil {
			t.Fatal(err)
		}
		pairs = append(pairs, pair{a, b})
		_ = i
	}
	ctx, cancel := context.WithTimeout(wp.ctx, 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, p := range []*processor.Processor{wp.proc, &second} {
		p.Poll = 50 * time.Millisecond
		wg.Add(1)
		go func() { defer wg.Done(); _ = p.Run(ctx) }()
	}
	for {
		if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command_status WHERE state = 'pending'`); n == 0 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("the processors did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	for _, p := range pairs {
		if s := wp.status(t, p.first.ID); s.State != "committed" {
			t.Errorf("first of a filing: %+v", s)
		}
		if s := wp.status(t, p.again.ID); s.State != "rejected" || s.Reason != "This filing was already submitted." {
			t.Errorf("second of a filing: %+v", s)
		}
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing`); n != len(pairs) {
		t.Errorf("%d filings", n)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM command_receipt`); n != 2*len(pairs) {
		t.Errorf("%d receipts", n)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(DISTINCT claimed_by) FROM command_status`); n != 2 {
		t.Logf("only %d processor did the work", n)
	}
}
