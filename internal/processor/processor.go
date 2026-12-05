// Package processor is the command processor (ADR 0002): the only component
// that writes the primary. It takes partitions of the queue database,
// claims their commands in order, applies each in one primary transaction
// with its receipt, audit entries, and outbox rows, and records the outcome
// and commit LSN back in the queue database.
//
// Only cmd/processor (and tests that stand in for it) construct one,
// because only they may open the primary.
package processor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"openxcms/internal/objstore"
	"openxcms/internal/queue"
	"openxcms/internal/store"
	"openxcms/internal/tracing"
)

// MailServiceAuthority is the authority of the court's mail service: the
// delivery worker submits service.record under it once the mail house
// has mailed a notice (ADR 0032). No user can hold it: the API sets every
// user command's authority to the signed-in user's ID.
const MailServiceAuthority = "service:mail"

// Handler applies one command type inside the primary transaction. It
// returns the result to record, or a rejection reason for the user. An
// error is a failure to retry: the transaction is rolled back.
type Handler func(ctx context.Context, env *Env) (result any, reason string, err error)

// Env is what a handler works with.
type Env struct {
	Tx      pgx.Tx
	Command queue.Command
	Objects objstore.Store
	Staging objstore.Staging
	Now     time.Time

	afterCommit []func(context.Context)
	changed     []Row
}

// Row names a record a command changed.
type Row struct{ Table, Row string }

// Audit records who did what to which row, under this command.
func (e *Env) Audit(ctx context.Context, action, table, row string) error {
	_, err := e.Tx.Exec(ctx, `INSERT INTO audit_entry (at, actor, action, table_name, row_id, command_id, correlation_id) VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''))`,
		e.Now, e.Command.Authority, action, table, row, e.Command.ID, e.Command.CorrelationID)
	return err
}

// Publish writes an outgoing message to the outbox in this transaction.
func (e *Env) Publish(ctx context.Context, topic string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = e.Tx.Exec(ctx, `INSERT INTO outbox (topic, payload, command_id, correlation_id, traceparent) VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''))`,
		topic, b, e.Command.ID, e.Command.CorrelationID, tracing.Parent(ctx))
	return err
}

// Notice tells a user something about their work (ADR 0027): it is kept
// on the primary, for the user's inbox, and pushed to the user's open
// sockets through the outbox, in the same transaction as the change.
func (e *Env) Notice(ctx context.Context, user, text string) error {
	if r := []rune(text); len(r) > 1000 { // the inbox keeps at most 1,000 characters
		text = string(r[:999]) + "…"
	}
	id := uuid.NewSHA1(e.Command.ID, []byte("notice\x00"+user+"\x00"+text))
	if _, err := e.Tx.Exec(ctx, `INSERT INTO user_notice (notice_id, user_id, text, created_at, command_id) VALUES ($1, $2::uuid, $3, $4, $5)`,
		id, user, text, e.Now, e.Command.ID); err != nil {
		return err
	}
	return e.Publish(ctx, "user.notice", map[string]string{"user": user, "text": text, "notice": id.String()})
}

// RecordChanged publishes a record change for subscribed screens (ADR 0019).
func (e *Env) RecordChanged(ctx context.Context, table, row string) error {
	e.changed = append(e.changed, Row{table, row})
	return e.Publish(ctx, "record.changed", map[string]any{"rows": []map[string]string{{"table": table, "row": row}}})
}

// AfterCommit runs fn once the primary has committed, such as releasing a
// staged upload. It does not run for a rejection or a redelivery.
func (e *Env) AfterCommit(fn func(context.Context)) { e.afterCommit = append(e.afterCommit, fn) }

// Processor works the queue.
type Processor struct {
	Primary  *store.Primary
	Queue    *store.Queue
	Objects  objstore.Store
	Staging  objstore.Staging
	Handlers map[string]Handler
	Worker   string // names this processor in claims
	Retry    queue.Retry
	Poll     time.Duration
	Now      func() time.Time
	Log      *slog.Logger

	// Project, if set, keeps read models in step with the court record: it
	// runs in the command's transaction, after a committed handler, with
	// the rows the handler changed (the public projection, ADR 0028).
	Project func(ctx context.Context, tx pgx.Tx, rows []Row) error

	// Fault, for tests, is called at each point where a crash or a lost
	// reply could interrupt a command; an error stands for one there.
	// Points: FaultBeforeCommit, FaultAfterCommit, FaultAfterDelivery.
	Fault func(point string, c queue.Command) error
}

// Fault points.
const (
	FaultBeforeCommit  = "before primary commit" // the transaction is rolled back
	FaultAfterCommit   = "after primary commit"  // committed; the reply or the outcome update is lost
	FaultAfterDelivery = "after delivery insert" // the outbox copy is durable; the primary handoff marker is not
)

func (p *Processor) fault(point string, c queue.Command) error {
	if p.Fault == nil {
		return nil
	}
	return p.Fault(point, c)
}

// ErrFenced: a newer processor took the partition over; this one stops.
var ErrFenced = errors.New("processor: the partition was taken over by a newer processor")

