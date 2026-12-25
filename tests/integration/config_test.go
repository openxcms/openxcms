package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/configarea"
	"openxcms/internal/migrate"
	"openxcms/internal/store"
)

// configStore is the configuration database (ADR 0041) in a schema of the
// test's own, made from the config set and synced with the repository's
// catalog.
func configStore(t *testing.T, ctx context.Context) *configarea.Store {
	t.Helper()
	u := os.Getenv("OPENXCMS_TEST_CONFIG_URL")
	if u == "" {
		t.Skip("set OPENXCMS_TEST_CONFIG_URL to run configuration tests (scripts/dev-db.sh env)")
	}
	schema := fmt.Sprintf("natcms_cfg_%d", time.Now().UnixNano())
	conn, err := pgx.Connect(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		conn.Close(context.Background())
	})
	if _, err := migrate.Apply(ctx, conn, migrate.Dir("../.."), "config"); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenConfig(ctx, u, store.Options{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Pool.Close)
	cat, err := configarea.Load("../../ui/config/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	st := &configarea.Store{Pool: db.Pool, Catalog: cat}
	if err := st.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	return st
}

// Saving settings: each change is recorded with its reason and revision,
// a stale revision saves nothing, a repeated request saves once, a refused
// value saves nothing, and an item the catalog drops is retired, not
// deleted.
func TestConfigurationChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	st := configStore(t, ctx)
	p := st.Catalog.Item("primary")
	who := configarea.Who{UserID: "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22", Name: "Daniel Whitfield"}

	vals, err := st.Values(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if v := vals["wal_limit.public-replica"]; v.Value != float64(16384) || v.Revision != 0 {
		t.Fatalf("default %+v", v)
	}
	save := configarea.Save{RequestID: "cfg-1", Reason: "The public replica holds little", Changes: []configarea.Change{
		{Key: "wal_limit.public-replica", Value: float64(4096)},
		{Key: "log_connections", Value: true}, // already the default: not a change
	}}
	set, err := st.Apply(ctx, p, who, save)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := st.Apply(ctx, p, who, save); err != nil || again != set {
		t.Errorf("a repeated request: %v %v", again, err)
	}
	hist, err := st.History(ctx, p, 10)
	if err != nil || len(hist) != 1 {
		t.Fatalf("history %v %v", hist, err)
	}
	if h := hist[0]; h.Old != float64(16384) || h.New != float64(4096) || h.Revision != 1 || h.User != "Daniel Whitfield" || h.Reason != save.Reason {
		t.Errorf("history entry %+v", h)
	}
	// A stale revision: nothing saved, not even the other setting.
	_, err = st.Apply(ctx, p, who, configarea.Save{RequestID: "cfg-2", Reason: "Stale edit", Changes: []configarea.Change{
		{Key: "max_wal_size", Value: float64(4096)},
		{Key: "wal_limit.public-replica", Value: float64(8192), Revision: 0},
	}})
	if !errors.Is(err, configarea.ErrConflict) {
		t.Errorf("stale revision: %v", err)
	}
	// A refused value: nothing saved.
	var fe *configarea.FieldError
	_, err = st.Apply(ctx, p, who, configarea.Save{RequestID: "cfg-3", Reason: "Log everything", Changes: []configarea.Change{
		{Key: "max_wal_size", Value: float64(4096)},
		{Key: "log_statement", Value: "all"},
	}})
	if !errors.As(err, &fe) || fe.Key != "log_statement" {
		t.Errorf("refused value: %v", err)
	}
	if _, err := st.Apply(ctx, p, who, configarea.Save{RequestID: "cfg-4", Reason: "x", Changes: []configarea.Change{{Key: "max_wal_size", Value: float64(4096)}}}); !errors.As(err, &fe) || fe.Key != "reason" {
		t.Errorf("a short reason: %v", err)
	}
	vals, _ = st.Values(ctx, p)
	if vals["max_wal_size"].Revision != 0 || vals["wal_limit.public-replica"].Value != float64(4096) || vals["wal_limit.public-replica"].Revision != 1 {
		t.Errorf("after refused saves: %+v %+v", vals["max_wal_size"], vals["wal_limit.public-replica"])
	}
	// Choices are stored in the catalog's order, and an equal choice is no change.
	r := st.Catalog.Item("workspace-replica")
	if _, err := st.Apply(ctx, r, who, configarea.Save{RequestID: "cfg-5", Reason: "Same uses", Changes: []configarea.Change{
		{Key: "uses", Value: []any{"Reporting", "Workspace", "Reader service"}}}}); !errors.Is(err, configarea.ErrNoChange) {
		t.Errorf("the same choices in another order: %v", err)
	}
	// Retired, not deleted: its history stays.
	drop := *st.Catalog
	drop.Areas = drop.Areas[1:]
	if err := (&configarea.Store{Pool: st.Pool, Catalog: &drop}).Sync(ctx); err != nil {
		t.Fatal(err)
	}
	var retired bool
	var changes int
	if err := st.Pool.QueryRow(ctx, `SELECT retired_at IS NOT NULL, (SELECT count(*) FROM config_change WHERE item_id = 'primary') FROM config_item WHERE item_id = 'primary'`).Scan(&retired, &changes); err != nil || !retired || changes != 1 {
		t.Errorf("retired primary: %v %d %v", retired, changes, err)
	}
	if err := st.Sync(ctx); err != nil {
		t.Fatal(err)
	}
}

// Through the service: a staff member signs in with the development
// switcher and sees the settings, a deployment manager (a group role)
// changes one, and a user without the role is refused.
func TestConfigurationService(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	dev := configarea.DevAuth{Replica: wp.replica, Base: "/config"}
	srv := &configarea.Server{Base: "/config", Store: st, Auth: dev, Dev: dev, BinderStyles: []byte("")}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)

	as := func(user string) *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		res, err := c.Post(hs.URL+"/config/api/dev/session", "application/json", strings.NewReader(`{"userId":"`+user+`"}`))
		if err != nil || res.StatusCode != 204 {
			t.Fatalf("sign in as %s: %v %v", user, res.StatusCode, err)
		}
		return c
	}
	get := func(c *http.Client, path string, out any) int {
		res, err := c.Get(hs.URL + "/config/api/" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if out != nil {
			_ = json.NewDecoder(res.Body).Decode(out)
		}
		return res.StatusCode
	}
	post := func(c *http.Client, path, body string) int {
		res, err := c.Post(hs.URL+"/config/api/"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	// An outside user cannot sign in here; staff can.
	if res, _ := http.Post(hs.URL+"/config/api/dev/session", "application/json", strings.NewReader(`{"userId":"3f6d2b8a-1c4e-4a7f-9b2d-8e5c1a7f4d44"}`)); res.StatusCode != 400 {
		t.Errorf("an attorney signed in: %d", res.StatusCode)
	}
	rosa, daniel := as(rosaU), as(configManager)
	var me struct {
		CanChange bool
		User      struct{ Roles []string }
	}
	if get(daniel, "me", &me); !me.CanChange {
		t.Errorf("Daniel, a deployment manager through a group, cannot change: %+v", me)
	}
	if get(rosa, "me", &me); me.CanChange {
		t.Error("Rosa, a clerk, can change")
	}
	var item struct {
		Sections []struct {
			Settings []struct {
				Key      string
				Value    any
				Revision int
			}
		}
		History []struct{ Key string }
	}
	if code := get(rosa, "items/public-replica", &item); code != 200 || len(item.Sections) == 0 {
		t.Fatalf("Rosa reads the public replica: %d", code)
	}
	body := `{"requestId":"svc-1","reason":"Verify the primary's certificate","changes":[{"key":"subscription_tls","value":"verify-full","revision":0}]}`
	if code := post(rosa, "items/public-replica", body); code != 403 {
		t.Errorf("Rosa saved: %d", code)
	}
	if code := post(daniel, "items/public-replica", body); code != 200 {
		t.Fatalf("Daniel saved: %d", code)
	}
	if get(rosa, "items/public-replica", &item); len(item.History) != 1 || item.History[0].Key != "subscription_tls" {
		t.Errorf("history after the save: %+v", item.History)
	}
	if code := post(daniel, "items/public-replica", `{"requestId":"svc-2","reason":"Stale","changes":[{"key":"subscription_tls","value":"require","revision":0}]}`); code != 409 {
		t.Errorf("a stale save: %d", code)
	}
	if code := post(daniel, "items/public-replica", `{"requestId":"svc-3","reason":"Unknown field","changes":[],"extra":1}`); code != 400 {
		t.Errorf("an unknown field: %d", code)
	}
	// Signing out ends it.
	if code := post(daniel, "dev/sign-out", `{}`); code != 204 {
		t.Errorf("sign out: %d", code)
	}
	if code := get(daniel, "catalog", nil); code != 401 {
		t.Errorf("after signing out: %d", code)
	}
}

func TestConcurrentFirstConfigurationSave(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	st := configStore(t, ctx)
	it := st.Catalog.Item("primary")
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			<-start
			_, err := st.Apply(ctx, it, configarea.Who{UserID: configManager, Name: "Example Manager"}, configarea.Save{
				RequestID: fmt.Sprintf("initial-%d", i), Reason: "Size the replica", Changes: []configarea.Change{{Key: "wal_limit.public-replica", Value: float64(4096 * (i + 1))}},
			})
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, configarea.ErrConflict) {
		t.Fatalf("expected one save and one conflict, got %v and %v", a, b)
	}
}
