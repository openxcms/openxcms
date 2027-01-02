package dataarea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"openxcms/internal/configarea"
	"openxcms/internal/store"
)

// SyncSchema copies the replica's public schema, read in one snapshot, to the
// configuration database: every table, column, key and link. It writes only
// when something differs, and reports whether it did. No table contents,
// defaults, comments, connection details or samples are read.
func SyncSchema(ctx context.Context, replica *store.Replica, config *store.Config) (bool, error) {
	src, err := replica.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return false, err
	}
	defer src.Rollback(ctx)
	read := func(tx pgx.Tx, query string) ([][]any, error) {
		rows, err := tx.Query(ctx, query)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]any, error) { return row.Values() })
	}
	columns, err := read(src, `SELECT c.relname::text,a.attname::text,a.attnum::int,
 format_type(a.atttypid,a.atttypmod),NOT a.attnotnull,coalesce(array_position(k.conkey,a.attnum),0)
 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid
 LEFT JOIN pg_catalog.pg_constraint k ON k.conrelid=c.oid AND k.contype='p'
 WHERE c.relnamespace='public'::regnamespace AND c.relkind IN ('r','p') AND a.attnum>0 AND NOT a.attisdropped`)
	if err != nil {
		return false, err
	}
	if len(columns) == 0 {
		return false, errors.New("empty editor schema")
	}
	links, err := read(src, `SELECT c.relname::text,k.conname::text,p.i,a.attname::text,t.relname::text,b.attname::text,false
 FROM pg_catalog.pg_constraint k JOIN pg_catalog.pg_class c ON c.oid=k.conrelid
 JOIN pg_catalog.pg_class t ON t.oid=k.confrelid
 CROSS JOIN LATERAL generate_subscripts(k.conkey,1) p(i)
 JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.conkey[p.i]
 JOIN pg_catalog.pg_attribute b ON b.attrelid=t.oid AND b.attnum=k.confkey[p.i]
 WHERE k.contype='f' AND c.relnamespace='public'::regnamespace AND t.relnamespace=c.relnamespace`)
	if err != nil {
		return false, err
	}
	known := map[[2]any]bool{}
	for _, c := range columns {
		known[[2]any{c[0], c[1]}] = true
	}
	for _, r := range references {
		var pairs [][]any
		for i, column := range r.columns {
			if known[[2]any{r.table, column}] && known[[2]any{r.target, r.targetColumns[i]}] {
				pairs = append(pairs, []any{r.table, r.name, int32(i + 1), column, r.target, r.targetColumns[i], true})
			}
		}
		if len(pairs) == len(r.columns) { // an older schema may lack it
			links = append(links, pairs...)
		}
	}

	dst, err := config.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer dst.Rollback(ctx)
	if _, err = dst.Exec(ctx, "LOCK TABLE editor_link,editor_column IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return false, err
	}
	columnNames := []string{"relation_name", "column_name", "position", "data_type", "nullable", "key_position"}
	linkNames := []string{"relation_name", "constraint_name", "position", "column_name", "target_table", "target_column", "declared"}
	oldColumns, err := read(dst, "SELECT "+strings.Join(columnNames, ",")+" FROM editor_column")
	if err != nil {
		return false, err
	}
	oldLinks, err := read(dst, "SELECT "+strings.Join(linkNames, ",")+" FROM editor_link")
	if err != nil {
		return false, err
	}
	if sameRows(columns, oldColumns) && sameRows(links, oldLinks) {
		return false, nil
	}
	if _, err = dst.Exec(ctx, "DELETE FROM editor_link; DELETE FROM editor_column"); err != nil {
		return false, err
	}
	if _, err = dst.CopyFrom(ctx, pgx.Identifier{"editor_column"}, columnNames, pgx.CopyFromRows(columns)); err != nil {
		return false, err
	}
	if _, err = dst.CopyFrom(ctx, pgx.Identifier{"editor_link"}, linkNames, pgx.CopyFromRows(links)); err != nil {
		return false, err
	}
	return true, dst.Commit(ctx)
}

