package integration

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/delivery"
	"openxcms/internal/history"
	"openxcms/internal/office"
	"openxcms/internal/publicreplica"
)

// Every address of an office and of a judge's bench, with an ID that is a
// word or belongs to nothing, and with a body that is no request, is refused
// as the caller's mistake.
func TestEveryRouteRefusesNonsense(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Rutas ñ", marcusO, "attorney", priya)
	boss := as(marcusO)
	m := id(boss.matter("王 v. Ñ"))
	e.agencyRoutes(t)
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	base := startAPI(t, wp)
	judge := &benchUser{apiClient: wp.client(t, base, celia), judge: celia}

	bodies := []string{"", "ñ", "[]", `{"requestId":`, `{"requestId":"x","ñ":1}`, "\x00", `{"values":"ñ"}`}
	ids := []string{"ñ", nowhere, "%27%20OR%201=1", strings.Repeat("9", 40)}
	refused := func(what string, code int) {
		t.Helper()
		if code < 400 || code >= 500 {
			t.Errorf("%s: %d", what, code)
		}
	}
	for _, r := range []string{"GET /matters/{id}", "GET /matters/{id}/activity", "GET /matters/{id}/export", "GET /contacts/{id}", "DELETE /records/task/{id}", "DELETE /records/%C3%B1/{id}", "DELETE /notes/{id}",
		"GET /documents/{id}/file", "GET /productions/{id}/package"} {
		method, path, _ := strings.Cut(r, " ")
		for _, x := range ids {
			code, _, _ := boss.send(method, strings.Replace(path, "{id}", x, 1), "", nil)
			refused(r+" "+x, code)
		}
	}
	for _, r := range []string{"PATCH /records/task/{id}", "PATCH /records/%C3%B1/{id}", "POST /notes/{id}/seen", "PUT /documents/{id}/file", "POST /evidence/{id}/custody", "POST /productions/{id}/send", "POST /matters/{id}/assign"} {
		method, path, _ := strings.Cut(r, " ")
		for _, x := range append(ids, m) {
			for _, b := range bodies {
				if x == m && strings.HasPrefix(path, "/notes/") {
					continue
				}
				code, _, _ := boss.send(method, strings.Replace(path, "{id}", x, 1), "application/json", strings.NewReader(b))
				refused(fmt.Sprintf("%s %s %q", r, x, b), code)
			}
		}
	}
	for _, path := range []string{"/records/task", "/notes", "/conflicts", "/generate", "/batch", "/draws"} {
		for _, b := range bodies {
			code, _, _ := boss.send("POST", path, "application/json", strings.NewReader(b))
			refused(fmt.Sprintf("POST %s %q", path, b), code)
		}
	}
	for _, q := range []string{"from=ñ", "from=2027-02-30&to=2027-03-01", "from=2027-03-01&to=2027-02-01", "from=2027-01-01&to=2099-01-01"} {
		code, _, _ := boss.send("GET", "/calendar.ics?"+q, "", nil)
		refused("calendar.ics "+q, code)
	}

	bench := func(method, path, b string) int {
		return judge.do(method, "/bench/"+celia+path, "application/json", []byte(b), nil)
	}
	for _, b := range bodies {
		for _, r := range []string{"POST /records/work", "POST /records/%C3%B1", "PATCH /records/work/" + nowhere, "PATCH /records/%C3%B1/" + nowhere, "PATCH /records/work/x", "PUT /preferences", "POST /erase", "PUT /marks/" + nowhere} {
			method, path, _ := strings.Cut(r, " ")
			refused(fmt.Sprintf("bench %s %q", r, b), bench(method, path, b))
		}
	}
	for _, r := range []string{"DELETE /records/work/" + nowhere, "DELETE /records/%C3%B1/" + nowhere, "DELETE /records/work/x", "GET /drafts/" + nowhere + "/preview", "GET /drafts/x/preview", "GET /records/%C3%B1"} {
		method, path, _ := strings.Cut(r, " ")
		refused("bench "+r, bench(method, path, ""))
	}
}

