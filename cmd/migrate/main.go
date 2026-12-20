// Command migrate applies one migration set to one database:
//
//	go run ./cmd/migrate -set queue -url "$OPENXCMS_QUEUE_URL"
//
// Sets: primary, queue, annotation, public, config, and dev-seed (only with
// OPENXCMS_ENV=DEV). Only the processor deployment runs the primary set
// (AGENTS.md).
//
// The public replica (ADR 0040) takes two more steps, after the migrations:
//
//	go run ./cmd/migrate -set primary -url "$PRIMARY_MIGRATE_URL" -publish
//	go run ./cmd/migrate -set public -url "$PUBLIC_MIGRATE_URL" -subscribe "$PUBLICATION_SOURCE"
//
// -publish creates or updates the primary's openxcms_public publication
// (internal/publicreplica.Tables). -subscribe creates or refreshes the
// public replica's subscription to it; its value is the connection string
// to the primary as the publication role.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/migrate"
	"openxcms/internal/publicreplica"
)

func main() {
	set := flag.String("set", "", "migration set: "+strings.Join(migrate.Sets, ", "))
	url := flag.String("url", "", "database URL (default: $OPENXCMS_MIGRATE_URL)")
	root := flag.String("root", ".", "repository root, holding migrations/")
	publish := flag.Bool("publish", false, "with -set primary: create or update the public replica's publication")
	subscribe := flag.String("subscribe", "", "with -set public: subscribe to the primary's publication, given this connection string")
	flag.Parse()
	if *url == "" {
		*url = os.Getenv("OPENXCMS_MIGRATE_URL")
	}
	if !slices.Contains(migrate.Sets, *set) || *url == "" || (*publish && *set != "primary") || (*subscribe != "" && *set != "public") {
		fmt.Fprintln(os.Stderr, "usage: migrate -set "+strings.Join(migrate.Sets, "|")+" -url postgres://… [-publish (primary) | -subscribe conninfo (public)]")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, *url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	defer conn.Close(context.Background())
	res, err := migrate.Apply(ctx, conn, migrate.Dir(*root), *set)
	for _, f := range res.Applied {
		fmt.Printf("applied %s/%s\n", *set, f)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s: %d applied, %d already applied\n", *set, len(res.Applied), len(res.Skipped))
	if *publish {
		if err := publicreplica.Publish(ctx, conn, publicreplica.Publication); err != nil {
			fmt.Fprintln(os.Stderr, "migrate: publish:", err)
			os.Exit(1)
		}
		fmt.Println("published", publicreplica.Publication)
	}
	if *subscribe != "" {
		if err := publicreplica.Subscribe(ctx, conn, publicreplica.Publication, publicreplica.Publication, *subscribe); err != nil {
			fmt.Fprintln(os.Stderr, "migrate: subscribe:", err)
			os.Exit(1)
		}
		fmt.Println("subscribed", publicreplica.Publication)
	}
}
