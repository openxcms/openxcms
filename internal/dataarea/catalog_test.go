package dataarea

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"openxcms/internal/reports"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestReportBindings(t *testing.T) {
	cats, err := catalogs("../../ui/specs/clerk.ui.yaml", "../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	en, es := cats["en"], cats["es"]
	if len(en.Roles) != 6 || en.Roles["observer"] != "" || es.Items[0].Label == en.Items[0].Label {
		t.Fatal("role or locale mismatch")
	}
	for i, id := range reports.IDs {
		if en.Items[i].ID != id {
			t.Error(id)
		}
		r := en.Reports[id]
		l := Layout{Name: "Fictional", Mode: "listing", ViewRoles: []string{}, EditRoles: []string{"clerk"}}
		for _, st := range r.Stats {
			l.Figures = append(l.Figures, st.Value)
		}
		for _, ch := range r.Charts {
			l.Charts = append(l.Charts, ch.Items)
		}
		for _, col := range r.Listing.Columns {
			l.Columns = append(l.Columns, col.Value)
		}
		if !en.valid(id, l) || !es.valid(id, l) {
			t.Errorf("cannot clone %s in both languages", id)
		}
		for _, bad := range []func(*Layout){
			func(l *Layout) { l.Figures = []string{"{stats.bogus}"} },
			func(l *Layout) { l.ViewRoles = []string{"observer"} },
			func(l *Layout) { l.ViewRoles = []string{"clerk"} },
			func(l *Layout) { l.Charts = []string{"unknown"} },
			func(l *Layout) { l.Columns = []string{} },
			func(l *Layout) { l.Columns = []string{l.Columns[0], l.Columns[0]} },
			func(l *Layout) { l.Mode = "custom" },
		} {
			b := l
			bad(&b)
			if en.valid(id, b) {
				t.Fatalf("accepted invalid %s layout", id)
			}
		}
	}
}

func TestDataContract(t *testing.T) {
	// Keep the reference to the shared, nested report schema aligned with
	// the UI spec even if pane types are reordered.
	b, err := os.ReadFile("../../schemas/data.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var api map[string]any
	if err = yaml.Unmarshal(b, &api); err != nil {
		t.Fatal(err)
	}
	if len(api["paths"].(map[string]any)) != 9 {
		t.Fatal("missing route")
	}
	ref := regexp.MustCompile("ui-spec.v1.schema.json#(/[^']+)").FindSubmatch(b)
	if ref == nil {
		t.Fatal("missing report schema")
	}
	spec, err := os.ReadFile("../../schemas/ui-spec.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var node any
	if err = json.Unmarshal(spec, &node); err != nil {
		t.Fatal(err)
	}
	for _, key := range strings.Split(string(ref[1][1:]), "/") {
		switch v := node.(type) {
		case map[string]any:
			node = v[key]
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(v) {
				t.Fatalf("invalid index %s", key)
			}
			node = v[i]
		default:
			t.Fatalf("invalid schema reference at %s", key)
		}
	}
	props := node.(map[string]any)["properties"].(map[string]any)
	for _, key := range []string{"stats", "charts", "listing"} {
		if props[key] == nil {
			t.Errorf("missing %s", key)
		}
	}
}

func TestCatalogMessages(t *testing.T) {
	raw, err := web.ReadFile("web/messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var locales map[string]map[string]string
	if err = json.Unmarshal(raw, &locales); err != nil {
		t.Fatal(err)
	}
	for key, en := range locales["en"] {
		if en == "" || locales["es"][key] == "" {
			t.Error(key)
		}
	}
}

func TestListingQuery(t *testing.T) {
	cats, err := catalogs("../../ui/specs/clerk.ui.yaml", "../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	c := cats["en"]
	sql := "SELECT caseNumber FROM caseload"
	link := "caseNumber=filings.caseNumber"
	if !c.validQuery("caseload", &sql, []string{link}) {
		t.Fatal("valid listing")
	}
	for _, links := range [][]string{{link, link}, {"missing=filings.caseNumber"}, {"caseNumber=filings.missing"}, {"caseNumber=private.caseNumber"}} {
		if c.validQuery("caseload", &sql, links) {
			t.Errorf("accepted %v", links)
		}
	}
	for _, bad := range []string{"DELETE FROM caseload", "SELECT", "SELECT " + strings.Repeat("a", 8192)} {
		if c.validQuery("caseload", &bad, nil) {
			t.Error("invalid statement")
		}
	}
}

func TestIntegrationLayout(t *testing.T) {
	cats, err := catalogs("../../ui/specs/clerk.ui.yaml", "../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	sql := "SELECT caseNumber FROM caseload"
	l := Layout{Name: "Example", Integration: "mail", Mode: "listing", SQL: &sql, Columns: []string{"{caseNumber}"}, Figures: []string{}, Charts: []string{}, ViewRoles: []string{}, EditRoles: []string{}}
	c := cats["en"]
	if !c.valid("caseload", l) {
		t.Fatal("invalid extract")
	}
	l.Mode = "dashboard"
	if c.valid("caseload", l) {
		t.Fatal("dashboard extract")
	}
	l.Mode = "listing"
	l.SQL = nil
	if c.valid("caseload", l) {
		t.Fatal("missing SQL")
	}
}

func TestQueriesStartWithSelectOrWith(t *testing.T) {
	for text, want := range map[string]bool{
		"SELECT a FROM t": true, "select\na FROM t": true, "WITH x AS (SELECT 1) SELECT * FROM x": true,
		"": false, "SELECT": false, "DELETE FROM t": false, "SELECTED a": false,
	} {
		if isQuery(text) != want {
			t.Errorf("isQuery(%q) = %v", text, !want)
		}
	}
}
