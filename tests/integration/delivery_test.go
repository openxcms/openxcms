package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/delivery"
	"openxcms/internal/queue"
)

// The handed-off outbox reaches its senders once each when they succeed;
// a failing sender is retried, each attempt recorded, until the message
// is dead. A topic with no sender waits and shows in the metrics.
func TestDeliveryWorker(t *testing.T) {
	wp := newWritePath(t)
	cmd, _ := wp.submit(t, celia, "req-deliver", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := wp.queue.Pool.Exec(wp.ctx, `INSERT INTO delivery (outbox_id, topic, payload, command_id, created_at) VALUES (999999, 'notice.mail', '{}', $1, now() - interval '1 minute')`, cmd.ID); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := map[string][]delivery.Message{}
	record := func(fail bool) delivery.Sender {
		return delivery.SenderFunc(func(_ context.Context, m delivery.Message) error {
			mu.Lock()
			defer mu.Unlock()
			got[m.Topic] = append(got[m.Topic], m)
			if fail {
				return errors.New("the partner system refused the message")
			}
			return nil
		})
	}
	w := &delivery.Worker{Queue: wp.queue, Retry: queue.Retry{MaxAttempts: 3, Backoff: func(int) time.Duration { return 0 }},
		Senders: map[string]delivery.Sender{"filing.received": record(false), "record.changed": record(true)}}
	for range 10 {
		if _, err := w.Once(wp.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(got["filing.received"]) != 1 || got["filing.received"][0].CommandID != cmd.ID.String() || got["filing.received"][0].CorrelationID != "corr-req-deliver" {
		t.Errorf("filing.received sent %+v", got["filing.received"])
	}
	if len(got["record.changed"]) != 3 {
		t.Errorf("record.changed tried %d times, want 3", len(got["record.changed"]))
	}
	for topic, want := range map[string]string{"filing.received": "sent", "record.changed": "dead", "notice.mail": "pending"} {
		var state string
		var attempts int
		if err := wp.queue.Pool.QueryRow(wp.ctx, `SELECT state, attempts FROM delivery WHERE topic = $1`, topic).Scan(&state, &attempts); err != nil || state != want {
			t.Errorf("%s: %s %v, want %s", topic, state, err, want)
		}
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery_attempt a JOIN delivery d USING (outbox_id) WHERE d.topic = 'record.changed' AND NOT a.ok AND a.error LIKE '%refused%'`); n != 3 {
		t.Errorf("%d failed attempts recorded", n)
	}
	m, err := queue.Measure(wp.ctx, wp.queue)
	if err != nil || m.UndeliveredAge < 30*time.Second {
		t.Errorf("undelivered age %v %v", m.UndeliveredAge, err)
	}
}
