package criminal

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/engine"
)

func TestKindsAndDates(t *testing.T) {
	if a, b := (Store{}).Kind(), (ExcludedStore{}).Kind(); a == "" || b == "" || a == b {
		t.Errorf("%q and %q", a, b)
	}
	if d, err := date("2028-02-29"); err != nil || d.String() != "2028-02-29" {
		t.Errorf("%v, %v", d, err)
	}
	for _, s := range []string{"2027-02-29", "2027-2-9", "２０２７-01-01", "2027-01-01T00:00:00Z", ""} {
		if _, err := date(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

// A record of another kind is refused before anything is written, and the
// message names it without its content.
func TestSaveRefusesAnotherKindOfRecord(t *testing.T) {
	for _, s := range []interface {
		Save(context.Context, pgx.Tx, uuid.UUID, int64, engine.Record) error
	}{Store{}, ExcludedStore{}} {
		for _, v := range []any{nil, "José Ñandú", map[string]any{"id": "ñ"}} {
			err := s.Save(t.Context(), nil, uuid.Nil, 1, engine.Record{ID: "rec-ñ", Value: v})
			if err == nil || !strings.Contains(err.Error(), "rec-ñ") || strings.Contains(err.Error(), "Ñandú") {
				t.Errorf("%T of %T: %v", s, v, err)
			}
		}
	}
}
