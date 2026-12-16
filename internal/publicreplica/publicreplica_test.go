package publicreplica

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestPublishSQL(t *testing.T) {
	create := PublishSQL("openxcms_public", "public", false)
	for _, want := range []string{
		"CREATE PUBLICATION openxcms_public FOR TABLE public.public_case (case_id, number, caption, type, status, filed, county, judge, words), ",
		"public.public_docket (case_id, number, entered, text)",
		"publish = 'insert, update, delete, truncate'",
	} {
		if !strings.Contains(create, want) {
			t.Errorf("create lacks %q:\n%s", want, create)
		}
	}
	if alter := PublishSQL("p", "s", true); !strings.HasPrefix(alter, "ALTER PUBLICATION p SET TABLE s.public_case (") {
		t.Errorf("alter: %s", alter)
	}
}

func TestValidateAndQuote(t *testing.T) {
	for _, ok := range []string{"openxcms_public", "natcms_wp_1765000000"} {
		if Validate(ok) != nil {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "Public", "a;drop", "a b", "1abc", strings.Repeat("a", 64)} {
		if Validate(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if q := quote("host=x password='p'"); q != `'host=x password=''p'''` {
		t.Errorf("quote: %s", q)
	}
}

// Only public_* tables cross, none twice, none both published and excluded.
func TestTablesAreTheProjection(t *testing.T) {
	seen := map[string]bool{}
	for _, tb := range Tables {
		if !strings.HasPrefix(tb.Name, "public_") || seen[tb.Name] || Excluded[tb.Name] != "" {
			t.Errorf("table %q", tb.Name)
		}
		seen[tb.Name] = true
		if len(tb.Columns) == 0 {
			t.Errorf("%s publishes no column", tb.Name)
		}
	}
}

// The public replica's migrations create exactly Tables: each table, each
// column, and nothing else.
func TestReplicaMigrationsMatchTables(t *testing.T) {
	b, err := os.ReadFile("../../migrations/public/0001_public_projection.sql")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, m := range regexp.MustCompile(`(?s)CREATE TABLE (\w+) \((.*?)\n\);`).FindAllStringSubmatch(string(b), -1) {
		for _, line := range strings.Split(m[2], "\n") {
			f := strings.Fields(line)
			if len(f) > 1 && f[0] != "PRIMARY" {
				got[m[1]] = append(got[m[1]], f[0])
			}
		}
	}
	if len(got) != len(Tables) {
		t.Errorf("the replica has %d tables, the publication %d", len(got), len(Tables))
	}
	for _, tb := range Tables {
		if !slices.Equal(got[tb.Name], tb.Columns) {
			t.Errorf("%s: replica %v, publication %v", tb.Name, got[tb.Name], tb.Columns)
		}
	}
}
