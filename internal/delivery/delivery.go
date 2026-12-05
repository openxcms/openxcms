// Package delivery sends outgoing messages from the queue database's
// delivery table (ADR 0005): notices, partner exchanges, and events. Each
// message is claimed with SKIP LOCKED, handed to the sender for its topic,
// and every attempt is recorded. A message that keeps failing becomes
// dead, for operators to resolve. Recipients may see a message more than
// once, always with the same outbox ID, which they use to ignore repeats.
package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/queue"
	"openxcms/internal/store"
	"openxcms/internal/tracing"
)

// Message is one outgoing message.
type Message struct {
	OutboxID      int64
	Topic         string
	Payload       json.RawMessage
	CommandID     string
	CorrelationID string
	TraceParent   string
	Attempt       int
}

// Sender sends a topic's messages.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SenderFunc adapts a function.
type SenderFunc func(ctx context.Context, m Message) error

func (f SenderFunc) Send(ctx context.Context, m Message) error { return f(ctx, m) }

// Worker delivers messages.
type Worker struct {
	Queue   *store.Queue
	Senders map[string]Sender
	Retry   queue.Retry
	Poll    time.Duration
	Log     *slog.Logger
}

func (w *Worker) retry() queue.Retry {
	if w.Retry.MaxAttempts > 0 {
		return w.Retry
	}
	return queue.DefaultRetry
}

// Once delivers one due message, and reports whether there was one.
func (w *Worker) Once(ctx context.Context) (bool, error) {
	tx, err := w.Queue.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Only topics this worker can send: another topic's messages wait for
	// a worker that can, and show in the undelivered age metric.
	topics := make([]string, 0, len(w.Senders))
	for t := range w.Senders {
		topics = append(topics, t)
	}
	var m Message
	err = tx.QueryRow(ctx, `SELECT outbox_id, topic, payload, command_id::text, COALESCE(correlation_id, ''), COALESCE(traceparent, ''), attempts + 1 FROM delivery
		WHERE state = 'pending' AND next_attempt_at <= now() AND topic = ANY($1) ORDER BY next_attempt_at, outbox_id LIMIT 1 FOR UPDATE SKIP LOCKED`, topics).
		Scan(&m.OutboxID, &m.Topic, &m.Payload, &m.CommandID, &m.CorrelationID, &m.TraceParent, &m.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// The row stays locked while sending, so no other worker sends it too.
	sctx, span := tracing.Tracer().Start(tracing.WithParent(ctx, m.TraceParent), "deliver "+m.Topic)
	sctx, cancel := context.WithTimeout(sctx, 30*time.Second)
	sendErr := w.Senders[m.Topic].Send(sctx, m)
	cancel()
	span.End()
	var msg *string
	if sendErr != nil {
		e := sendErr.Error()
		if len(e) > 2000 {
			e = e[:2000]
		}
		msg = &e
	}
	if _, err := tx.Exec(ctx, `INSERT INTO delivery_attempt (outbox_id, attempt, ok, error) VALUES ($1, $2, $3, $4)`, m.OutboxID, m.Attempt, sendErr == nil, msg); err != nil {
		return true, err
	}
	r := w.retry()
	switch {
	case sendErr == nil:
		_, err = tx.Exec(ctx, `UPDATE delivery SET state = 'sent', attempts = $2, sent_at = now() WHERE outbox_id = $1`, m.OutboxID, m.Attempt)
	case m.Attempt >= r.MaxAttempts:
		_, err = tx.Exec(ctx, `UPDATE delivery SET state = 'dead', attempts = $2 WHERE outbox_id = $1`, m.OutboxID, m.Attempt)
		w.log().Warn("message dead", "outbox", m.OutboxID, "topic", m.Topic, "correlation", m.CorrelationID, "error", sendErr)
	default:
		_, err = tx.Exec(ctx, `UPDATE delivery SET attempts = $2, next_attempt_at = now() + $3::interval WHERE outbox_id = $1`,
			m.OutboxID, m.Attempt, fmt.Sprintf("%d milliseconds", r.Backoff(m.Attempt).Milliseconds()))
	}
	if err != nil {
		return true, err
	}
	return true, tx.Commit(ctx)
}

func (w *Worker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

// Run delivers until ctx ends, woken by the queue database's notification
// and polling as a fallback.
func (w *Worker) Run(ctx context.Context) error {
	conn, err := w.Queue.Listen(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN openxcms_delivery_ready"); err != nil {
		return err
	}
	poll := w.Poll
	if poll <= 0 {
		poll = time.Second
	}
	for {
		for {
			did, err := w.Once(ctx)
			if err != nil {
				w.log().Warn("delivery failed", "error", err)
				break
			}
			if !did {
				break
			}
		}
		wait, cancel := context.WithTimeout(ctx, poll)
		_, err := conn.WaitForNotification(wait)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}
}
