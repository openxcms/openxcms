package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"openxcms/internal/queue"
)

// readWait accumulates how long reads waited for the replica to reach
// their consistency token.
var readWaitNanos, readWaits atomic.Int64

// Metrics serves the write path's metrics (operations.md, Observability)
// in the Prometheus text format. Serve it on an internal address only.
func (s *Server) Metrics() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		m, err := queue.Measure(ctx, s.cfg.Queue)
		if err != nil {
			http.Error(w, "queue database unavailable", http.StatusServiceUnavailable)
			return
		}
		lag, lagErr := s.cfg.Replica.ReplicaLag(ctx)
		var b strings.Builder
		gauge := func(name, help string) {
			fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		}
		gauge("openxcms_command_oldest_pending_seconds", "Age of the oldest unprocessed command, per partition.")
		parts := make([]int, 0, len(m.OldestPendingAge))
		for p := range m.OldestPendingAge {
			parts = append(parts, p)
		}
		sort.Ints(parts)
		for _, p := range parts {
			fmt.Fprintf(&b, "openxcms_command_oldest_pending_seconds{partition=\"%d\"} %.3f\n", p, m.OldestPendingAge[p].Seconds())
		}
		gauge("openxcms_commands_dead", "Commands that exhausted their attempts, awaiting reconciliation.")
		fmt.Fprintf(&b, "openxcms_commands_dead %d\n", m.Dead)
		gauge("openxcms_delivery_oldest_undelivered_seconds", "Age of the oldest undelivered outgoing message.")
		fmt.Fprintf(&b, "openxcms_delivery_oldest_undelivered_seconds %.3f\n", m.UndeliveredAge.Seconds())
		if lagErr == nil {
			gauge("openxcms_replica_lag_seconds", "Replica replay lag.")
			fmt.Fprintf(&b, "openxcms_replica_lag_seconds %.3f\n", lag.Seconds())
		}
		gauge("openxcms_command_outcomes", "Finished commands still in the queue database, by type and outcome.")
		rows, err := s.cfg.Queue.Pool.Query(ctx, `SELECT c.command_type, s.state, count(*) FROM command c JOIN command_status s USING (command_id)
			WHERE s.state <> 'pending' GROUP BY 1, 2 ORDER BY 1, 2`)
		if err == nil {
			for rows.Next() {
				var typ, state string
				var n int64
				if rows.Scan(&typ, &state, &n) == nil {
					fmt.Fprintf(&b, "openxcms_command_outcomes{type=%q,outcome=%q} %d\n", typ, state, n)
				}
			}
			rows.Close()
		}
		fmt.Fprintf(&b, "# HELP openxcms_conflicts_total Submissions that reused a request ID with other content.\n# TYPE openxcms_conflicts_total counter\nopenxcms_conflicts_total %d\n", conflicts.Load())
		fmt.Fprintf(&b, "# HELP openxcms_audited_reads_total Reads of restricted material released after their audit command was queued.\n# TYPE openxcms_audited_reads_total counter\nopenxcms_audited_reads_total %d\n", auditedReads.Load())
		fmt.Fprintf(&b, "# HELP openxcms_audited_read_failures_total Reads of restricted material refused because their audit could not be queued.\n# TYPE openxcms_audited_read_failures_total counter\nopenxcms_audited_read_failures_total %d\n", auditFailures.Load())
		fmt.Fprintf(&b, "# HELP openxcms_read_wait_seconds Time reads waited for the replica to reach their consistency token.\n# TYPE openxcms_read_wait_seconds summary\n")
		fmt.Fprintf(&b, "openxcms_read_wait_seconds_sum %.6f\nopenxcms_read_wait_seconds_count %d\n", time.Duration(readWaitNanos.Load()).Seconds(), readWaits.Load())
		b.WriteString("# HELP openxcms_olap_queries_total ClickHouse queries by outcome. Incomplete and failed queries use the replica.\n# TYPE openxcms_olap_queries_total counter\n")
		fmt.Fprintf(&b, "openxcms_olap_queries_total{outcome=\"success\"} %d\nopenxcms_olap_queries_total{outcome=\"incomplete\"} %d\nopenxcms_olap_queries_total{outcome=\"error\"} %d\n", olapReads.Load(), olapStale.Load(), olapErrors.Load())
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = w.Write([]byte(b.String()))
	})
}

var conflicts, auditedReads, auditFailures atomic.Int64
var olapReads, olapStale, olapErrors atomic.Int64
