// Command olap builds the ClickHouse case flow projection from a reporting
// standby. The default is a single refresh for a scheduler or a first load.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"openxcms/internal/olap"
	"openxcms/internal/store"
)

func main() {
	interval := flag.Duration("interval", 0, "delay between refreshes, zero runs once")
	flag.Parse()
	if *interval < 0 || flag.NArg() != 0 {
		log.Fatal("expected -interval with a nonnegative duration")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	url := os.Getenv("OPENXCMS_REPORTING_URL")
	if url == "" {
		log.Fatal("set OPENXCMS_REPORTING_URL to a streaming reporting replica")
	}
	loader, err := olap.NewLoader(olap.Config{
		URL: os.Getenv("OPENXCMS_CLICKHOUSE_URL"), Dev: os.Getenv("OPENXCMS_ENV") == "DEV",
		User: os.Getenv("OPENXCMS_CLICKHOUSE_LOADER_USER"), Password: os.Getenv("OPENXCMS_CLICKHOUSE_LOADER_PASSWORD"),
	})
	if err != nil {
		log.Fatal(err)
	}
	replica, err := store.OpenReplica(ctx, url, store.Options{MaxConns: 1})
	if err != nil {
		log.Fatal("cannot open reporting replica")
	}
	defer replica.Pool.Close()
	for {
		start := time.Now()
		snapshot, err := loader.Refresh(ctx, replica)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("OLAP refresh failed: %v", err)
			if *interval == 0 {
				os.Exit(1)
			}
		} else {
			log.Printf("OLAP refresh committed rows=%d hearings=%d replayLSN=%s duration=%s", snapshot.Rows, snapshot.Hearings, snapshot.ReplayLSN, time.Since(start))
		}
		if *interval == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(*interval):
		}
	}
}
