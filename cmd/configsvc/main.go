// Command configsvc serves the data binder (ADR 0046) and the configuration
// area (ADR 0041): the page at
// /config/ with the deployment's databases and integrations and their
// settings, each change recorded with its reason. Only a System Admin opens
// either (ADR 0052). Its connections come from the environment:
//
//	OPENXCMS_CONFIG_URL    the configuration database, as the service's role
//	OPENXCMS_REPLICA_URL   the workspace replica, to find the System Admin and staff roles
//
// It never connects to the primary. For now it signs every
// visitor in as the development System Admin, so it refuses to start unless OPENXCMS_ENV=DEV; OIDC
// sign-in (internal/websession) comes before any production use.
//
//	OPENXCMS_ENV=DEV configsvc -catalog ui/config/catalog.yaml -base /config -addr 127.0.0.1:8097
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
	"syscall"
	"time"

	"openxcms/internal/binder"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/internal/store"
	"openxcms/internal/testenv"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8097", "listen address")
	base := flag.String("base", "/config", "path prefix the area is served under")
	catalogPath := flag.String("catalog", "ui/config/catalog.yaml", "the configuration catalog")
	workspace := flag.String("workspace", "http://127.0.0.1:8095/workspace", "the workspace API, which computes the data binder's results")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if !testenv.Enabled() {
		fmt.Fprintf(os.Stderr, "configsvc: refusing to start: %s=%q; until OIDC sign-in is added it runs only when %s=DEV\n", testenv.Var, os.Getenv(testenv.Var), testenv.Var)
		os.Exit(2)
	}
	if err := run(*addr, *base, *catalogPath, *workspace, log); err != nil {
		log.Error("configsvc stopped", "error", err)
		os.Exit(1)
	}
}

func run(addr, base, catalogPath, workspace string, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cat, err := configarea.Load(catalogPath)
	if err != nil {
		return err
	}
	results, err := url.Parse(workspace)
	if err != nil || results.Host == "" {
		return errors.New("-workspace is not a URL")
	}
	for _, env := range []string{"OPENXCMS_CONFIG_URL", "OPENXCMS_REPLICA_URL"} {
		if os.Getenv(env) == "" {
			return errors.New(env + " is not set (scripts/dev-db.sh env)")
		}
	}
	cfg, err := store.OpenConfig(ctx, os.Getenv("OPENXCMS_CONFIG_URL"), store.Options{MaxConns: 8})
	if err != nil {
		return err
	}
	defer cfg.Pool.Close()
	replica, err := store.OpenReplica(ctx, os.Getenv("OPENXCMS_REPLICA_URL"), store.Options{MaxConns: 4})
	if err != nil {
		return err
	}
	defer replica.Pool.Close()
	st := &configarea.Store{Pool: cfg.Pool, Catalog: cat}
	if err := st.Sync(ctx); err != nil {
		return fmt.Errorf("sync the catalog: %w", err)
	}
	if _, err := dataarea.SyncSchema(ctx, replica, cfg); err != nil {
		return fmt.Errorf("sync editor schema: %w", err)
	}
	go dataarea.FollowSchema(ctx, replica, cfg, time.Minute, log)
	admin := configarea.DevAdmin{Replica: replica}
	srv := &configarea.Server{Base: base, Store: st, Auth: admin, BinderStyles: binder.Styles(), Log: log}
	mux := http.NewServeMux()
	mux.Handle(base+"/", srv.Handler())
	var email *dataarea.Email
	if endpoint := os.Getenv("OPENXCMS_DATA_MAIL_URL"); endpoint != "" {
		email = &dataarea.Email{Endpoint: endpoint, From: os.Getenv("OPENXCMS_DATA_MAIL_FROM"), Token: os.Getenv("OPENXCMS_DATA_MAIL_TOKEN"), Origin: os.Getenv("OPENXCMS_DATA_ORIGIN"), Replica: replica}
	}
	if err := dataarea.MountScheduled(ctx, mux, cfg.Pool, admin, "ui", email); err != nil {
		return err
	}
	dataarea.MountResults(mux, admin, results)
	hs := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("configsvc started", "addr", addr, "base", base, "items", len(cat.Items()))
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
