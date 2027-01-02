// Package queue is the queue database (ADR 0003): the write-ahead log of
// accepted commands. The API enqueues; the command processor takes a
// partition, claims its commands in order, and records each outcome.
package queue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/store"
)

// Partitions is the fixed number of partitions. Changing it would move keys
// between partitions, so it is part of the queue database's schema.
const Partitions = 64

// Partition is the partition a key hashes into.
func Partition(key string) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() % Partitions)
}

// Body is what the caller submitted: the command's type, target, and input.
type Body struct {
	Type   string          `json:"type"`
	Target json.RawMessage `json:"target,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// Submission is a command as the API hands it to the queue.
type Submission struct {
	Authority     string // the submitting user's ID
	RequestID     string // chosen by the caller, once per logical write
	PartitionKey  string // the case ID, or the filing ID before a case exists
	CorrelationID string
	TraceParent   string // W3C trace context, from tracing.Parent
	Body          Body
}

// Command is an accepted command.
type Command struct {
	ID            uuid.UUID
	Authority     string
	RequestID     string
	ContentSHA256 []byte
	Type          string
	PartitionKey  string
	Partition     int
	Seq           int64
	Body          Body
	CorrelationID string
	TraceParent   string
	AcceptedAt    time.Time
	Attempts      int
}

// Status is a command's processing state.
type Status struct {
	CommandID uuid.UUID
	State     string // pending, committed, rejected, or dead
	Reason    string
	Result    json.RawMessage
	CommitLSN string
	Attempts  int
	LastError string
}

var (
	// ErrConflict: the request ID was used before with different content.
	ErrConflict = errors.New("queue: this request ID was already used for a different command")
	ErrInvalid  = errors.New("queue: the command is not well formed")
	reType      = regexp.MustCompile(`^[a-z][A-Za-z]*(\.[a-z][A-Za-z]*)+$`)
)

// Canonical is the body's canonical JSON, whose digest decides whether a
// retry is the same command.
func (b Body) Canonical() ([]byte, error) {
	var v any
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v) // maps marshal with sorted keys
}

// Enqueue appends a command and returns it once the insert has committed;
// only then may the API acknowledge it. An identical retry returns the
// original command; reuse of the request ID with other content returns
// ErrConflict and leaves the original as it was.
func Enqueue(ctx context.Context, q *store.Queue, s Submission) (Command, error) {
	if s.Authority == "" || s.RequestID == "" || len(s.RequestID) > 64 || s.PartitionKey == "" || !reType.MatchString(s.Body.Type) {
		return Command{}, ErrInvalid
	}
	canon, err := s.Body.Canonical()
	if err != nil {
		return Command{}, ErrInvalid
	}
	sum := sha256.Sum256(canon)
	c := Command{ID: uuid.New(), Authority: s.Authority, RequestID: s.RequestID, ContentSHA256: sum[:], Type: s.Body.Type,
		PartitionKey: s.PartitionKey, Partition: Partition(s.PartitionKey), Body: s.Body, CorrelationID: s.CorrelationID, TraceParent: s.TraceParent}
	for range 3 {
		if existing, err := lookup(ctx, q, s.Authority, s.RequestID); err == nil {
			if !bytes.Equal(existing.ContentSHA256, c.ContentSHA256) {
				return existing, ErrConflict
			}
			return existing, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Command{}, err
		}
		err := pgx.BeginFunc(ctx, q.Pool, func(tx pgx.Tx) error {
			// The partition row orders acceptance: concurrent enqueues to one
			// partition take numbers one after another.
			if err := tx.QueryRow(ctx, `UPDATE command_partition SET next_seq = next_seq + 1 WHERE partition = $1 RETURNING next_seq - 1`, c.Partition).Scan(&c.Seq); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO command (command_id, authority, request_id, content_sha256, command_type, partition_key, partition, seq, body, correlation_id, traceparent)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''), NULLIF($11, '')) RETURNING accepted_at`,
				c.ID, c.Authority, c.RequestID, c.ContentSHA256, c.Type, c.PartitionKey, c.Partition, c.Seq, canon, c.CorrelationID, c.TraceParent).Scan(&c.AcceptedAt); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO command_status (command_id) VALUES ($1)`, c.ID)
			return err
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // a concurrent retry won; read it back
			continue
		}
		return c, err
	}
	return Command{}, errors.New("queue: could not enqueue the command")
}

func lookup(ctx context.Context, q *store.Queue, authority, requestID string) (Command, error) {
	return scanCommand(q.Pool.QueryRow(ctx, selectCommand+` WHERE c.authority = $1 AND c.request_id = $2`, authority, requestID))
}

const commandColumns = `c.command_id, c.authority, c.request_id, c.content_sha256, c.command_type, c.partition_key, c.partition, c.seq,
	c.body, COALESCE(c.correlation_id, ''), COALESCE(c.traceparent, ''), c.accepted_at, s.attempts`

const selectCommand = `SELECT ` + commandColumns + ` FROM command c JOIN command_status s USING (command_id)`

func scanCommand(row pgx.Row) (Command, error) {
	var c Command
	var body []byte
	err := row.Scan(&c.ID, &c.Authority, &c.RequestID, &c.ContentSHA256, &c.Type, &c.PartitionKey, &c.Partition, &c.Seq, &body, &c.CorrelationID, &c.TraceParent, &c.AcceptedAt, &c.Attempts)
	if err == nil {
		err = json.Unmarshal(body, &c.Body)
	}
	return c, err
}

// GetStatus returns a command's processing state, for the API to answer a
// retry or a client that reconnects.
func GetStatus(ctx context.Context, q *store.Queue, id uuid.UUID) (Status, error) {
	var s Status
	var reason, lsn, lastErr *string
	err := q.Pool.QueryRow(ctx, `SELECT command_id, state, reason, result, commit_lsn::text, attempts, last_error FROM command_status WHERE command_id = $1`, id).
		Scan(&s.CommandID, &s.State, &reason, &s.Result, &lsn, &s.Attempts, &lastErr)
	s.Reason, s.CommitLSN, s.LastError = deref(reason), deref(lsn), deref(lastErr)
	return s, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Lease is a processor's hold on one partition: a session-level advisory
// lock on a connection of its own, and the generation it raised on taking
// the partition over. The connection comes from the queue's pool, so taking
// a partition costs no sign-in (ADR 0066).
type Lease struct {
	Partition  int
	Generation int64
	space      int32
	conn       *pgxpool.Conn
}

// advisory lock keys live in a namespace of their own.
const lockSpace = 0x4e41 // "NA"

func spaceOf(q *store.Queue) int32 {
	if q.LockSpace != 0 {
		return q.LockSpace
	}
	return lockSpace
}

// TryLease takes a partition if no other processor holds it, and raises its
// owner generation. The caller must raise the primary's fence to the same
// generation before it commits anything for the partition.
func TryLease(ctx context.Context, q *store.Queue, partition int) (*Lease, error) {
	conn, err := q.Pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1, $2)`, spaceOf(q), partition).Scan(&ok); err != nil {
		discard(conn) // it may hold the lock
		return nil, err
	}
	if !ok {
		conn.Release()
		return nil, nil
	}
	l := &Lease{Partition: partition, space: spaceOf(q), conn: conn}
	if err := conn.QueryRow(ctx, `UPDATE command_partition SET owner_generation = owner_generation + 1 WHERE partition = $1 RETURNING owner_generation`, partition).Scan(&l.Generation); err != nil {
		l.Release(ctx)
		return nil, err
	}
	return l, nil
}

