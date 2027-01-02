package guardianship

import (
	"context"
	str "strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/engine"
)

func TestKind(t *testing.T) {
	if (Store{}).Kind() != AppointmentKind || AppointmentKind == "" {
		t.Error("the appointment kind has no name")
	}
}

// A record of another kind is refused before anything is written, and the
// message names it without its content.
func TestSaveRefusesAnotherKindOfRecord(t *testing.T) {
	for _, s := range []interface {
		Save(context.Context, pgx.Tx, uuid.UUID, int64, engine.Record) error
	}{Store{}} {
		for _, v := range []any{nil, "José Ñandú", map[string]any{"id": "ñ"}} {
			err := s.Save(t.Context(), nil, uuid.Nil, 1, engine.Record{ID: "rec-ñ", Value: v})
			if err == nil || !str.Contains(err.Error(), "rec-ñ") || str.Contains(err.Error(), "Ñandú") {
				t.Errorf("%T of %T: %v", s, v, err)
			}
		}
	}
}
