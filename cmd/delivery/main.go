// Command delivery sends outgoing messages from the queue database
// (ADR 0005). Its connection is OPENXCMS_QUEUE_DELIVERY_URL.
//
// Senders exist so far only for development: they log each message's IDs
// and topic (never its content). Mailed notices to parties are confirmed
// as served by mail (service.record) once "printed"; a real mail house and
// partner exchanges get senders when a pilot court names them.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"openxcms/internal/delivery"
	"openxcms/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("delivery stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	if os.Getenv("OPENXCMS_ENV") != "DEV" {
		return errors.New("cmd/delivery has only development senders; it runs only with OPENXCMS_ENV=DEV")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	url := os.Getenv("OPENXCMS_QUEUE_DELIVERY_URL")
	if url == "" {
		return errors.New("set OPENXCMS_QUEUE_DELIVERY_URL")
	}
	q, err := store.OpenQueue(ctx, url, store.Options{})
	if err != nil {
		return err
	}
	defer q.Pool.Close()
	logSender := delivery.SenderFunc(func(_ context.Context, m delivery.Message) error {
		log.Info("delivered", "outbox", m.OutboxID, "topic", m.Topic, "command", m.CommandID, "correlation", m.CorrelationID)
		return nil
	})
	w := &delivery.Worker{Queue: q, Log: log, Senders: map[string]delivery.Sender{
		"filing.received": logSender,
		"record.changed":  logSender,
		// The API pushes notices to the user's open sockets (ADR 0026); a
		// sender that keeps them for later (mail, the user's inbox) comes later.
		"user.notice": logSender,
		// Notices served by mail (ADR 0032): development has no mail house,
		// so the notice is logged by its IDs and its mailing confirmed.
		delivery.MailTopic: delivery.MailSender{Queue: q, Print: func(_ context.Context, m delivery.Message) error {
			log.Info("mailed", "outbox", m.OutboxID, "command", m.CommandID, "correlation", m.CorrelationID)
			return nil
		}},
		"case.notice": logSender,
	}}
	log.Info("delivery started")
	return w.Run(ctx)
}