// Held reports whether the lease's session is still alive; a processor
// checks before each command and stops if it is not.
func (l *Lease) Held(ctx context.Context) bool {
	return l.conn != nil && !l.conn.Conn().IsClosed() && l.conn.Ping(ctx) == nil
}

// Release gives the partition up. A connection that did not confirm the
// unlock is closed, never returned to the pool still holding the lock.
func (l *Lease) Release(ctx context.Context) {
	if l.conn == nil {
		return
	}
	var unlocked bool
	if err := l.conn.QueryRow(ctx, `SELECT pg_advisory_unlock($1, $2)`, l.space, l.Partition).Scan(&unlocked); err != nil || !unlocked {
		discard(l.conn)
	} else {
		l.conn.Release()
	}
	l.conn = nil
}

// discard closes a pooled connection, which ends its session and its locks.
func discard(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Hijack().Close(ctx)
}

// ErrNotDue: the partition's next command waits for a retry time. Later
// commands of the partition wait behind it, to keep per-case order.
var ErrNotDue = errors.New("queue: the next command is not due yet")

// Next claims the lowest pending command of the leased partition. It
// returns pgx.ErrNoRows when the partition has nothing pending.
func Next(ctx context.Context, l *Lease, worker string) (Command, error) {
	var c Command
	if l.conn == nil {
		return c, errors.New("queue: lease released")
	}
	// A stale worker must not install an older claim after a takeover.
	err := pgx.BeginFunc(ctx, l.conn, func(tx pgx.Tx) error {
		var due bool
		row := tx.QueryRow(ctx, `SELECT `+commandColumns+`, s.next_attempt_at <= now() FROM command c JOIN command_status s USING (command_id)
			WHERE c.command_id = (
				-- Choose the head before locking. During takeover the old
				-- claim transaction can outlive its advisory-lock session.
				SELECT p.command_id FROM command p JOIN command_status ps USING (command_id)
				WHERE p.partition = $1 AND ps.state = 'pending' ORDER BY p.seq LIMIT 1
			) AND s.state = 'pending' FOR UPDATE OF s SKIP LOCKED`, l.Partition)
		var err error
		c, err = scanCommandDue(row, &due)
		if err != nil {
			return err
		}
		if !due {
			return ErrNotDue
		}
		_, err = tx.Exec(ctx, `UPDATE command_status SET attempts = attempts + 1, claimed_by = $2, claimed_at = now(), generation = $3 WHERE command_id = $1`, c.ID, worker, l.Generation)
		c.Attempts++
		return err
	})
	return c, err
}

