// Command processor is the command processor: the only program that
// connects to the primary (ADR 0002). It reads its connections from the
// environment (scripts/dev-db.sh env sets them in development):
//
//	OPENXCMS_PRIMARY_URL          the primary
//	OPENXCMS_QUEUE_PROCESSOR_URL  the queue database
//	OPENXCMS_OBJECTS              the object store directory (development)
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"openxcms/internal/access"
	"openxcms/internal/accounts"
	"openxcms/internal/casework"
	"openxcms/internal/domain"
	"openxcms/internal/domain/civil"
	"openxcms/internal/domain/criminal"
	"openxcms/internal/domain/guardianship"
	"openxcms/internal/domain/standing"
	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/ledger"
	"openxcms/internal/objstore"
	"openxcms/internal/pdfa"
	"openxcms/internal/processor"
	"openxcms/internal/publicview"
	"openxcms/internal/queue"
	"openxcms/internal/store"
)

func main() {
	formsDir := flag.String("forms", "definitions/forms", "court form and packet definitions")
	court := flag.String("court", "EXAMPLE-PROBATE", "the court accepted filings open cases in (the pilot's one court)")
	calendarsDir := flag.String("calendars", "definitions/calendars", "court calendars (<code>.calendar.yaml)")
	retention := flag.Duration("retention", 30*24*time.Hour, "keep finished commands in the queue database this long")
	flag.StringVar(&policyPath, "public-policy", "definitions/public-policy.yaml", "the court's publication policy for the public projection (empty: the default policy)")
	flag.StringVar(&feesPath, "fees", "definitions/fee-schedule.yaml", "the court's fee schedule (ADR 0031; empty: no fees)")
	flag.StringVar(&fontDir, "font-dir", pdfa.DefaultFontDir, "directory with DejaVuSans.ttf and DejaVuSans-Bold.ttf, embedded in archival PDF/A copies (ADR 0032)")
	flag.DurationVar(&breakGlassFor, "break-glass", 2*time.Hour, "how long break-glass access to a restricted case lasts")
	flag.DurationVar(&clockShift, "clock-shift", 0, "development only (OPENXCMS_ENV=DEV): move the court's clock this far ahead, into the fixture's world, such as 2472h")
	flag.Parse()
	if clockShift != 0 && os.Getenv("OPENXCMS_ENV") != "DEV" {
		fmt.Fprintln(os.Stderr, "-clock-shift is for development only")
		os.Exit(2)
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(*formsDir, *calendarsDir, *court, *retention, log); err != nil {
		log.Error("processor stopped", "error", err)
		os.Exit(1)
	}
}

// clockShift moves the court's clock in development, so the fictional
// case types and calendars (effective from 2027) are in effect.
var clockShift time.Duration

var (
	policyPath    string
	breakGlassFor time.Duration
	feesPath      string
	fontDir       string
)

func run(formsDir, calendarsDir, court string, retention time.Duration, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	primaryURL, queueURL, objects := os.Getenv("OPENXCMS_PRIMARY_URL"), os.Getenv("OPENXCMS_QUEUE_PROCESSOR_URL"), os.Getenv("OPENXCMS_OBJECTS")
	if primaryURL == "" || queueURL == "" || objects == "" {
		return fmt.Errorf("set OPENXCMS_PRIMARY_URL, OPENXCMS_QUEUE_PROCESSOR_URL, and OPENXCMS_OBJECTS")
	}
	lib, err := forms.Load(formsDir)
	if err != nil {
		return err
	}
	primary, err := store.OpenPrimary(ctx, primaryURL, store.Options{})
	if err != nil {
		return err
	}
	defer primary.Pool.Close()
	q, err := store.OpenQueue(ctx, queueURL, store.Options{})
	if err != nil {
		return err
	}
	defer q.Pool.Close()
	host, _ := os.Hostname()
	dir := objstore.Dir{Root: filepath.Clean(objects)}
	handlers := intake.Handlers(lib)
	policy := publicview.DefaultPolicy
	if policyPath != "" {
		if policy, err = publicview.Load(policyPath); err != nil {
			return err
		}
	}
	var fees *ledger.Schedule
	if feesPath != "" {
		if fees, err = ledger.LoadSchedule(feesPath); err != nil {
			return err
		}
	}
	// Archival copies are required: without the fonts the processor does not start.
	fonts, err := pdfa.LoadFonts(fontDir)
	if err != nil {
		return fmt.Errorf("archival PDF/A fonts: %w", err)
	}
	for k, h := range casework.Handlers(casework.Config{UseCases: domain.UseCases(), Stores: []casework.RecordStore{guardianship.Store{}, civil.ServiceStore{}, civil.JudgmentStore{}, civil.WritStore{}, criminal.Store{}, criminal.ExcludedStore{}, standing.Store{}}, Calendars: casework.CalendarDir(calendarsDir), Forms: lib, Court: court,
		BreakGlassFor: breakGlassFor, Fees: fees, Fonts: fonts}) {
		handlers[k] = h
	}
	// The senders' roles decide which of the workspace's commands commit
	// (ADR 0014). User Admin's handlers check their own.
	handlers = access.Enforce(handlers)
	for k, h := range accounts.Handlers() {
		handlers[k] = h
	}
	p := &processor.Processor{Primary: primary, Queue: q, Objects: dir, Staging: dir, Handlers: handlers,
		Worker: fmt.Sprintf("%s/%d", host, os.Getpid()), Log: log, Project: policy.Project}
	// A policy other than the one the projection was built under rebuilds it.
	if rebuilt, err := policy.Rebuild(ctx, primary.Pool, time.Now()); err != nil {
		return fmt.Errorf("public projection: %w", err)
	} else if rebuilt {
		log.Info("public projection rebuilt", "practices", policy.Practices)
	}
	if clockShift != 0 {
		p.Now = func() time.Time { return time.Now().Add(clockShift) }
		log.Info("development clock", "shift", clockShift.String())
	}
	go func() {
		for t := time.NewTicker(time.Hour); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := queue.Purge(ctx, q, retention); err != nil {
					log.Warn("retention purge failed", "error", err)
				} else if n > 0 {
					log.Info("purged finished commands", "count", n)
				}
			}
		}
	}()
	log.Info("processor started", "worker", p.Worker)
	return p.Run(ctx)
}
