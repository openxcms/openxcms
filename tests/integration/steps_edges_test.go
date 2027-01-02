package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/api"
	"openxcms/internal/migrate"
	"openxcms/internal/objstore"
	"openxcms/internal/office"
)

// Moving an office to its own database, and deleting what was left behind,
// can stop at any query. The office is then still whole where it was, and
// moves the next time.
func TestMovingAnOfficeSurvivesAnyFailedQuery(t *testing.T) {
	e := newOfficeEnv(t)
	firm, as := e.office("Mudanza ñ", marcusO, "attorney", priya)
	boss := as(marcusO)
	m := boss.matter("Pueblo v. 王")
	doc := boss.add("document", id(m), vals{"title": "Carta ñ", "kind": "correspondence"})
	if code, out := boss.upload(id(doc), "carta.txt", "Querida Zoë: 王"); code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	to, own := officeDB(t, e.wp.ctx, "mudanza"), objstore.Dir{Root: t.TempDir()}
	key := uuid.MustParse(firm)
	eachFailure(t, "move an office", func(ctx context.Context) error {
		_, err := office.Move(ctx, e.db, to, e.kept(firm), own, key)
		if err != nil && ctx.Err() == nil {
			if again := office.Delete(e.wp.ctx, e.db, key); again == nil {
				t.Fatal("the only copy of an office was deleted")
			}
		}
		return err
	})
	eachFailure(t, "delete the old copy", func(ctx context.Context) error { return office.Delete(ctx, e.db, key) })
	eachFailure(t, "make an office", func(ctx context.Context) error {
		_, err := office.Create(ctx, e.db, "Otra ñ "+uuid.NewString(), office.Law, uuid.MustParse(priya), "Priya")
		return err
	})

	// A file that cannot be read or kept stops a move before anything closes.
	second, as := e.office("Sin papeles", marcusO)
	boss = as(marcusO)
	doc = boss.add("document", id(boss.matter("王 v. Ñ")), vals{"title": "Carta", "kind": "correspondence"})
	if code, _ := boss.upload(id(doc), "carta.txt", "Otra carta"); code != 200 {
		t.Fatalf("upload: %d", code)
	}
	blocked := filepath.Join(t.TempDir(), "archivo")
	if err := os.WriteFile(blocked, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	for what, dirs := range map[string][2]objstore.Store{"no files to send": {objstore.Dir{Root: t.TempDir()}, own}, "nowhere to put them": {e.kept(second), objstore.Dir{Root: blocked}}} {
		if _, err := office.Move(e.wp.ctx, e.db, to, dirs[0], dirs[1], uuid.MustParse(second)); err == nil {
			t.Errorf("%s: the office moved", what)
		}
	}
	if code, _ := boss.call("GET", "/matters/"+id(boss.matter("Sigue aquí")), nil); code != 200 {
		t.Errorf("the office is closed after a move that failed: %d", code)
	}
}

// A migration that stops at any query is run again from where it stopped.
func TestMigrationsSurviveAnyFailedQuery(t *testing.T) {
	wp := newWritePath(t)
	eachFailure(t, "migrate", func(ctx context.Context) error {
		conn, err := wp.queue.Pool.Acquire(wp.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		_, err = migrate.Apply(ctx, conn.Conn(), fstest.MapFS{"primary/0001_ñ.sql": {Data: []byte(`CREATE TABLE "ñandú" (id int)`)}}, "primary")
		return err
	})
}

// A command sent right after another waits for what the first one wrote, is
// traced under the name its sender gave it, and is refused when it names a
// record that is not there.
func TestCommandHeadersAndTargets(t *testing.T) {
	wp := newWritePath(t)
	if wp.annot == nil {
		t.Skip("set OPENXCMS_TEST_ANNOTATION_URL (scripts/dev-db.sh env)")
	}
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, filingID := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	send := func(typ, list string, input any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(m{"type": typ, "requestId": uuid.NewString(), "target": map[string]string{"list": list}, "input": input})
		req, _ := http.NewRequest("POST", base+"/api/v1/commands", bytes.NewReader(b))
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: rosaU})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Consistency-Token", "0/1")
		req.Header.Set("X-Correlation-ID", "rastro-1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct{ CommandID string }
		_ = json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode != 202 {
			return m{"outcome": "rejected", "status": res.StatusCode}
		}
		return clerk.outcome(out.CommandID)
	}
	if ev := send("docket.addEntry", caseID, m{"text": "Nota ñ"}); ev["outcome"] != "committed" {
		t.Errorf("a docket entry: %v", ev)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE correlation_id = 'rastro-1'`); n == 0 {
		t.Error("the sender's correlation ID was not kept")
	}
	if ev := send("fee.assess", caseID, m{"fee": "GC-FIRST-PAPER", "payerName": "Ñ"}); ev["outcome"] != "committed" {
		t.Errorf("a fee: %v", ev)
	}
	for _, c := range [][3]string{{"task", filingID, ""}, {"task", "filing-ñ", ""}, {"party", nowhere, ""}, {"hearing", nowhere, ""}, {"court_case", nowhere, ""}, {"ñ", caseID, ""}, {"app_user", rosaU, ""}} {
		if ev := send("bookmark.set", c[1], m{"table": c[0], "row": c[1], "on": true}); ev["outcome"] != "rejected" {
			t.Errorf("a bookmark of %v: %v", c, ev)
		}
	}
	for _, typ := range []string{"payment.record", "fee.assess", "ledger.reverse", "order.sign", "hearing.set"} {
		if ev := send(typ, "la causa ñ", m{"amount": "1.00"}); ev["outcome"] != "rejected" {
			t.Errorf("%s on a case that is a word: %v", typ, ev)
		}
	}
	mustCommit(t, wp, clerk, m{"type": "case.seal", "requestId": "s", "target": map[string]string{"list": caseID}, "input": m{"authority": "Orden"}})
	if ev := send("access.breakGlass", caseID, m{"reason": "Necesito revisar el expediente ficticio"}); ev["outcome"] == nil {
		t.Errorf("break-glass from the case's own page: %v", ev)
	}
	// These routes exist only in front of the stand-in.
	stand, _ := url.Parse("http://127.0.0.1:1")
	clerk.base = httptestServer(t, api.Config{Queue: wp.queue, Replica: wp.replica, Staging: shaky{wp.objects}, Auth: api.DevSessions{Replica: wp.replica}, Fallback: stand})
	for _, body := range []string{"", "ñ", `{"userId":`, `[]`, `"` + strings.Repeat("x", 2000) + `"`} {
		if code := clerk.do("POST", "/dev/session", "application/json", []byte(body), nil); code != 400 {
			t.Errorf("a development session for %.10q: %d", body, code)
		}
	}
}
