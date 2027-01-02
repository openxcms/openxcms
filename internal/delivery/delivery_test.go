package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/queue"
	"openxcms/internal/store"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestWorkerDefaults(t *testing.T) {
	w := &Worker{}
	if w.retry().MaxAttempts != queue.DefaultRetry.MaxAttempts || w.log() != slog.Default() {
		t.Error("the defaults are not used")
	}
	l := slog.New(slog.DiscardHandler)
	w = &Worker{Retry: queue.Retry{MaxAttempts: 9}, Log: l}
	if w.retry().MaxAttempts != 9 || w.log() != l {
		t.Error("the settings are not used")
	}
}

// A notice without its IDs is neither printed nor confirmed; one the mail
// house refused is not confirmed; and with the queue down, a printed one is
// an error, so it is confirmed later.
func TestMailWithoutTheQueueDatabase(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nadie@127.0.0.1:1/nada?connect_timeout=1&sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	printed := 0
	jam := errors.New("papel atascado")
	var fail error
	q := &store.Queue{Pool: pool}
	s := MailSender{Queue: q, Print: func(context.Context, Message) error { printed++; return fail }}
	for _, bad := range []string{"", "null", "[]", `{"noticeId":"","caseId":"c"}`, `{"noticeId":"ñ"}`, `{"noticeId":{},"caseId":"c"}`} {
		if err := s.Send(context.Background(), Message{Payload: json.RawMessage(bad)}); err == nil || printed != 0 {
			t.Errorf("%q: %v, printed %d", bad, err, printed)
		}
	}
	good := Message{Payload: json.RawMessage(`{"noticeId":"ñ-1","caseId":"c"}`)}
	fail = jam
	if err := s.Send(context.Background(), good); !errors.Is(err, jam) {
		t.Errorf("refused by the mail house: %v", err)
	}
	fail = nil
	if err := s.Send(context.Background(), good); err == nil || errors.Is(err, queue.ErrConflict) || printed != 2 {
		t.Errorf("without a queue: %v, printed %d", err, printed)
	}
	w := &Worker{Queue: q, Senders: map[string]Sender{MailTopic: s}}
	if did, err := w.Once(context.Background()); did || err == nil {
		t.Errorf("without a queue: %v %v", did, err)
	}
}
