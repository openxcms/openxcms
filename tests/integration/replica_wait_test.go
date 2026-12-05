package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/store"
)

// A read whose consistency token the replica has already passed returns
// without asking the replica again; one the replica has not reached still
// asks; and a new connection forgets what was seen, since a standby that
// restarts may come back showing less than it had replayed.
func TestReplicaWaitRemembersWhatItSaw(t *testing.T) {
	url := os.Getenv("OPENXCMS_TEST_REPLICA_URL")
	if url == "" {
		t.Skip("set OPENXCMS_TEST_REPLICA_URL to run replica tests (scripts/dev-db.sh env)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := store.OpenReplica(ctx, url, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Pool.Close()
	var standby bool
	var replayed string
	if err := r.Pool.QueryRow(ctx, `SELECT pg_is_in_recovery(), COALESCE(pg_last_wal_replay_lsn()::text, '')`).Scan(&standby, &replayed); err != nil {
		t.Fatal(err)
	}
	if !standby || replayed == "" {
		t.Skip("OPENXCMS_TEST_REPLICA_URL is not a streaming standby")
	}

	// Before anything is known, a wait asks the replica: a cancelled
	// context fails it.
	done, stop := context.WithCancel(ctx)
	stop()
	if err := r.WaitFor(done, replayed, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("first wait with a cancelled context: %v, want context.Canceled", err)
	}

	// One wait that asks; after it, the same token and lower ones are
	// answered from what it saw, with no query to fail.
	if err := r.WaitFor(ctx, replayed, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	for _, lsn := range []string{replayed, "0/1"} {
		if err := r.WaitFor(done, lsn, time.Second); err != nil {
			t.Errorf("wait for %s, already passed: %v", lsn, err)
		}
	}

	// A token beyond what was seen still asks.
	if err := r.WaitFor(done, "FFFFFFFF/0", time.Second); !errors.Is(err, context.Canceled) {
		t.Errorf("wait beyond what was seen: %v, want context.Canceled", err)
	}
	if err := r.WaitFor(ctx, "FFFFFFFF/0", 50*time.Millisecond); !errors.Is(err, store.ErrReplicaBehind) {
		t.Errorf("wait for an LSN the replica cannot reach: %v, want ErrReplicaBehind", err)
	}

	// A new connection forgets.
	r.Pool.Reset()
	if err := r.Pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.WaitFor(done, replayed, time.Second); !errors.Is(err, context.Canceled) {
		t.Errorf("wait after a new connection: %v, want context.Canceled", err)
	}
}

// The replica waits with WAIT FOR LSN for a write the primary has just made,
// and waits that are still blocked leave connections for other reads.
func TestReplicaWaitsOnTheServer(t *testing.T) {
	for _, env := range []string{"OPENXCMS_TEST_DATABASE_URL", "OPENXCMS_TEST_REPLICA_URL"} {
		if os.Getenv(env) == "" {
			t.Skip("set " + env + " to run replica tests (scripts/dev-db.sh env)")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := store.OpenReplica(ctx, os.Getenv("OPENXCMS_TEST_REPLICA_URL"), store.Options{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Pool.Close()
	var standby bool
	if err := r.Pool.QueryRow(ctx, `SELECT pg_is_in_recovery()`).Scan(&standby); err != nil {
		t.Fatal(err)
	}
	if !standby {
		t.Skip("OPENXCMS_TEST_REPLICA_URL is not a streaming standby")
	}

	// A write on the primary, standing in for the processor's commit.
	primary, err := pgx.Connect(ctx, os.Getenv("OPENXCMS_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close(context.Background())
	schema := fmt.Sprintf("natcms_wait_%d", time.Now().UnixNano())
	var lsn string
	if _, err := primary.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	if err := primary.QueryRow(ctx, "SELECT pg_current_wal_lsn()::text").Scan(&lsn); err != nil {
		t.Fatal(err)
	}
	defer primary.Exec(context.Background(), "DROP SCHEMA "+schema) //nolint:errcheck
	if err := r.WaitFor(ctx, lsn, 5*time.Second); err != nil {
		t.Fatalf("wait for the primary's write: %v", err)
	}
	var visible bool
	if err := r.Pool.QueryRow(ctx, `SELECT to_regnamespace($1) IS NOT NULL`, schema).Scan(&visible); err != nil || !visible {
		t.Fatalf("after the wait the replica should have schema %s: %v %v", schema, visible, err)
	}

	// Three waits for an LSN the replica will not reach, on a pool of two:
	// one waits on the server, the others for a slot, and a plain read
	// still gets the other connection.
	errs := make(chan error, 3)
	for range 3 {
		go func() { errs <- r.WaitFor(ctx, "FFFFFFFF/0", time.Second) }()
	}
	time.Sleep(100 * time.Millisecond)
	rctx, rcancel := context.WithTimeout(ctx, 300*time.Millisecond)
	var one int
	err = r.Pool.QueryRow(rctx, `SELECT 1`).Scan(&one)
	rcancel()
	if err != nil {
		t.Errorf("a read while waits are blocked: %v", err)
	}
	for range 3 {
		if err := <-errs; !errors.Is(err, store.ErrReplicaBehind) {
			t.Errorf("wait for an unreachable LSN: %v, want ErrReplicaBehind", err)
		}
	}
}