// agencyRoutes are the addresses only a supervision agency has.
func (e *officeEnv) agencyRoutes(t *testing.T) {
	_, as := e.officeOf(office.Supervision, "Agencia ñ", dana)
	boss := as(dana)
	for _, path := range []string{"/draws", "/matters/" + nowhere + "/assign", "/matters/%C3%B1/assign", "/batch"} {
		for _, b := range []string{"", "ñ", "[]", `{"ñ":1}`} {
			if code, _, _ := boss.send("POST", path, "application/json", strings.NewReader(b)); code < 400 || code >= 500 {
				t.Errorf("%s %q: %d", path, b, code)
			}
		}
	}
	if code, _, _ := boss.send("GET", "/search?q="+url.QueryEscape("ñ"), "", nil); code != 200 {
		t.Errorf("a search for one letter: %d", code)
	}
}

// The services that wait for word from a database stop with an error, to be
// started again, when they cannot listen; and the setup jobs report every
// query that fails.
func TestListenersAndSetupReportFailures(t *testing.T) {
	wp := newWritePath(t)
	w := &delivery.Worker{Queue: wp.queue, Poll: 20 * time.Millisecond}
	for name, run := range map[string]func(context.Context) error{"delivery": w.Run, "processor": wp.proc.Run} {
		ctx, stop := context.WithTimeout(wp.ctx, 10*time.Second)
		ctx, _ = withPlan(ctx, 1)
		if err := run(ctx); err == nil || ctx.Err() != nil {
			t.Errorf("%s went on without listening: %v", name, err)
		}
		stop()
		// Any later query that fails is tried again at the next turn.
		for i := 2; i < 8; i++ {
			ctx, stop := context.WithTimeout(wp.ctx, 150*time.Millisecond)
			ctx, _ = withPlan(ctx, i)
			if err := run(ctx); err != nil {
				t.Errorf("%s stopped at query %d: %v", name, i, err)
			}
			stop()
		}
	}
	name := fmt.Sprintf("ensayo_%d", time.Now().UnixNano())
	eachFailure(t, "publish", func(ctx context.Context) error { return publicreplica.Publish(ctx, wp.primary.Pool, name) })
	eachFailure(t, "unpublish", func(ctx context.Context) error { return publicreplica.Unpublish(ctx, wp.primary.Pool, name) })

	// The sample offices are made whole, or tried again.
	seeds := office.New(newOfficeEnv(t).cfg)
	eachFailure(t, "make the sample offices", seeds.SeedDev)

	// A person's name, changed and corrected in one transaction or not at all.
	party := uuid.New()
	day := func(m, d int) calendar.Date { return calendar.Date{Year: 2027, Month: time.Month(m), Day: d} }
	filing := uuid.New()
	src := history.Source{Kind: "filing", ID: &filing, CommandID: uuid.New()}
	eachFailure(t, "historize a name", func(ctx context.Context) error {
		tx, err := wp.primary.Pool.Begin(wp.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(wp.ctx)
		if _, err := tx.Exec(wp.ctx, `INSERT INTO party (party_id, kind, created_at, command_id) VALUES ($1, 'person', now(), $2)`, party, src.CommandID); err != nil {
			t.Fatal(err)
		}
		return historize(ctx, tx, party, day, src)
	})
}

func historize(ctx context.Context, tx pgx.Tx, party uuid.UUID, day func(int, int) calendar.Date, src history.Source) error {
	at := time.Now()
	who := []any{party}
	if _, err := history.Record(ctx, tx, history.PartyName, map[string]any{"party_id": party, "name_type": "legal", "full_name": "Zoë Ñandú"}, day(1, 1), src, at); err != nil {
		return err
	}
	if _, err := history.Change(ctx, tx, history.PartyName, "party_id = $1", who, day(2, 1), map[string]any{"full_name": "Zoë Ñandú-王"}, src, at.Add(time.Second)); err != nil {
		return err
	}
	_, err := history.Correct(ctx, tx, history.PartyName, "party_id = $1", who, day(2, 2), map[string]any{"full_name": "Zoé Ñandú-王"}, src, at.Add(2*time.Second))
	return err
}
