package integration

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/migrate"
)

// Creating a test's tables takes longer than most tests, and most tests
// wait for the databases. So the schemas of the next test are made while
// the current one runs, and the last one's are dropped the same way. Every
// test still has empty schemas of its own, made by the real migrations.

// part is a schema on one database: the migration sets that fill it, and
// whether names are also looked up in public.
type part struct {
	env    string
	sets   []string
	public bool
}

var schemaKinds = map[string][]part{
	"wp": {
		{"OPENXCMS_TEST_DATABASE_URL", []string{"primary", "dev-seed"}, true},
		{"OPENXCMS_TEST_QUEUE_URL", []string{"queue"}, true},
		{"OPENXCMS_TEST_ANNOTATION_URL", []string{"annotation"}, true},
	},
	"annotation": {{"OPENXCMS_TEST_ANNOTATION_URL", []string{"annotation"}, false}},
}

type schemas struct {
	name  string
	conns []*pgx.Conn
	err   error
}

var ahead = struct {
	sync.Mutex
	next  map[string]chan schemas
	used  map[string]bool
	drops sync.WaitGroup
}{next: map[string]chan schemas{}, used: map[string]bool{}}

var schemaCount atomic.Int64

func makeSchemas(kind string) schemas {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// The process ID keeps two runs at once apart.
	s := schemas{name: fmt.Sprintf("natcms_%s_%d_%d_%d", kind, os.Getpid(), time.Now().UnixNano(), schemaCount.Add(1))}
	for _, p := range schemaKinds[kind] {
		if os.Getenv(p.env) == "" {
			continue
		}
		conn, err := pgx.Connect(ctx, os.Getenv(p.env))
		if err != nil {
			s.err = err
			return s
		}
		s.conns = append(s.conns, conn)
		path := s.name
		if p.public {
			path += ", public"
		}
		if _, s.err = conn.Exec(ctx, "CREATE SCHEMA "+s.name+"; SET search_path TO "+path); s.err != nil {
			return s
		}
		for _, set := range p.sets {
			if _, s.err = migrate.Apply(ctx, conn, migrate.Dir("../.."), set); s.err != nil {
				return s
			}
		}
	}
	return s
}

func (s schemas) drop() {
	for _, conn := range s.conns {
		if _, err := conn.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+s.name+" CASCADE"); err != nil {
			fmt.Fprintln(os.Stderr, "a test schema was not dropped:", err)
		}
		_ = conn.Close(context.Background())
	}
}

// newSchemas gives the test schemas of its own, the same name on every
// database, and starts on the next test's. The first test of a run starts
// none, so running one test makes no more than it needs.
func newSchemas(t *testing.T, kind string) string {
	t.Helper()
	ahead.Lock()
	ready := ahead.next[kind]
	delete(ahead.next, kind)
	if ahead.used[kind] {
		next := make(chan schemas, 1)
		ahead.next[kind] = next
		go func() { next <- makeSchemas(kind) }()
	}
	ahead.used[kind] = true
	ahead.Unlock()
	var s schemas
	if ready != nil {
		s = <-ready
	} else {
		s = makeSchemas(kind)
	}
	t.Cleanup(func() { ahead.drops.Go(s.drop) })
	if s.err != nil {
		t.Fatal(s.err)
	}
	return s.name
}

// dropSchemas clears away what is left at the end of the run.
func dropSchemas() {
	ahead.Lock()
	defer ahead.Unlock()
	for _, next := range ahead.next {
		(<-next).drop()
	}
	ahead.drops.Wait()
}
