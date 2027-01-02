package civil

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/engine"
)

func TestKindsAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range []string{ServiceStore{}.Kind(), JudgmentStore{}.Kind(), WritStore{}.Kind()} {
		if k == "" || seen[k] {
			t.Errorf("%q names two kinds of record, or none", k)
		}
		seen[k] = true
	}
}

// A record of another kind is refused before anything is written, and the
// message names it without its content.
func TestSaveRefusesAnotherKindOfRecord(t *testing.T) {
	for _, s := range []interface {
		Save(context.Context, pgx.Tx, uuid.UUID, int64, engine.Record) error
	}{ServiceStore{}, JudgmentStore{}, WritStore{}} {
		for _, v := range []any{nil, "José Ñandú", map[string]any{"id": "ñ"}} {
			err := s.Save(t.Context(), nil, uuid.Nil, 1, engine.Record{ID: "rec-ñ", Value: v})
			if err == nil || !strings.Contains(err.Error(), "rec-ñ") || strings.Contains(err.Error(), "Ñandú") {
				t.Errorf("%T of %T: %v", s, v, err)
			}
		}
	}
}

// Judgments come oldest first by ID, whatever order they are held in, and a
// record of another kind among them is left out.
func TestJudgmentsInOrder(t *testing.T) {
	c := &engine.Case{Records: map[string]map[string]any{JudgmentKind: {"c": Judgment{ID: "judgment-3"}, "a": Judgment{ID: "judgment-1"}, "b": Judgment{ID: "judgment-2"}, "ñ": "sentencia"}}}
	got := ""
	for _, j := range Judgments(c) {
		got += j.ID + " "
	}
	if got != "judgment-1 judgment-2 judgment-3 " || Judgments(nil) != nil {
		t.Errorf("judgments %q", got)
	}
}