func scanCommandDue(row pgx.Row, due *bool) (Command, error) {
	var c Command
	var body []byte
	err := row.Scan(&c.ID, &c.Authority, &c.RequestID, &c.ContentSHA256, &c.Type, &c.PartitionKey, &c.Partition, &c.Seq, &body, &c.CorrelationID, &c.TraceParent, &c.AcceptedAt, &c.Attempts, due)
	if err == nil {
		err = json.Unmarshal(body, &c.Body)
	}
	return c, err
}

// Outcome is what the processor decided.
type Outcome struct {
	State     string // committed or rejected
	Reason    string
	Result    json.RawMessage
	CommitLSN string
}

// Finish records a command's outcome, only under the claim that produced
// it: a stale worker whose partition was taken over changes nothing.
// Recording the same outcome again, as after a redelivery, is harmless.
func Finish(ctx context.Context, q *store.Queue, c Command, generation int64, o Outcome) error {
	if o.State != "committed" && o.State != "rejected" {
		return fmt.Errorf("queue: outcome %q", o.State)
	}
	_, err := q.Pool.Exec(ctx, `UPDATE command_status SET state = $2, reason = NULLIF($3, ''), result = $4, commit_lsn = NULLIF($5, '')::pg_lsn,
		finished_at = COALESCE(finished_at, now()), last_error = NULL WHERE command_id = $1 AND state = 'pending' AND generation = $6`,
		c.ID, o.State, o.Reason, nullJSON(o.Result), o.CommitLSN, generation)
	return err
}

func nullJSON(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return []byte(b)
}

