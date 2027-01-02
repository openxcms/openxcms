// Command counsel is the attorney office service (ADR 0059): lawyers sign
// in through the court's provider for external readers, see what the court
// lets them read, and keep their office's own files beside it. Offices
// share one service and database, or an office runs its own: point
// OPENXCMS_OFFICES_URL at its database. Either way an office sees only
// itself.
//
//	go run ./cmd/counsel -base /counsel -dev          # OPENXCMS_ENV=DEV: choose a fictional person
//	go run ./cmd/counsel -oidc-issuer … -oidc-client-id … -oidc-redirect … -oidc-amr hwk
//	go run ./cmd/counsel -create-office "Name" -admin <account ID>
//	go run ./cmd/counsel -move-office <office ID>     # to $OPENXCMS_OFFICES_TO_URL and $OPENXCMS_OFFICE_FILES_TO
//	go run ./cmd/counsel -delete-moved-office <office ID>
//
// It reads OPENXCMS_EXTERNAL_URL, OPENXCMS_QUEUE_READER_URL,
// OPENXCMS_OBJECTS, OPENXCMS_OFFICES_URL, and OPENXCMS_OFFICE_FILES.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/binder"
	"openxcms/internal/calendar"
	"openxcms/internal/objstore"
	"openxcms/internal/office"
	"openxcms/internal/oidc"
	"openxcms/internal/reader"
	"openxcms/internal/store"
	"openxcms/internal/testenv"
	"openxcms/internal/websession"
)

type options struct {
	addr, base, calendar                                      string
	issuer, client, redirect                                  string
	acr, amr                                                  string
	idle, maxAge, shift                                       time.Duration
	dev, noUploads                                            bool
	createOffice, officeType, admin, moveOffice, deleteOffice string
}

func main() {
	var o options
	flag.StringVar(&o.addr, "addr", "127.0.0.1:8098", "listen address")
	flag.StringVar(&o.base, "base", "", "path prefix the service is served under")
	flag.StringVar(&o.calendar, "calendar", "definitions/calendars/example.calendar.yaml", "the court's calendar, for deadlines")
	flag.StringVar(&o.issuer, "oidc-issuer", "", "the identity provider's issuer URL for external readers")
	flag.StringVar(&o.client, "oidc-client-id", "", "this service's own client ID")
	flag.StringVar(&o.redirect, "oidc-redirect", "", "the registered redirect URI, https://<host><base>/api/v1/auth/callback")
	flag.StringVar(&o.acr, "oidc-acr", "", "acr values that meet the MFA requirement, comma-separated")
	flag.StringVar(&o.amr, "oidc-amr", "", "methods every sign-in must include (amr), comma-separated")
	flag.DurationVar(&o.idle, "session-idle", 30*time.Minute, "end a session unused this long")
	flag.DurationVar(&o.maxAge, "session-max", 12*time.Hour, "end every session this long after sign-in")
	flag.DurationVar(&o.shift, "clock-shift", 0, "development only: move the court's clock")
	flag.BoolVar(&o.dev, "dev", false, "development only: choose a fictional person, with three sample offices")
	flag.BoolVar(&o.noUploads, "no-uploads", false, "refuse files from users, for a public demonstration")
	flag.StringVar(&o.createOffice, "create-office", "", "make an office with this name, print its ID, and stop")
	flag.StringVar(&o.officeType, "office-type", office.Law, "with -create-office: law, or supervision for an agency that supervises people")
	flag.StringVar(&o.admin, "admin", "", "with -create-office: the first administrator's account ID")
	flag.StringVar(&o.moveOffice, "move-office", "", "move this office to another database, and stop")
	flag.StringVar(&o.deleteOffice, "delete-moved-office", "", "delete the closed copy of an office that has moved, with its files, and stop")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(o, log); err != nil {
		log.Error("counsel stopped", "error", err)
		os.Exit(1)
	}
}

