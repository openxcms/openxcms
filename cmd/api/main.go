// Command api is the HTTPS and websocket API: it enqueues commands in the
// queue database, stages uploads, pushes outcomes, and reads a replica. It
// never connects to the primary (ADR 0002). Its connections come from the
// environment (scripts/dev-db.sh env sets them in development):
//
//	OPENXCMS_QUEUE_API_URL  the queue database, as the API role
//	OPENXCMS_REPLICA_URL    workspace replica
//	OPENXCMS_REPORTING_URL  reporting replica
//	OPENXCMS_OBJECTS        the object store directory (development)
//	OPENXCMS_PUBLIC_URL     the public replica, which holds only the public projection (ADR 0040), as the public role
//	OPENXCMS_OIDC_CLIENT_SECRET  the OIDC client's secret, with -auth oidc
//
// With -auth oidc it signs users in through the court's OpenID Connect
// provider (ADR 0029); with -auth dev, the default, it accepts the
// development server's sessions, and so runs only with OPENXCMS_ENV=DEV.
// Serve it behind TLS: nginx terminates HTTPS and wss:// in development.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"openxcms/internal/api"
	"openxcms/internal/forms"
	"openxcms/internal/objstore"
	"openxcms/internal/oidc"
	"openxcms/internal/olap"
	"openxcms/internal/reports"
	"openxcms/internal/store"
	"openxcms/internal/websession"
)

// clockShift moves the court's clock in development (see cmd/processor).
var clockShift *time.Duration