func (p *Processor) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Processor) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

func (p *Processor) retry() queue.Retry {
	if p.Retry.MaxAttempts > 0 {
		return p.Retry
	}
	return queue.DefaultRetry
}

// Take leases a partition and raises the primary's fence to its
// generation, so a stale owner can no longer commit. It returns nil when
// another processor holds the partition.
func (p *Processor) Take(ctx context.Context, partition int) (*queue.Lease, error) {
	l, err := queue.TryLease(ctx, p.Queue, partition)
	if err != nil || l == nil {
		return nil, err
	}
	if _, err := p.Primary.Pool.Exec(ctx, `UPDATE partition_fence SET generation = GREATEST(generation, $2) WHERE partition = $1`, partition, l.Generation); err != nil {
		l.Release(ctx)
		return nil, err
	}
	return l, nil
}

// Drain processes a leased partition's due commands in order, and returns
// how many it finished.
func (p *Processor) Drain(ctx context.Context, l *queue.Lease) (int, error) {
	n := 0
	for l.Held(ctx) {
		c, err := queue.Next(ctx, p.Queue, l, p.Worker)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, queue.ErrNotDue) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if err := p.Process(ctx, l, c); err != nil {
			if errors.Is(err, ErrFenced) {
				return n, err
			}
			dead, ferr := queue.Fail(ctx, p.Queue, c, l.Generation, err, p.retry())
			p.log().Warn("command failed", "command", c.ID, "type", c.Type, "attempt", c.Attempts, "dead", dead, "correlation", c.CorrelationID, "error", err)
			if ferr != nil {
				return n, ferr
			}
			if !dead {
				return n, nil // the partition waits for the retry, in order
			}
		}
		n++
	}
	return n, errors.New("processor: the partition lease was lost")
}

// Process applies one claimed command and records its outcome.
func (p *Processor) Process(ctx context.Context, l *queue.Lease, c queue.Command) (err error) {
	ctx, span := tracing.Tracer().Start(tracing.WithParent(ctx, c.TraceParent), "process "+c.Type, trace.WithAttributes(
		attribute.String("natcms.command_id", c.ID.String()), attribute.String("natcms.correlation_id", c.CorrelationID),
		attribute.Int("natcms.partition", c.Partition), attribute.Int("natcms.attempt", c.Attempts)))
	defer func() {
		if err != nil {
			span.SetStatus(codes.Error, "command failed")
		}
		span.End()
	}()
	env := &Env{Command: c, Objects: p.Objects, Staging: p.Staging, Now: p.now()}
	out, fresh, err := p.commit(ctx, l, env)
	if err != nil {
		return err
	}
	if err := p.fault(FaultAfterCommit, c); err != nil {
		return err
	}
	if err := p.handOff(ctx, c); err != nil {
		p.log().Warn("outbox handoff failed; it is retried", "error", err)
	}
	if err := queue.Finish(ctx, p.Queue, c, l.Generation, out); err != nil {
		return err
	}
	if fresh {
		for _, fn := range env.afterCommit {
			fn(ctx)
		}
	}
	return nil
}

