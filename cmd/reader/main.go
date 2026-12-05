// Command reader is the external reader service (ADR 0030): a read-only
// HTTPS API for attorneys and other approved external readers, limited to
// the cases they appear in. It signs readers in through the court's OIDC
// provider with its own client registration, on its own origin, and never
// accepts staff accounts. It reads a replica only through the external_*
// functions and writes only sessions and read audits to the queue
// database. Its connections come from the environment:
//
//	OPENXCMS_EXTERNAL_URL        a replica, as the role that may only call external_* functions
//	OPENXCMS_QUEUE_READER_URL    the queue database, as the reader service's role
//	OPENXCMS_OBJECTS             the object store directory (development)
//	OPENXCMS_READER_OIDC_CLIENT_SECRET  its OIDC client's secret
//
// Serve it behind TLS on its own host name, apart from the workspace.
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

	"openxcms/internal/objstore"
	"openxcms/internal/oidc"
	"openxcms/internal/reader"
	"openxcms/internal/store"
	"openxcms/internal/websession"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8096", "listen address")
	base := flag.String("base", "", "path prefix the service is served under")
	issuer := flag.String("oidc-issuer", "", "the identity provider's issuer URL for external readers")
	client := flag.String("oidc-client-id", "", "the reader service's own client ID, registered apart from the workspace's")
	redirect := flag.String("oidc-redirect", "", "the registered redirect URI, https://<reader host><base>/api/v1/auth/callback")
	acr := flag.String("oidc-acr", "", "acr values that meet the court's MFA requirement for external readers, comma-separated")
	amr := flag.String("oidc-amr", "", "methods every sign-in must include (amr), comma-separated, such as hwk or swk for a passkey")
	idle := flag.Duration("session-idle", 30*time.Minute, "end a session unused this long")
	maxAge := flag.Duration("session-max", 12*time.Hour, "end every session this long after sign-in")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(*addr, *base, *issuer, *client, *redirect, list(*acr), list(*amr), *idle, *maxAge, log); err != nil {
		log.Error("reader stopped", "error", err)
		os.Exit(1)
	}
}

func list(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func run(addr, base, issuer, client, redirect string, acr, amr []string, idle, maxAge time.Duration, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	extURL, queueURL, objects := os.Getenv("OPENXCMS_EXTERNAL_URL"), os.Getenv("OPENXCMS_QUEUE_READER_URL"), os.Getenv("OPENXCMS_OBJECTS")
	if extURL == "" || queueURL == "" || objects == "" {
		return errors.New("set OPENXCMS_EXTERNAL_URL, OPENXCMS_QUEUE_READER_URL, and OPENXCMS_OBJECTS")
	}
	if len(acr) == 0 && len(amr) == 0 {
		return errors.New("set -oidc-acr or -oidc-amr: external readers need MFA")
	}
	ru, err := url.Parse(redirect)
	if err != nil || ru.Scheme != "https" || ru.Path != base+"/api/v1/auth/callback" {
		return errors.New("-oidc-redirect must be https://<host>" + base + "/api/v1/auth/callback")
	}
	ext, err := store.OpenExternal(ctx, extURL, store.Options{})
	if err != nil {
		return err
	}
	defer ext.Pool.Close()
	q, err := store.OpenQueue(ctx, queueURL, store.Options{})
	if err != nil {
		return err
	}
	defer q.Pool.Close()
	p, err := oidc.Discover(ctx, oidc.Config{Issuer: issuer, ClientID: client, ClientSecret: os.Getenv("OPENXCMS_READER_OIDC_CLIENT_SECRET"),
		RedirectURL: redirect, ACR: acr, AMR: amr})
	if err != nil {
		return err
	}
	sessions := &websession.Manager{Provider: p, Queue: q, Accounts: reader.Accounts{External: ext}, Client: "reader",
		Origin: ru.Scheme + "://" + ru.Host, Base: base, Idle: idle, Max: maxAge, Log: log}
	dir := objstore.Dir{Root: filepath.Clean(objects)}
	srv := reader.New(reader.Config{Sessions: sessions, External: ext, Queue: q, Objects: dir, Base: base, Log: log})
	hs := &http.Server{Addr: addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("reader started", "addr", addr)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