func main() {
	addr := flag.String("addr", "127.0.0.1:8095", "listen address")
	base := flag.String("base", "", "path prefix the API is served under, such as /workspace")
	metricsAddr = flag.String("metrics", "127.0.0.1:9195", "internal address for /metrics; never expose it publicly")
	fallback = flag.String("fallback", "", "development only: the stand-in server (cmd/devserver) for what the write path does not cover, such as http://127.0.0.1:9095")
	formsDir = flag.String("forms", "definitions/forms", "court form and packet definitions, for drawing filed forms")
	reportMapping = flag.String("report-mapping", "definitions/reporting/nods.v1.json", "versioned court reporting classifications")
	clockShift = flag.Duration("clock-shift", 0, "development only (OPENXCMS_ENV=DEV): move the court's clock this far ahead, as the processor's -clock-shift does, such as 2472h")
	authMode = flag.String("auth", "dev", "how users sign in: oidc, or dev (development sessions, OPENXCMS_ENV=DEV only)")
	oidcIssuer = flag.String("oidc-issuer", "", "with -auth oidc: the provider's issuer URL")
	oidcClient = flag.String("oidc-client-id", "", "with -auth oidc: the workspace's client ID (the external reader service registers its own)")
	oidcRedirect = flag.String("oidc-redirect", "", "with -auth oidc: the registered redirect URI, https://<host><base>/api/v1/auth/callback")
	oidcACR = flag.String("oidc-acr", "", "with -auth oidc: acr values that meet the court's MFA requirement, comma-separated")
	oidcAMR = flag.String("oidc-amr", "hwk", "with -auth oidc: methods every sign-in must include (amr), comma-separated, such as hwk; empty with -oidc-acr empty accepts any sign-in")
	sessionIdle = flag.Duration("session-idle", 30*time.Minute, "with -auth oidc: end a session unused this long")
	sessionMax = flag.Duration("session-max", 12*time.Hour, "with -auth oidc: end every session this long after sign-in")
	flag.Parse()
	if *clockShift != 0 && os.Getenv("OPENXCMS_ENV") != "DEV" {
		slog.Error("-clock-shift is for development only")
		os.Exit(2)
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(*addr, *base, log); err != nil {
		log.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

var metricsAddr, fallback, formsDir, reportMapping, authMode, oidcIssuer, oidcClient, oidcRedirect, oidcACR, oidcAMR *string
var sessionIdle, sessionMax *time.Duration

func list(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func run(addr, base string, log *slog.Logger) error {
	dev := os.Getenv("OPENXCMS_ENV") == "DEV"
	switch {
	case *authMode != "dev" && *authMode != "oidc":
		return errors.New("-auth is oidc or dev")
	case *authMode == "dev" && !dev:
		return errors.New("-auth dev is for development only (OPENXCMS_ENV=DEV); use -auth oidc")
	case *fallback != "" && !dev:
		return errors.New("-fallback is for development only (OPENXCMS_ENV=DEV)")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	queueURL, replicaURL, objects := os.Getenv("OPENXCMS_QUEUE_API_URL"), os.Getenv("OPENXCMS_REPLICA_URL"), os.Getenv("OPENXCMS_OBJECTS")
	if queueURL == "" || replicaURL == "" || objects == "" {
		return errors.New("set OPENXCMS_QUEUE_API_URL, OPENXCMS_REPLICA_URL, and OPENXCMS_OBJECTS")
	}
	q, err := store.OpenQueue(ctx, queueURL, store.Options{})
	if err != nil {
		return err
	}
	defer q.Pool.Close()
	replica, err := store.OpenReplica(ctx, replicaURL, store.Options{})
	if err != nil {
		return err
	}
	defer replica.Pool.Close()
	lib, err := forms.Load(*formsDir)
	if err != nil {
		return err
	}
	dir := objstore.Dir{Root: filepath.Clean(objects)}
	cfg := api.Config{Now: func() time.Time { return time.Now().Add(*clockShift) }, Queue: q, Replica: replica, Staging: dir, Objects: dir, Forms: lib,
		Auth: api.DevSessions{Replica: replica}, Base: base, Log: log, EnforceRoles: true}
	raw, err := os.ReadFile(*reportMapping)
	if err != nil {
		return err
	}
	cfg.ReportMapping, err = reports.ParseMapping(raw)
	if err != nil {
		return err
	}
	reportURL := os.Getenv("OPENXCMS_REPORTING_URL")
	if reportURL == "" {
		if os.Getenv("OPENXCMS_ENV") != "DEV" {
			return errors.New("set OPENXCMS_REPORTING_URL for reports")
		}
		reportURL = replicaURL
	}
	cfg.Reporting, err = store.OpenReplica(ctx, reportURL, store.Options{})
	if err != nil {
		return err
	}
	defer cfg.Reporting.Pool.Close()
	if endpoint := os.Getenv("OPENXCMS_CLICKHOUSE_URL"); endpoint != "" {
		cfg.OLAP, err = olap.NewReader(olap.Config{
			URL: endpoint, Dev: dev, User: os.Getenv("OPENXCMS_CLICKHOUSE_USER"),
			Password: os.Getenv("OPENXCMS_CLICKHOUSE_PASSWORD"),
		})
		if err != nil {
			return err
		}
	}
	if *authMode == "oidc" {
		redirect, err := url.Parse(*oidcRedirect)
		if err != nil || redirect.Scheme != "https" || redirect.Path != base+"/api/v1/auth/callback" {
			return errors.New("-oidc-redirect must be https://<host>" + base + "/api/v1/auth/callback")
		}
		p, err := oidc.Discover(ctx, oidc.Config{Issuer: *oidcIssuer, ClientID: *oidcClient, ClientSecret: os.Getenv("OPENXCMS_OIDC_CLIENT_SECRET"),
			RedirectURL: *oidcRedirect, Scopes: []string{"openid"}, ACR: list(*oidcACR), AMR: list(*oidcAMR)})
		if err != nil {
			return err
		}
		cfg.Auth = &websession.Manager{Provider: p, Queue: q, Accounts: api.StaffAccounts{Replica: replica}, Client: "workspace",
			Origin: redirect.Scheme + "://" + redirect.Host, Base: base, Idle: *sessionIdle, Max: *sessionMax, Log: log}
		log.Info("oidc sign-in", "issuer", *oidcIssuer)
	}
	// The court's annotation database: its staff's notes, flags,
	// annotations, and bookmarks (ADR 0018). Without it they stay with the
	// development server.
	if u := os.Getenv("OPENXCMS_ANNOTATION_URL"); u != "" {
		if cfg.Annotation, err = store.OpenAnnotation(ctx, "court", u, store.Options{}); err != nil {
			return err
		}
		defer cfg.Annotation.Pool.Close()
	}
	// The judges' annotation database: their bench (ADR 0065). It has its own
	// role, which the court's other annotations do not share.
	if u := os.Getenv("OPENXCMS_JUDGES_URL"); u != "" {
		if cfg.Judges, err = store.OpenAnnotation(ctx, "judges", u, store.Options{}); err != nil {
			return err
		}
		defer cfg.Judges.Pool.Close()
	}
	// The public API's own role, which may read only the public projection
	// (ADR 0028). Without it the projection is read through the replica pool.
	if u := os.Getenv("OPENXCMS_PUBLIC_URL"); u != "" {
		if cfg.Public, err = store.OpenPublic(ctx, u, store.Options{}); err != nil {
			return err
		}
		defer cfg.Public.Pool.Close()
	} else {
		log.Warn("OPENXCMS_PUBLIC_URL is not set: the public API reads the projection as the replica role")
	}
	if *fallback != "" {
		if cfg.Fallback, err = url.Parse(*fallback); err != nil || cfg.Fallback.Host == "" {
			return errors.New("-fallback must be an absolute URL")
		}
	}
	srv := api.New(cfg)
	go func() {
		if err := srv.Run(ctx); err != nil {
			log.Error("command outcomes stopped", "error", err)
			stop()
		}
	}()
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", srv.Metrics())
	ms := &http.Server{Addr: *metricsAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := ms.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Error("metrics stopped", "error", err)
		}
	}()
	defer ms.Close()
	hs := &http.Server{Addr: addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("api started", "addr", addr)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