// commit runs the command's primary transaction. fresh is false when the
// command had already been applied (a redelivery) or was rejected.
func (p *Processor) commit(ctx context.Context, l *queue.Lease, env *Env) (out queue.Outcome, fresh bool, err error) {
	c := env.Command
	tx, err := p.Primary.Pool.Begin(ctx)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback(ctx)
	env.Tx = tx

	var fence int64
	if err := tx.QueryRow(ctx, `SELECT generation FROM partition_fence WHERE partition = $1 FOR UPDATE`, c.Partition).Scan(&fence); err != nil {
		return out, false, err
	}
	if fence > l.Generation {
		return out, false, ErrFenced
	}

	// Redelivery: the receipt holds the outcome already committed.
	var sha []byte
	var outcome string
	var reason *string
	var result []byte
	err = tx.QueryRow(ctx, `SELECT content_sha256, outcome, reason, result FROM command_receipt WHERE authority = $1 AND request_id = $2`, c.Authority, c.RequestID).
		Scan(&sha, &outcome, &reason, &result)
	switch {
	case err == nil:
		if string(sha) != string(c.ContentSHA256) {
			out = queue.Outcome{State: "rejected", Reason: "This request ID was already used for a different command."}
		} else {
			out = queue.Outcome{State: outcome, Result: result}
			if reason != nil {
				out.Reason = *reason
			}
		}
		_ = tx.Rollback(ctx)
		out.CommitLSN, err = p.lsn(ctx)
		return out, false, err
	case !errors.Is(err, pgx.ErrNoRows):
		return out, false, err
	}

	h := p.Handlers[c.Type]
	var res any
	var why string
	if h == nil {
		why = fmt.Sprintf("The court does not accept %s commands yet.", c.Type)
	} else {
		// The handler's writes are in a savepoint: a rejection undoes them
		// but keeps the receipt that records the rejection.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return out, false, err
		}
		env.Tx = sp
		env.changed = nil
		res, why, err = h(ctx, env)
		if err == nil && why == "" && p.Project != nil && len(env.changed) > 0 {
			err = p.Project(ctx, sp, env.changed)
		}
		env.Tx = tx
		if err != nil {
			return out, false, err
		}
		if why != "" {
			if err := sp.Rollback(ctx); err != nil {
				return out, false, err
			}
			env.afterCommit = nil
		} else if err := sp.Commit(ctx); err != nil {
			return out, false, err
		}
	}
	out = queue.Outcome{State: "committed"}
	if why != "" {
		out = queue.Outcome{State: "rejected", Reason: why}
	} else if res != nil {
		if out.Result, err = json.Marshal(res); err != nil {
			return out, false, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO command_receipt (authority, request_id, content_sha256, command_id, command_type, outcome, reason, result)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8)`, c.Authority, c.RequestID, c.ContentSHA256, c.ID, c.Type, out.State, out.Reason, nullJSON(out.Result)); err != nil {
		return out, false, err
	}
	if err := p.fault(FaultBeforeCommit, c); err != nil {
		return out, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, false, err // ambiguous: a redelivery finds the receipt if it committed
	}
	out.CommitLSN, err = p.lsn(ctx)
	return out, why == "", err
}

func nullJSON(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return []byte(b)
}

// lsn is a WAL position at or after every commit so far: the consistency
// token a reader waits for on the replica.
func (p *Processor) lsn(ctx context.Context) (string, error) {
	var lsn string
	err := p.Primary.Pool.QueryRow(ctx, `SELECT pg_current_wal_lsn()::text`).Scan(&lsn)
	return lsn, err
}

// HandOff copies outbox rows not yet handed off to the queue database's
// delivery table, then marks them handed off. A crash between the two
// steps copies them again on the next handoff, harmlessly.
func (p *Processor) HandOff(ctx context.Context) error { return p.handOff(ctx, queue.Command{}) }

func (p *Processor) handOff(ctx context.Context, c queue.Command) error {
	for {
		rows, err := p.Primary.Pool.Query(ctx, `SELECT outbox_id, topic, payload, command_id, COALESCE(correlation_id, ''), COALESCE(traceparent, ''), created_at FROM outbox
			WHERE handed_off_at IS NULL ORDER BY outbox_id LIMIT 500`)
		if err != nil {
			return err
		}
		type row struct {
			ID          int64
			Topic       string
			Payload     []byte
			Command     [16]byte
			Correlation string
			TraceParent string
			CreatedAt   time.Time
		}
		var batch []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.ID, &r.Topic, &r.Payload, &r.Command, &r.Correlation, &r.TraceParent, &r.CreatedAt); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		ids := make([]int64, len(batch))
		b := &pgx.Batch{}
		for i, r := range batch {
			ids[i] = r.ID
			b.Queue(`INSERT INTO delivery (outbox_id, topic, payload, command_id, correlation_id, created_at, traceparent) VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, NULLIF($7, ''))
				ON CONFLICT (outbox_id) DO NOTHING`, r.ID, r.Topic, r.Payload, r.Command, r.Correlation, r.CreatedAt, r.TraceParent)
		}
		if err := pgx.BeginFunc(ctx, p.Queue.Pool, func(tx pgx.Tx) error { return tx.SendBatch(ctx, b).Close() }); err != nil {
			return err
		}
		if err := p.fault(FaultAfterDelivery, c); err != nil {
			return err
		}
		if _, err := p.Primary.Pool.Exec(ctx, `UPDATE outbox SET handed_off_at = now() WHERE outbox_id = ANY($1)`, ids); err != nil {
			return err
		}
	}
}

// Run works the queue until ctx ends: it hands off any outbox rows left by
// a crash, then takes each partition with due work and drains it. It wakes
// on the queue database's notifications and polls as a fallback.
func (p *Processor) Run(ctx context.Context) error {
	listen, err := p.Queue.Listen(ctx)
	if err != nil {
		return err
	}
	defer listen.Close(context.Background())
	if _, err := listen.Exec(ctx, "LISTEN openxcms_command_ready"); err != nil {
		return err
	}
	poll := p.Poll
	if poll <= 0 {
		poll = time.Second
	}
	for {
		if err := p.HandOff(ctx); err != nil {
			p.log().Warn("outbox handoff failed", "error", err)
		}
		if _, err := p.RunOnce(ctx); err != nil {
			p.log().Warn("processing failed", "error", err)
		}
		wait, cancel := context.WithTimeout(ctx, poll)
		_, err := listen.WaitForNotification(wait)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}
}

// RunOnce takes and drains every partition with due work that no other
// processor holds, and returns how many commands it finished.
func (p *Processor) RunOnce(ctx context.Context) (int, error) {
	parts, err := queue.Ready(ctx, p.Queue)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, part := range parts {
		l, err := p.Take(ctx, part)
		if err != nil {
			return total, err
		}
		if l == nil {
			continue
		}
		n, err := p.Drain(ctx, l)
		l.Release(ctx)
		total += n
		if err != nil && !errors.Is(err, ErrFenced) {
			return total, err
		}
	}
	return total, nil
}
