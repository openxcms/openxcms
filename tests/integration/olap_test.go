package integration

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/api"
	"openxcms/internal/olap"
	"openxcms/internal/reports"
)

// A private database and loopback port per test. No installed service,
// persistent credentials or access to an existing warehouse.
func testClickHouse(t *testing.T) (*olap.Loader, *olap.Reader) {
	t.Helper()
	bin := os.Getenv("OPENXCMS_TEST_CLICKHOUSE_BIN")
	if bin == "" {
		t.Skip("set OPENXCMS_TEST_CLICKHOUSE_BIN to the absolute path of the ClickHouse binary")
	}
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	writerSecret, readerSecret := uuid.NewString(), uuid.NewString()
	// The server counts its own memory against its limit. By default it counts
	// its whole control group, which holds these tests and their browsers too.
	cfg := fmt.Sprintf(`<clickhouse>
 <logger><level>error</level><console>1</console></logger>
 <path>./data/</path><tmp_path>./tmp/</tmp_path>
 <listen_host>127.0.0.1</listen_host><http_port>%d</http_port>
 <max_server_memory_usage>780000000</max_server_memory_usage>
 <memory_worker_use_cgroup>0</memory_worker_use_cgroup>
 <background_schedule_pool_size>8</background_schedule_pool_size>
 <profiles>
 <default><max_threads>2</max_threads><max_memory_usage>250000000</max_memory_usage><log_queries>0</log_queries></default>
 <reader><readonly>1</readonly></reader>
 </profiles>
 <users>
 <default><password>%s</password><networks><ip>127.0.0.1</ip></networks><profile>default</profile><quota>default</quota>
 <grants><query>GRANT SELECT, INSERT, CREATE TABLE, DROP TABLE ON default.*</query></grants></default>
 <report><password>%s</password><networks><ip>127.0.0.1</ip></networks><profile>reader</profile><quota>default</quota>
 <grants><query>GRANT SELECT ON default.case_flow_v1</query></grants></report>
 </users>
 <quotas><default></default></quotas>
 </clickhouse>`, port, writerSecret, readerSecret)
	if err := os.WriteFile(filepath.Join(dir, "server.xml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "server", "--config-file=server.xml")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CLICKHOUSE_WATCHDOG_ENABLE=0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		if cmd.Process.Signal(syscall.SIGTERM) == nil {
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				cmd.Process.Kill()
				<-done
			}
		}
	})
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := http.Client{Timeout: time.Second}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("test ClickHouse exited: %v", err)
		default:
		}
		res, err := client.Get(url + "/ping")
		if err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("test ClickHouse did not start")
		}
	}
	loader, err := olap.NewLoader(olap.Config{URL: url + "/default", User: "default", Password: writerSecret, Dev: true})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := olap.NewReader(olap.Config{URL: url + "/default", User: "report", Password: readerSecret, Dev: true})
	if err != nil {
		t.Fatal(err)
	}
	return loader, reader
}

