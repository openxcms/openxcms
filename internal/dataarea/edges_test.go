package dataarea

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"openxcms/internal/configarea"
)

const specFile = "../../ui/specs/clerk.ui.yaml"

// A UI spec that no longer matches the reports stops the start.
func TestCatalogNeedsEveryReport(t *testing.T) {
	good, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"no spec at all": "", "not a spec": "view: [", "a spec that breaks its rules": strings.Replace(string(good), "timeZone: America/Los_Angeles", "timeZone: Mars/Olympus", 1),
		"a report nobody knows": strings.ReplaceAll(string(good), "id: judgeWorkload", "id: judgeWorkloads"),
		"a report left out":     regexp.MustCompile(`(?m)^ +- \{ id: judgeWorkload,.*\n`).ReplaceAllString(regexp.MustCompile(`(?s)          - id: judgeWorkload\n.*?\n(          - id: )`).ReplaceAllString(string(good), "$1"), ""),
	} {
		t.Run(name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "x.ui.yaml")
			if text != "" {
				if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := loadCatalog(f, nil)
			if err == nil {
				t.Error("accepted")
			}
			t.Log(err)
		})
	}
}

func TestLayoutsRefused(t *testing.T) {
	cats, err := catalogs(specFile, "../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	c := cats["en"]
	id := c.Items[0].ID
	r := c.Reports[id]
	good := Layout{Name: "Expedientes ñ", Mode: "listing", ViewRoles: []string{}, EditRoles: []string{"clerk"}, Charts: []string{}, Figures: []string{}}
	for _, st := range r.Stats {
		good.Figures = append(good.Figures, st.Value)
	}
	for _, col := range r.Listing.Columns {
		good.Columns = append(good.Columns, col.Value)
	}
	if !c.valid(id, good) {
		t.Fatal("a good layout is refused")
	}
	drop := "DROP TABLE x"
	for name, bad := range map[string]func(*Layout){
		"nothing on the dashboard": func(l *Layout) { l.Figures, l.Charts = []string{}, []string{} },
		"a query that changes":     func(l *Layout) { l.SQL = &drop },
		"figures left unsaid":      func(l *Layout) { l.Charts = nil },
		"more than there are":      func(l *Layout) { l.Columns = append(slices.Clone(l.Columns), l.Columns...) },
	} {
		l := good
		bad(&l)
		if c.valid(id, l) {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestWhoMayUseACopy(t *testing.T) {
	for _, tc := range []struct {
		name             string
		v                configarea.Viewer
		see, edit, owner bool
	}{
		{"its owner", configarea.Viewer{UserID: "u1"}, true, true, true},
		{"an editor", configarea.Viewer{UserID: "u2", Roles: []string{"judge", "clerk"}}, true, true, false},
		{"a reader", configarea.Viewer{UserID: "u3", Roles: []string{"examiner"}}, true, false, false},
		{"a role that looks alike", configarea.Viewer{UserID: "u4", Roles: []string{"Clerk", "clerk "}}, false, false, false},
		{"nobody in particular", configarea.Viewer{}, false, false, false},
	} {
		c := &Copy{ownerID: "u1", Layout: Layout{ViewRoles: []string{"examiner"}, EditRoles: []string{"clerk"}}}
		if see := c.authorize(tc.v); see != tc.see || c.CanEdit != tc.edit || c.Owner != tc.owner {
			t.Errorf("%s: see %v, edit %v, owner %v", tc.name, see, c.CanEdit, c.Owner)
		}
	}
	c := &Copy{}
	seen := map[any]bool{}
	for _, d := range c.destinations() {
		if d == nil || seen[d] {
			t.Error("a column is read into the same place twice")
		}
		seen[d] = true
	}
}

func TestDraftLimits(t *testing.T) {
	one := func(q draftQuery) draft { return draft{Queries: []draftQuery{q}} }
	accents := "SELECT '" + strings.Repeat("ñ", maxSQL-9) + "'"
	for _, tc := range []struct {
		name string
		d    draft
		ok   bool
	}{
		{"an empty tab", one(draftQuery{}), true},
		{"only spaces and lines", one(draftQuery{SQL: " \n\t "}), true},
		{"a query", one(draftQuery{Name: "Año", SQL: "SELECT 1"}), true},
		{"the longest query, all accents", one(draftQuery{SQL: accents}), true},
		{"one character more", one(draftQuery{SQL: accents + " "}), false},
		{"a statement that changes", one(draftQuery{SQL: "DELETE FROM x"}), false},
		{"a name too long", one(draftQuery{Name: strings.Repeat("n", 401)}), false},
		{"no tabs", draft{}, false},
		{"too many tabs", draft{Queries: make([]draftQuery, maxDraftQueries+1)}, false},
		{"as many tabs as allowed", draft{Queries: make([]draftQuery, maxDraftQueries), Active: maxDraftQueries - 1}, true},
		{"a tab that is not there", draft{Queries: make([]draftQuery, 2), Active: 2}, false},
		{"a tab before the first", draft{Queries: make([]draftQuery, 2), Active: -1}, false},
		{"a revision before the first", draft{Base: -1, Queries: make([]draftQuery, 1)}, false},
		{"a template name too long", draft{Template: strings.Repeat("t", 201), Queries: make([]draftQuery, 1)}, false},
	} {
		if got := tc.d.valid(); got != tc.ok {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestOneRunNow(t *testing.T) {
	at := time.Date(2027, 3, 14, 2, 30, 0, 0, time.UTC)
	if got := (Schedule{Frequency: "now"}).next(at, time.UTC); !got.Equal(at) {
		t.Error(got)
	}
}

// A repeated attempt has its own odds, and the same run always ends the same.
func TestSimulatedRetries(t *testing.T) {
	first, later := 0, 0
	for i := range 2000 {
		due := time.Date(2027, 1, 1, 0, i, 0, 0, time.UTC)
		a, b := Simulate("fictional-lab", "in", due, 1), Simulate("fictional-lab", "in", due, 2)
		if a.Problem != "" {
			first++
		}
		if b.Problem != "" {
			later++
		}
		if b != Simulate("fictional-lab", "in", due, 2) {
			t.Fatal("not repeatable")
		}
	}
	if first == 0 || later <= first {
		t.Errorf("%d first attempts and %d later ones failed", first, later)
	}
}

func TestDeliveryMethods(t *testing.T) {
	off, on := &Server{}, &Server{email: true}
	if !off.enabled("binder") || off.enabled("email") || !on.enabled("email") || on.enabled("Email") || on.enabled("fax") {
		t.Error("a delivery method is wrong")
	}
}
