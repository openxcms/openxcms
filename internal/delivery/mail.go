package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"openxcms/internal/processor"
	"openxcms/internal/queue"
	"openxcms/internal/store"
)

// MailTopic carries notices the court serves by mail (ADR 0032).
const MailTopic = "party.notice.mail"

// MailSender hands a mailed notice to the mail house (Print), then
// confirms the service: it submits service.record for the notice to the
// queue database under the court mail service's authority, which is all
// the delivery role may submit. The request ID is the notice's, so a
// repeated delivery confirms the same service once.
type MailSender struct {
	Queue *store.Queue
	Print func(ctx context.Context, m Message) error // the mail house; nil prints nothing (development)
	Today func() string                              // the mailing date, YYYY-MM-DD; nil means today in UTC
}

func (s MailSender) Send(ctx context.Context, m Message) error {
	var p struct {
		NoticeID string `json:"noticeId"`
		CaseID   string `json:"caseId"`
	}
	if err := json.Unmarshal(m.Payload, &p); err != nil || p.NoticeID == "" || p.CaseID == "" {
		return fmt.Errorf("delivery: a mailed notice without its IDs")
	}
	if s.Print != nil {
		if err := s.Print(ctx, m); err != nil {
			return err
		}
	}
	day := time.Now().UTC().Format(time.DateOnly)
	if s.Today != nil {
		day = s.Today()
	}
	target, _ := json.Marshal(map[string]string{"caseId": p.CaseID})
	input, _ := json.Marshal(map[string]string{"noticeId": p.NoticeID, "mailedOn": day})
	_, err := queue.Enqueue(ctx, s.Queue, queue.Submission{Authority: processor.MailServiceAuthority, RequestID: "mail-" + p.NoticeID, PartitionKey: p.CaseID,
		CorrelationID: m.CorrelationID, TraceParent: m.TraceParent, Body: queue.Body{Type: "service.record", Target: target, Input: input}})
	if errors.Is(err, queue.ErrConflict) {
		return nil // confirmed already, on an earlier day
	}
	return err
}