// FollowSchema repeats SyncSchema until ctx ends, so a migration on the
// primary reaches the editor without a restart of this service.
func FollowSchema(ctx context.Context, replica *store.Replica, config *store.Config, every time.Duration, log *slog.Logger) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			changed, err := SyncSchema(ctx, replica, config)
			if err != nil && ctx.Err() == nil {
				log.Error("sync editor schema", "error", err)
			} else if changed {
				log.Info("editor schema refreshed")
			}
		}
	}
}

func sameRows(a, b [][]any) bool {
	count := map[string]int{}
	for _, row := range a {
		count[fmt.Sprintf("%q", row)]++
	}
	for _, row := range b {
		count[fmt.Sprintf("%q", row)]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

type design struct {
	Service  string `json:"service"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	SQL      string `json:"sql"`
	Revision int    `json:"revision"`
}

func (s *Server) schema(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	var body []byte
	err := s.pool.QueryRow(r.Context(), `SELECT json_build_object(
 'attributes',ARRAY(SELECT json_build_array(object_key,attribute,value) FROM editor_attribute WHERE owner_id=$1),
 'columns',ARRAY(SELECT row_to_json(c) FROM editor_column c ORDER BY relation_name,position),
 'links',ARRAY(SELECT row_to_json(l) FROM editor_link l ORDER BY relation_name,constraint_name,position),
 'backlinks',ARRAY(SELECT row_to_json(b) FROM editor_backlink b ORDER BY relation_name,column_name,source_table,constraint_name,position),
 'designs',ARRAY(SELECT row_to_json(d) FROM (SELECT DISTINCT ON(service,name) service,name,source_name AS source,statement AS sql,revision
 FROM editor_design WHERE owner_id=$1 ORDER BY service,name,revision DESC) d))`, v.UserID).Scan(&body)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Write(body)
}

func (s *Server) saveDesign(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	var d design
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&d) != nil || d.Revision < 0 || utf8.RuneCountInString(d.Name) > 100 || strings.TrimSpace(d.Name) == "" || utf8.RuneCountInString(d.SQL) > maxSQL || !isQuery(d.SQL) {
		w.WriteHeader(400)
		return
	}
	// In a transaction, so that a save whose answer is lost is not kept: sent
	// again, it would otherwise look like someone else's change.
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback(context.WithoutCancel(r.Context()))
	var revision int
	err = tx.QueryRow(r.Context(), `INSERT INTO editor_design(owner_id,service,name,source_name,statement,revision)
 SELECT $1,$2,$3,$4,$5,$6::integer+1 WHERE EXISTS (SELECT FROM editor_column WHERE relation_name=$4)
 AND ($2='' OR EXISTS (SELECT FROM config_item WHERE item_id=$2 AND kind='integration' AND retired_at IS NULL))
 AND $6=coalesce((SELECT max(revision) FROM editor_design WHERE owner_id=$1 AND service=$2 AND name=$3),0)
 ON CONFLICT DO NOTHING RETURNING revision`, v.UserID, d.Service, d.Name, d.Source, d.SQL, d.Revision).Scan(&revision)
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(409)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	json.NewEncoder(w).Encode(revision)
}

func (s *Server) attribute(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	var a struct{ Object, Key, Value string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&a) != nil || a.Object == "" || len(a.Object) > 256 || strings.TrimSpace(a.Key) == "" || len(a.Key) > 80 || len(a.Value) > 2000 {
		w.WriteHeader(400)
		return
	}
	_, err := s.pool.Exec(r.Context(), `INSERT INTO editor_attribute VALUES($1,$2,$3,$4)
 ON CONFLICT(owner_id,object_key,attribute) DO UPDATE SET value=excluded.value`, v.UserID, a.Object, a.Key, a.Value)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Write([]byte("true"))
}
