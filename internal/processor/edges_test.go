package processor

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"openxcms/internal/queue"
)

func TestProcessorDefaultsAndSettings(t *testing.T) {
	fixed := time.Date(2027, 11, 7, 1, 30, 0, 0, time.UTC)
	quiet := slog.New(slog.DiscardHandler)
	broken := errors.New("crash at " + "commit")
	set := &Processor{Now: func() time.Time { return fixed }, Log: quiet, Retry: queue.Retry{MaxAttempts: 3},
		Fault: func(point string, _ queue.Command) error {
			if point == "commit" {
				return broken
			}
			return nil
		}}
	if !set.now().Equal(fixed) || set.log() != quiet || set.retry().MaxAttempts != 3 || set.fault("commit", queue.Command{}) != broken || set.fault("claim", queue.Command{}) != nil {
		t.Error("a setting was not used")
	}
	unset := &Processor{}
	if time.Since(unset.now()) > time.Minute || unset.log() == nil || unset.retry().MaxAttempts < 1 || unset.fault("commit", queue.Command{}) != nil {
		t.Error("a default is missing")
	}
}

func TestAfterCommitKeepsOrder(t *testing.T) {
	e, got := &Env{}, ""
	for _, s := range []string{"a", "é", "字"} {
		e.AfterCommit(func(context.Context) { got += s })
	}
	for _, fn := range e.afterCommit {
		fn(t.Context())
	}
	if got != "aé字" {
		t.Error(got)
	}
}
