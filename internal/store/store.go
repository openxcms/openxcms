// Package store holds the database connection types. Each database has its
// own type, so a function that takes a *Replica cannot be handed the
// primary by mistake (ADR 0002):
//
//   - Primary: the court record. Only cmd/processor constructs one;
//     TestOnlyProcessorOpensThePrimary enforces it.
//   - Replica: every API read, waiting for a commit LSN when asked.
//   - Queue: the queue database (ADR 0003): the API enqueues, the processor
//     claims and records outcomes.
//   - Annotation: one organization's annotation database (ADR 0018).
//   - Public: the public replica, which holds only the public projection
//     (ADR 0040), as a role that may read only it (ADR 0028); the public
//     API's only database.
//   - External: a replica, as the role the external reader service uses,
//     which may only call the external_* functions (ADR 0030).
//   - Config: the configuration database (ADR 0041), the configuration
//     area's settings and their history; never the court record.
package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Primary is a pool on the primary.
type Primary struct{ Pool *pgxpool.Pool }

// Replica is a pool on a streaming replica.
type Replica struct {
	Pool *pgxpool.Pool

	// reached is the highest replay LSN WaitFor has seen on the replica, so
	// a read whose token the replica has already passed need not ask again.
	// Zero means nothing is known. It is kept only when the pool names one
	// server (cached), and cleared whenever the pool opens a connection: a
	// standby that restarts may come back showing less than it had replayed.
	reached atomic.Uint64
	cached  bool

	// waiting holds a slot for each WAIT FOR LSN in progress. A wait keeps
	// its connection until the replica catches up, so at most half the pool
	// may wait, and reads that need no wait still find a connection.
	waiting     chan struct{}
	waitingOnce sync.Once
}

// Public is a pool on the public replica as the public role. The public
// replica holds only the public_* tables, by logical replication (ADR 0040).
type Public struct{ Pool *pgxpool.Pool }

// OpenPublic connects to the public replica as the public role.
func OpenPublic(ctx context.Context, url string, o Options) (*Public, error) {
	pool, _, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	return &Public{Pool: pool}, nil
}

// External is a pool on a replica as the external reader role, which may
// execute the external_* functions and read nothing else.
type External struct{ Pool *pgxpool.Pool }

// OpenExternal connects to a replica as the external reader role.
func OpenExternal(ctx context.Context, url string, o Options) (*External, error) {
	pool, _, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	return &External{Pool: pool}, nil
}

// Config is a pool on the configuration database.
type Config struct{ Pool *pgxpool.Pool }

// OpenConfig connects to the configuration database.
func OpenConfig(ctx context.Context, url string, o Options) (*Config, error) {
	pool, _, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	return &Config{Pool: pool}, nil
}

// Queue is a pool on the queue database.
type Queue struct {
	Pool *pgxpool.Pool
	cfg  *pgxpool.Config
	// LockSpace sets this queue's partition locks apart from those of another
	// queue in the same database; zero is the usual space. Every processor of
	// one queue must use the same. Only the tests, which put many queues in
	// one database, set it.
	LockSpace int32
}

// Annotation is a pool on one organization's annotation database.
type Annotation struct {
	Pool         *pgxpool.Pool
	Organization string
	cfg          *pgxpool.Config
}

// Options adjust a pool. SearchPath is for tests, which work in a schema
// of their own.
type Options struct {
	SearchPath string
	MaxConns   int32
	// Tracer sees every query before it is sent. The integration tests use
	// one to make a chosen query fail.
	Tracer pgx.QueryTracer

	afterConnect func(context.Context, *pgx.Conn) error
}

func open(ctx context.Context, url string, o Options) (*pgxpool.Pool, *pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, nil, errors.New("store: bad database URL") // never echo the URL: it holds a password
	}
	if o.SearchPath != "" {
		cfg.ConnConfig.RuntimeParams["search_path"] = o.SearchPath
	}
	if o.MaxConns > 0 {
		cfg.MaxConns = o.MaxConns
	}
	cfg.AfterConnect = o.afterConnect
	cfg.ConnConfig.Tracer = o.Tracer
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("store: %w", err)
	}
	return pool, cfg, nil
}

// OpenPrimary connects to the primary. Only cmd/processor (and tests that
// stand in for it) may call it.
func OpenPrimary(ctx context.Context, url string, o Options) (*Primary, error) {
	pool, _, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	var inRecovery bool
	if err := pool.QueryRow(ctx, "SELECT pg_is_in_recovery()").Scan(&inRecovery); err != nil || inRecovery {
		pool.Close()
		return nil, errors.New("store: the primary URL names a replica")
	}
	return &Primary{Pool: pool}, nil
}

// OpenReplica connects to a replica.
func OpenReplica(ctx context.Context, url string, o Options) (*Replica, error) {
	r := &Replica{}
	o.afterConnect = func(context.Context, *pgx.Conn) error {
		r.reached.Store(0)
		return nil
	}
	pool, cfg, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	r.Pool = pool
	// A URL with several hosts may reach different replicas, each at its own
	// replay position: then every wait asks the server.
	r.cached = len(cfg.ConnConfig.Fallbacks) == 0
	return r, nil
}