func list(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

func env(names ...string) error {
	for _, n := range names {
		if os.Getenv(n) == "" {
			return errors.New(n + " is not set")
		}
	}
	return nil
}

func run(o options, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := env("OPENXCMS_OFFICES_URL", "OPENXCMS_OFFICE_FILES"); err != nil {
		return err
	}
	offices, err := store.OpenAnnotation(ctx, "offices", os.Getenv("OPENXCMS_OFFICES_URL"), store.Options{})
	if err != nil {
		return err
	}
	defer offices.Pool.Close()
	files := func(root string) func(string) objstore.Store {
		return func(id string) objstore.Store { return objstore.Dir{Root: filepath.Join(filepath.Clean(root), id)} }
	}
	kept := files(os.Getenv("OPENXCMS_OFFICE_FILES"))
	if o.moveOffice != "" {
		id, err := uuid.Parse(o.moveOffice)
		if err != nil {
			return errors.New("-move-office is not an office ID")
		}
		if err := env("OPENXCMS_OFFICES_TO_URL", "OPENXCMS_OFFICE_FILES_TO"); err != nil {
			return err
		}
		to, err := store.OpenAnnotation(ctx, "offices", os.Getenv("OPENXCMS_OFFICES_TO_URL"), store.Options{})
		if err != nil {
			return err
		}
		defer to.Pool.Close()
		moved, err := office.Move(ctx, offices, to, kept(id.String()), files(os.Getenv("OPENXCMS_OFFICE_FILES_TO"))(id.String()), id)
		if err != nil {
			return err
		}
		fmt.Printf("moved office %s: %d matters, %d documents' files; it is closed in the old database\n", id, moved["office_matter"], moved["office_document_version"])
		return nil
	}

	if o.deleteOffice != "" {
		id, err := uuid.Parse(o.deleteOffice)
		if err != nil {
			return errors.New("-delete-moved-office is not an office ID")
		}
		if err := office.Delete(ctx, offices, id); err != nil {
			return err
		}
		return os.RemoveAll(filepath.Join(filepath.Clean(os.Getenv("OPENXCMS_OFFICE_FILES")), id.String()))
	}
	if err := env("OPENXCMS_EXTERNAL_URL"); err != nil {
		return err
	}
	ext, err := store.OpenExternal(ctx, os.Getenv("OPENXCMS_EXTERNAL_URL"), store.Options{})
	if err != nil {
		return err
	}
	defer ext.Pool.Close()
	if o.createOffice != "" {
		id, err := uuid.Parse(o.admin)
		if err != nil {
			return errors.New("-admin is not an account ID")
		}
		var name string
		if err := ext.Pool.QueryRow(ctx, `SELECT display_name FROM external_user($1::uuid)`, id).Scan(&name); err != nil {
			return errors.New("-admin is not an active external account")
		}
		made, err := office.Create(ctx, offices, o.createOffice, o.officeType, id, name)
		if err != nil {
			return err
		}
		fmt.Println(made)
		return nil
	}

	if err := env("OPENXCMS_QUEUE_READER_URL", "OPENXCMS_OBJECTS"); err != nil {
		return err
	}
	if (o.dev || o.shift != 0) && !testenv.Enabled() {
		return fmt.Errorf("-dev and -clock-shift need %s=DEV", testenv.Var)
	}
	cal, err := calendar.Load(o.calendar)
	if err != nil {
		return err
	}
	q, err := store.OpenQueue(ctx, os.Getenv("OPENXCMS_QUEUE_READER_URL"), store.Options{})
	if err != nil {
		return err
	}
	defer q.Pool.Close()
	var sessions reader.Sessions = office.DevSessions{Base: o.base}
	if !o.dev {
		if sessions, err = signIn(ctx, o, ext, q, log); err != nil {
			return err
		}
	}
	srv := office.New(office.Config{
		Reader:  reader.Config{Sessions: sessions, External: ext, Queue: q, Objects: objstore.Dir{Root: filepath.Clean(os.Getenv("OPENXCMS_OBJECTS"))}, Base: o.base, Log: log},
		Offices: offices, Files: kept, Calendar: cal, NoUploads: o.noUploads, Styles: binder.Styles(), Now: func() time.Time { return time.Now().Add(o.shift) }, Log: log})
	if o.dev {
		if err := srv.SeedDev(ctx); err != nil {
			return err
		}
	}
	hs := &http.Server{Addr: o.addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 5 * time.Minute, WriteTimeout: 5 * time.Minute}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("counsel started", "addr", o.addr, "base", o.base)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func signIn(ctx context.Context, o options, ext *store.External, q *store.Queue, log *slog.Logger) (reader.Sessions, error) {
	acr, amr := list(o.acr), list(o.amr)
	if len(acr) == 0 && len(amr) == 0 {
		return nil, errors.New("set -oidc-acr or -oidc-amr: external readers need MFA")
	}
	ru, err := url.Parse(o.redirect)
	if err != nil || ru.Scheme != "https" || ru.Path != o.base+"/api/v1/auth/callback" {
		return nil, errors.New("-oidc-redirect must be https://<host>" + o.base + "/api/v1/auth/callback")
	}
	p, err := oidc.Discover(ctx, oidc.Config{Issuer: o.issuer, ClientID: o.client, ClientSecret: os.Getenv("OPENXCMS_COUNSEL_OIDC_CLIENT_SECRET"), RedirectURL: o.redirect, ACR: acr, AMR: amr})
	if err != nil {
		return nil, err
	}
	return &websession.Manager{Provider: p, Queue: q, Accounts: reader.Accounts{External: ext}, Client: "counsel",
		Origin: ru.Scheme + "://" + ru.Host, Base: o.base, Idle: o.idle, Max: o.maxAge, Log: log}, nil
}
