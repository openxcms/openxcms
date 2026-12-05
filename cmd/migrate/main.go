// Command migrate applies one migration set to one database:
//
//	go run ./cmd/migrate -set queue -url "$OPENXCMS_QUEUE_URL"
//
// Sets: primary, queue, annotation, and dev-seed (only with OPENXCMS_ENV=DEV).
// Only the processor deployment runs the primary set (AGENTS.md).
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
)

func main() {
	set := flag.String("set", "", "migration set: "+strings.Join(migrate.Sets, ", "))
	url := flag.String("url", "", "database URL (default: $OPENXCMS_MIGRATE_URL)")
	root := flag.String("root", ".", "repository root, holding migrations/")
	flag.Parse()
	if *url == "" {
		*url = os.Getenv("OPENXCMS_MIGRATE_URL")
	}
	if !slices.Contains(migrate.Sets, *set) || *url == "" {
		fmt.Fprintln(os.Stderr, "usage: migrate -set "+strings.Join(migrate.Sets, "|")+" -url postgres://…")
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
}