// Retry policy: attempts before a command is dead, and the backoff between.
type Retry struct {
	MaxAttempts int
	Backoff     func(attempt int) time.Duration
}

// DefaultRetry tries five times, waiting 1, 2, 4, 8 seconds.
var DefaultRetry = Retry{MaxAttempts: 5, Backoff: func(n int) time.Duration { return time.Second << min(n-1, 10) }}

// ErrorText is an error's message as the database can store it: valid UTF-8
// without null bytes, and at most 2,000 characters. A message it refused
// would lose the attempt, and the work would be tried without end.
func ErrorText(err error) string {
	s := strings.ReplaceAll(strings.ToValidUTF8(err.Error(), "\uFFFD"), "\x00", "\uFFFD")
	if r := []rune(s); len(r) > 2000 {
		s = string(r[:2000])
	}
	return s
}

// Fail records a failed attempt. After the last attempt the command is
// dead: reconciliation work, never discarded (ADR 0003). It reports whether
// the command died.
func Fail(ctx context.Context, q *store.Queue, c Command, generation int64, cause error, r Retry) (bool, error) {
	msg := ErrorText(cause)
	if c.Attempts >= r.MaxAttempts {
		_, err := q.Pool.Exec(ctx, `UPDATE command_status SET state = 'dead', last_error = $2, finished_at = now() WHERE command_id = $1 AND state = 'pending' AND generation = $3`, c.ID, msg, generation)
		return true, err
	}
	_, err := q.Pool.Exec(ctx, `UPDATE command_status SET last_error = $2, next_attempt_at = now() + $3::interval WHERE command_id = $1 AND state = 'pending' AND generation = $4`,
		c.ID, msg, fmt.Sprintf("%d milliseconds", r.Backoff(c.Attempts).Milliseconds()), generation)
	return false, err
}

// Purge deletes committed and rejected commands finished before the
// retention window. Pending and dead commands stay.
func Purge(ctx context.Context, q *store.Queue, retention time.Duration) (int64, error) {
	tag, err := q.Pool.Exec(ctx, `DELETE FROM command c USING command_status s WHERE s.command_id = c.command_id
		AND s.state IN ('committed', 'rejected') AND s.finished_at < now() - $1::interval`, fmt.Sprintf("%d seconds", int64(retention.Seconds())))
	return tag.RowsAffected(), err
}

// Ready lists partitions with a command due, oldest first.
func Ready(ctx context.Context, q *store.Queue) ([]int, error) {
	rows, err := q.Pool.Query(ctx, `SELECT c.partition FROM command c JOIN command_status s USING (command_id)
		WHERE s.state = 'pending' AND s.next_attempt_at <= now() GROUP BY c.partition ORDER BY min(c.accepted_at)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

// Metrics are the queue's operational measures (operations.md).
type Metrics struct {
	OldestPendingAge map[int]time.Duration // per partition
	Dead             int
	UndeliveredAge   time.Duration
}

// Measure reads the metrics.
func Measure(ctx context.Context, q *store.Queue) (Metrics, error) {
	m := Metrics{OldestPendingAge: map[int]time.Duration{}}
	rows, err := q.Pool.Query(ctx, `SELECT c.partition, EXTRACT(EPOCH FROM now() - min(c.accepted_at)) FROM command c JOIN command_status s USING (command_id)
		WHERE s.state = 'pending' GROUP BY c.partition`)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		var p int
		var secs float64
		if err := rows.Scan(&p, &secs); err != nil {
			return m, err
		}
		m.OldestPendingAge[p] = time.Duration(secs * float64(time.Second))
	}
	if err := rows.Err(); err != nil {
		return m, err
	}
	var secs float64
	err = q.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM command_status WHERE state = 'dead'),
		COALESCE((SELECT EXTRACT(EPOCH FROM now() - min(created_at)) FROM delivery WHERE state = 'pending'), 0)`).Scan(&m.Dead, &secs)
	m.UndeliveredAge = time.Duration(secs * float64(time.Second))
	return m, err
}