func TestClickHouseReporting(t *testing.T) {
	wp := newWritePath(t)
	loader, reader := testClickHouse(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-02 09:00") }
	asOf := pacific("2027-03-16 12:00")
	wp.apiNow = func() time.Time { return pacific("2027-03-16 12:00") }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	srv := api.New(api.Config{Now: func() time.Time { return asOf }, Queue: wp.queue, Replica: wp.replica, Reporting: wp.replica, OLAP: reader, Auth: api.DevSessions{Replica: wp.replica}})
	read := func(user, id, token, engine string) reports.Result {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/reports/"+id, nil)
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		if token != "" {
			req.Header.Set("X-Consistency-Token", token)
		}
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, req)
		var out reports.Result
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &out) != nil || out.Engine != engine || out.ReplayLSN == "" {
			t.Fatalf("%s expected %s, got HTTP %d engine %q", id, engine, res.Code, out.Engine)
		}
		return out
	}
	hearings := 0
	refresh := func(count int) {
		t.Helper()
		s, err := loader.Refresh(wp.ctx, wp.replica)
		if err != nil || s.Rows != count || s.Hearings != hearings || s.ReplayLSN == "" {
			t.Fatalf("refresh %+v: %v", s, err)
		}
	}
	// A missing table or a snapshot that predates the filing uses PostgreSQL.
	read(rosaU, "caseFlow", "", "postgresql")
	refresh(0)
	id, _ := accessCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")
	if read(rosaU, "caseFlow", "", "postgresql").Total != 1 {
		t.Fatal("lost new case")
	}
	refresh(1)
	refresh(1)
	flow, err := reader.Flow(wp.ctx, map[string]int{id: 1}, wp.apiNow(), wp.apiNow().Location())
	if err != nil || len(flow) != 1 {
		t.Fatalf("ClickHouse query: %v (%d practices)", err, len(flow))
	}
	compare := func(report string) reports.Result {
		t.Helper()
		ch := read(rosaU, report, "", "clickhouse")
		pg := read(rosaU, report, "0/1", "postgresql")
		if !reflect.DeepEqual(ch.Stats, pg.Stats) || !reflect.DeepEqual(ch.Rows, pg.Rows) || !reflect.DeepEqual(ch.Series, pg.Series) {
			t.Fatalf("different %s reports", report)
		}
		return ch
	}
	for _, report := range []string{"caseFlow", "clearance", "filingCohorts"} {
		if compare(report).Stats["filed"] != float64(1) {
			t.Fatal("missing filing")
		}
	}
	for _, report := range []string{"hearingDemand", "hearingOutcomes"} {
		if compare(report).Total != 0 {
			t.Fatal("no hearings expected")
		}
	}
	hearing := func(kind string) {
		mustCommit(t, wp, clerk, map[string]any{"type": kind, "requestId": "olap-" + kind, "target": map[string]string{"list": id}})
	}
	hearing("hearing.set")
	if read(rosaU, "hearingDemand", "", "postgresql").Stats["scheduled"] != float64(1) {
		t.Fatal("stale warehouse hid hearing")
	}
	hearings = 1
	refresh(1)
	if compare("hearingDemand").Stats["scheduled"] != float64(1) {
		t.Fatal("missing hearing")
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "hearing.continue", "requestId": "olap-continue", "target": map[string]string{"list": id},
		"input": map[string]any{"date": "2027-04-12", "reason": "Fictional schedule change"}})
	hearings = 2
	refresh(1)
	if compare("hearingDemand").Stats["scheduled"] != float64(1) {
		t.Fatal("continued setting counted alongside its replacement")
	}
	hearing("hearing.vacate")
	if read(rosaU, "hearingDemand", "", "postgresql").Total != 0 {
		t.Fatal("stale setting")
	}
	refresh(1)
	asOf = pacific("2027-05-01 12:00")
	if stats := compare("hearingOutcomes").Stats; stats["vacated"] != float64(1) || stats["continued"] != float64(1) {
		t.Fatal("missing outcome")
	}
	event := func(name string, revision int, input map[string]any) {
		t.Helper()
		mustCommit(t, wp, clerk, map[string]any{"type": "case.event", "requestId": "flow-" + name,
			"target": map[string]string{"caseId": id},
			"input":  map[string]any{"event": name, "expectedRevision": revision, "input": input}})
	}
	event("enter_appointment_order", 4, map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-03-01"},
		"appointees": []any{"appointee"}, "powers": []any{"manage_bank_accounts"}})
	event("discharge", 5, map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-03-02", "document": wp.document(t, "flow-discharge")}})
	if read(rosaU, "clearance", "", "postgresql").Stats["disposed"] != float64(1) {
		t.Fatal("stale release hid disposition")
	}
	refresh(1)
	if compare("filingCohorts").Stats["pending"] != float64(0) {
		t.Fatal("closed case counted as pending")
	}
	if read(rosaU, "clearance", "", "clickhouse").Stats["rate"] != float64(1) {
		t.Fatal("disposition missing from clearance")
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "olap-seal", "target": map[string]string{"list": id}, "input": map[string]string{"authority": "Fictional order"}})
	if read(rosaU, "caseFlow", "", "postgresql").Total != 1 {
		t.Fatal("lost authorized case on revision mismatch")
	}
	for _, report := range []string{"filingCohorts", "hearingOutcomes", "hearingDemand"} {
		if read(danielU, report, "", "clickhouse").Total != 0 {
			t.Fatal("sealed case disclosed", report)
		}
	}
	if read(danielU, "caseFlow", "", "clickhouse").Total != 0 {
		t.Fatal("old snapshot revealed sealed case")
	}
	refresh(1)
	if read(danielU, "clearance", "", "clickhouse").Stats["filed"] != float64(0) {
		t.Fatal("sealed case in totals")
	}
	if row := read(rosaU, "caseFlow", "", "clickhouse").Rows[0]; strings.Contains(fmt.Sprint(row), id) {
		t.Fatal("aggregate contains case ID")
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "case.expunge", "requestId": "olap-expunge",
		"target": map[string]string{"list": id}, "input": map[string]string{"authority": "Fictional order"}})
	if read(rosaU, "caseFlow", "", "clickhouse").Total != 0 {
		t.Fatal("expunged case in old snapshot")
	}
	if read(rosaU, "hearingOutcomes", "", "clickhouse").Total != 0 {
		t.Fatal("expunged hearing disclosed")
	}
	hearings = 0
	refresh(0)
}