// OpenQueue connects to the queue database.
func OpenQueue(ctx context.Context, url string, o Options) (*Queue, error) {
	pool, cfg, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	return &Queue{Pool: pool, cfg: cfg}, nil
}

// Listen opens a connection of its own, outside the pool, for LISTEN and
// for session-level advisory locks that must outlive a pooled connection.
func (q *Queue) Listen(ctx context.Context) (*pgx.Conn, error) {
	return pgx.ConnectConfig(ctx, q.cfg.ConnConfig.Copy())
}

// OpenAnnotation connects to an organization's annotation database, or to
// the one attorney offices share (ADR 0059). Only the API calls it, for the
// court's staff, and cmd/counsel, for the signed-in person's office.
func OpenAnnotation(ctx context.Context, organization, url string, o Options) (*Annotation, error) {
	pool, cfg, err := open(ctx, url, o)
	if err != nil {
		return nil, err
	}
	return &Annotation{Pool: pool, Organization: organization, cfg: cfg}, nil
}

// Listen opens a connection of its own, outside the pool, for LISTEN: each
// API instance hears of the others' annotation writes (ADR 0018).
func (a *Annotation) Listen(ctx context.Context) (*pgx.Conn, error) {
	return pgx.ConnectConfig(ctx, a.cfg.ConnConfig.Copy())
}

// ErrReplicaBehind reports that the replica did not reach a commit LSN in
// time; the caller may retry or answer that the data is not yet visible.
var ErrReplicaBehind = errors.New("store: the replica has not caught up with the write yet")

// ErrBadLSN reports a consistency token that is not an LSN.
var ErrBadLSN = errors.New("store: not an LSN")

// WaitFor waits until the replica has replayed lsn, the consistency token a
// command's result carries, so a user reads their own write. A token at or
// below the highest replay LSN already seen returns at once, without a query.
// Otherwise the replica itself waits, with PostgreSQL 19's WAIT FOR LSN
// (ADR 0036). A server that is not in recovery, such as a promoted standby,
// has everything, so the wait succeeds there.
func (r *Replica) WaitFor(ctx context.Context, lsn string, timeout time.Duration) error {
	if lsn == "" {
		return nil
	}
	want, ok := ParseLSN(lsn)
	if !ok {
		return ErrBadLSN
	}
	if r.cached && want <= r.reached.Load() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	slots := r.slots()
	t := time.NewTimer(timeout)
	select {
	case slots <- struct{}{}:
		t.Stop()
	case <-ctx.Done():
		t.Stop()
		return ctx.Err()
	case <-t.C:
		return ErrReplicaBehind
	}
	defer func() { <-slots }()
	ms := max((time.Until(deadline)+time.Millisecond-1)/time.Millisecond, 1)
	// A utility statement takes no parameters. The LSN is written back from
	// the number it parsed to, so nothing but hexadecimal reaches the SQL;
	// the simple protocol keeps each LSN out of the statement cache.
	var status string
	err := r.Pool.QueryRow(ctx, fmt.Sprintf(`WAIT FOR LSN '%X/%X' WITH (TIMEOUT '%dms', NO_THROW)`, want>>32, uint32(want), ms),
		pgx.QueryExecModeSimpleProtocol).Scan(&status)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	switch status {
	case "success":
		if r.cached {
			r.raise(want)
		}
		return nil
	case "not in recovery":
		return nil
	case "timeout":
		return ErrReplicaBehind
	}
	return fmt.Errorf("store: WAIT FOR LSN answered %q", status)
}

// slots is the semaphore that bounds the waits in progress.
func (r *Replica) slots() chan struct{} {
	r.waitingOnce.Do(func() {
		n := int32(2)
		if r.Pool != nil {
			n = max(r.Pool.Config().MaxConns/2, 1)
		}
		r.waiting = make(chan struct{}, n)
	})
	return r.waiting
}

// raise raises the highest replay LSN seen to v, if v is higher.
func (r *Replica) raise(v uint64) {
	for {
		cur := r.reached.Load()
		if v <= cur || r.reached.CompareAndSwap(cur, v) {
			return
		}
	}
}

// ParseLSN reads a PostgreSQL LSN, two hexadecimal halves joined by a slash
// ("16/B374D848"), as one number that orders as the LSNs do.
func ParseLSN(s string) (uint64, bool) {
	hi, lo, ok := strings.Cut(s, "/")
	if !ok || hi == "" || lo == "" || len(hi) > 8 || len(lo) > 8 {
		return 0, false
	}
	h, err1 := strconv.ParseUint(hi, 16, 32)
	l, err2 := strconv.ParseUint(lo, 16, 32)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return h<<32 | l, true
}

// ReplicaLag is how far the replica's replay is behind its last received
// WAL, for the replica lag metric.
func (r *Replica) ReplicaLag(ctx context.Context) (time.Duration, error) {
	var secs float64
	// An idle primary sends nothing new, so time since the last replayed
	// transaction grows without any lag: a replica that has replayed all it
	// received is not behind.
	err := r.Pool.QueryRow(ctx, `SELECT CASE WHEN NOT pg_is_in_recovery() OR pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0
		ELSE COALESCE(EXTRACT(EPOCH FROM now() - pg_last_xact_replay_timestamp()), 0) END`).Scan(&secs)
	return time.Duration(secs * float64(time.Second)), err
}
