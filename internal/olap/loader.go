package olap

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/store"
)

//go:embed schema.sql
var schema string

// DisposedSQL is shared with the PostgreSQL report path. Later activity in
// the same terminal state does not move the date of disposition.
const DisposedSQL = `CASE WHEN EXISTS (SELECT 1 FROM jsonb_array_elements(t.definition->'states') st
			WHERE st->>'code' = c.state AND COALESCE((st->>'terminal')::boolean, false))
		THEN (SELECT e.occurred_at FROM case_event e WHERE e.case_id = c.case_id AND e.to_state = c.state AND e.from_state IS DISTINCT FROM e.to_state ORDER BY e.revision DESC LIMIT 1) END`

const sourceSQL = `SELECT c.case_id::text,c.revision,t.practice_area,COALESCE(f.received_at,c.opened_at),` + DisposedSQL + `,
    hs.starts, hs.statuses
    FROM court_case c JOIN case_type_version t USING(case_type_version_id)
    LEFT JOIN filing f ON f.filing_id=c.filing_id
    CROSS JOIN LATERAL (
        SELECT array_agg(cs.starts_at ORDER BY h.hearing_id) AS starts,
               array_agg(COALESCE(o.outcome,'scheduled') ORDER BY h.hearing_id) AS statuses
        FROM hearing h JOIN calendar_session cs USING (session_id)
        LEFT JOIN hearing_outcome o USING (hearing_id)
        WHERE h.case_id=c.case_id
    ) hs
    WHERE NOT EXISTS (SELECT 1 FROM disclosure_restriction dr WHERE dr.case_id=c.case_id
        AND dr.target='case' AND dr.kind='expunge' AND dr.ended_event_id IS NULL)`

type fact struct {
	ID            string   `json:"case_id"`
	Revision      int      `json:"revision"`
	Practice      string   `json:"practice"`
	Filed         int64    `json:"filed_us"`
	Disposed      *int64   `json:"disposed_us"`
	HearingUS     []int64  `json:"hearing_us"`
	HearingStatus []string `json:"hearing_status"`
}

type Snapshot struct {
	Rows, Hearings int
	ReplayLSN      string
}

// Refresh publishes one complete replica snapshot, including removals.
// A failed batch is never retried into the same staging table.
func (l *Loader) Refresh(ctx context.Context, replica *store.Replica) (snapshot Snapshot, err error) {
	tx, err := replica.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return snapshot, errors.New("cannot start reporting snapshot")
	}
	defer tx.Rollback(ctx)
	var standby bool
	if err = tx.QueryRow(ctx, "SELECT pg_is_in_recovery(),COALESCE(pg_last_wal_replay_lsn()::text,'')").Scan(&standby, &snapshot.ReplayLSN); err != nil || !standby {
		return snapshot, errors.New("OLAP source must be a streaming reporting replica")
	}
	c := l.c
	if err = c.exec(ctx, schema, nil); err != nil {
		return snapshot, fmt.Errorf("create projection: %w", err)
	}
	stage := "case_flow_load_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	// Build from the current schema, even when upgrading an older live table.
	// Readers see all new columns together at the atomic exchange.
	ddl := strings.Replace(schema, "IF NOT EXISTS case_flow_v1", stage, 1)
	if ddl == schema {
		return snapshot, errors.New("invalid warehouse staging schema")
	}
	if err = c.exec(ctx, ddl, nil); err != nil {
		return snapshot, fmt.Errorf("create staging: %w", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if dropErr := c.exec(cleanup, "DROP TABLE IF EXISTS "+stage, nil); dropErr != nil {
			err = errors.Join(err, fmt.Errorf("cleanup %s: %w", stage, dropErr))
		}
	}()
	rows, err := tx.Query(ctx, sourceSQL)
	if err != nil {
		return snapshot, errors.New("cannot read reporting facts")
	}
	defer rows.Close()
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	flush := func() error {
		if data.Len() == 0 {
			return nil
		}
		err := c.exec(ctx, "INSERT INTO "+stage+" FORMAT JSONEachRow", data.Bytes())
		data.Reset()
		return err
	}
	for rows.Next() {
		var f fact
		var filed time.Time
		var disposed *time.Time
		var starts []time.Time
		if err = rows.Scan(&f.ID, &f.Revision, &f.Practice, &filed, &disposed, &starts, &f.HearingStatus); err != nil || len(starts) != len(f.HearingStatus) {
			return snapshot, errors.New("invalid reporting fact")
		}
		f.HearingUS = make([]int64, len(starts))
		if f.HearingStatus == nil {
			f.HearingStatus = []string{}
		}
		for i, start := range starts {
			f.HearingUS[i] = start.UnixMicro()
		}
		snapshot.Hearings += len(starts)
		f.Filed = filed.UnixMicro()
		if disposed != nil {
			us := disposed.UnixMicro()
			f.Disposed = &us
		}
		if err = enc.Encode(f); err != nil {
			return snapshot, errors.New("cannot encode reporting fact")
		}
		snapshot.Rows++
		// Bound batches for cases with long hearing histories.
		if snapshot.Rows%10000 == 0 || data.Len() >= 4<<20 {
			if err = flush(); err != nil {
				return snapshot, fmt.Errorf("load batch: %w", err)
			}
		}
	}
	if rows.Err() != nil || tx.Commit(ctx) != nil {
		return snapshot, errors.New("reporting snapshot interrupted")
	}
	if err = flush(); err != nil {
		return snapshot, fmt.Errorf("load final batch: %w", err)
	}
	got, err := c.post(ctx, "SELECT count(),uniqExact(case_id),sum(length(hearing_us)) FROM "+stage+" FORMAT TabSeparated", nil, "text/plain")
	if err != nil {
		return snapshot, fmt.Errorf("verify snapshot: %w", err)
	}
	if string(got) != fmt.Sprintf("%d\t%d\t%d\n", snapshot.Rows, snapshot.Rows, snapshot.Hearings) {
		return snapshot, errors.New("ClickHouse case count, uniqueness or hearing count mismatch")
	}
	if err = c.exec(ctx, "EXCHANGE TABLES case_flow_v1 AND "+stage, nil); err != nil {
		return snapshot, fmt.Errorf("publish snapshot: %w", err)
	}
	return snapshot, nil
}
