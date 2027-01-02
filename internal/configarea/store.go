package configarea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the configuration database.
type Store struct {
	Pool    *pgxpool.Pool
	Catalog *Catalog
	Now     func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Sync makes config_item match the catalog: items it names are added or
// renamed, and items it no longer names are retired (kept, with their
// history).
func (s *Store) Sync(ctx context.Context) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	now := s.now()
	var ids []string
	for _, it := range s.Catalog.Items() {
		ids = append(ids, it.ID)
		if _, err := tx.Exec(ctx, `INSERT INTO config_item (item_id, area_id, kind, title, synced_at, directions, summary) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (item_id) DO UPDATE SET area_id = EXCLUDED.area_id, kind = EXCLUDED.kind, title = EXCLUDED.title,
				synced_at = EXCLUDED.synced_at, directions = EXCLUDED.directions, summary = EXCLUDED.summary, retired_at = NULL`, it.ID, it.Area(), it.Kind, it.Title, now, append([]string{}, it.Directions...), it.Summary); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE config_item SET retired_at = $2 WHERE NOT (item_id = ANY($1)) AND retired_at IS NULL`, ids, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Value is a setting's current value.
type Value struct {
	Value     any        `json:"value"`
	Revision  int        `json:"revision"` // 0: the catalog's default
	ChangedAt *time.Time `json:"changedAt,omitempty"`
	ChangedBy string     `json:"changedBy,omitempty"`
}

// Values reads an item's settings: the stored value, or the default.
func (s *Store) Values(ctx context.Context, it *Item) (map[string]Value, error) {
	rows, err := s.Pool.Query(ctx, `SELECT v.key, v.value, v.revision, c.changed_at, c.user_name
		FROM config_value v JOIN config_change c USING (change_id) WHERE v.item_id = $1`, it.ID)
	if err != nil {
		return nil, err
	}
	stored := map[string]Value{}
	for rows.Next() {
		var key string
		var raw []byte
		var v Value
		var at time.Time
		if err := rows.Scan(&key, &raw, &v.Revision, &at, &v.ChangedBy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &v.Value); err != nil {
			return nil, err
		}
		v.ChangedAt = &at
		stored[key] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string]Value{}
	for _, sec := range it.Sections() {
		for _, st := range sec.Settings {
			if v, ok := stored[st.Key]; ok {
				out[st.Key] = v
				continue
			}
			d, _ := st.Normalize(st.Default)
			out[st.Key] = Value{Value: d}
		}
	}
	return out, nil
}

// Change is one setting to change, with the revision the editor saw.
type Change struct {
	Key      string `json:"key"`
	Value    any    `json:"value"`
	Revision int    `json:"revision"`
}

// Save is a save of one or more settings of an item.
type Save struct {
	RequestID string   `json:"requestId"`
	Reason    string   `json:"reason"`
	Changes   []Change `json:"changes"`
}

// Errors a save can end with. A FieldError names the setting.
var (
	ErrConflict = errors.New("a setting was changed by someone else since it was read; reload and try again")
	ErrNoChange = errors.New("nothing changed")
)

// FieldError is a value a setting refuses.
type FieldError struct {
	Key string
	Err error
}

func (e *FieldError) Error() string { return e.Key + ": " + e.Err.Error() }

// Who is the person saving.
type Who struct {
	UserID, Name string
}

// Apply records a save in one transaction: each changed setting's history
// row and its new current value. The revisions the editor saw must still be
// current, or nothing is saved (ErrConflict). The same user repeating a
// request ID gets the original change set back, without a second change.
func (s *Store) Apply(ctx context.Context, it *Item, who Who, save Save) (uuid.UUID, error) {
	if n := utf8.RuneCountInString(save.Reason); n < 3 || n > 500 {
		return uuid.Nil, &FieldError{Key: "reason", Err: errors.New("give a reason of 3 to 500 characters")}
	}
	if save.RequestID == "" || utf8.RuneCountInString(save.RequestID) > 100 {
		return uuid.Nil, &FieldError{Key: "requestId", Err: errors.New("a request ID of 1 to 100 characters is needed")}
	}
	if _, err := uuid.Parse(who.UserID); err != nil {
		return uuid.Nil, errors.New("configarea: no user")
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	// Saves by one user with one request ID are serialized, so a retry
	// racing the original finds it.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || '/' || $2, 0))`, who.UserID, save.RequestID); err != nil {
		return uuid.Nil, err
	}
	var prior uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT change_set FROM config_change WHERE user_id = $1 AND request_id = $2 LIMIT 1`, who.UserID, save.RequestID).Scan(&prior); {
	case err == nil:
		return prior, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, err
	}
	// A default setting has no config_value row to lock. Serialize
	// saves per item, including the first edit and multi-setting saves.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1, hashtext($1))`, it.ID); err != nil {
		return uuid.Nil, err
	}
	set, now, changed := uuid.New(), s.now(), 0
	seen := map[string]bool{}
	for _, c := range save.Changes {
		st, ok := it.Setting(c.Key)
		if !ok || seen[c.Key] {
			return uuid.Nil, &FieldError{Key: c.Key, Err: errors.New("no such setting")}
		}
		seen[c.Key] = true
		v, err := st.Normalize(c.Value)
		if err != nil {
			return uuid.Nil, &FieldError{Key: c.Key, Err: err}
		}
		var oldRaw []byte
		rev := 0
		switch err := tx.QueryRow(ctx, `SELECT value, revision FROM config_value WHERE item_id = $1 AND key = $2 FOR UPDATE`, it.ID, c.Key).Scan(&oldRaw, &rev); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return uuid.Nil, err
		}
		if rev != c.Revision {
			return uuid.Nil, ErrConflict
		}
		newRaw, _ := json.Marshal(v)
		// Compared in one encoding: jsonb prints lists with spaces.
		var cur any
		if oldRaw == nil {
			cur, _ = st.Normalize(st.Default)
		} else if err := json.Unmarshal(oldRaw, &cur); err != nil {
			return uuid.Nil, err
		}
		current, _ := json.Marshal(cur)
		if string(current) == string(newRaw) {
			continue
		}
		var changeID int64
		if err := tx.QueryRow(ctx, `INSERT INTO config_change (change_set, item_id, key, old_value, new_value, revision, reason, user_id, user_name, request_id, changed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING change_id`,
			set, it.ID, c.Key, nullJSON(oldRaw), newRaw, rev+1, save.Reason, who.UserID, who.Name, save.RequestID, now).Scan(&changeID); err != nil {
			return uuid.Nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO config_value (item_id, key, value, revision, change_id) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (item_id, key) DO UPDATE SET value = EXCLUDED.value, revision = EXCLUDED.revision, change_id = EXCLUDED.change_id`,
			it.ID, c.Key, newRaw, rev+1, changeID); err != nil {
			return uuid.Nil, err
		}
		changed++
	}
	if changed == 0 {
		return uuid.Nil, ErrNoChange
	}
	return set, tx.Commit(ctx)
}

func nullJSON(b []byte) any {
	if b == nil {
		return nil
	}
	return b
}

// HistoryEntry is one recorded change.
type HistoryEntry struct {
	ChangeSet string    `json:"changeSet"`
	Key       string    `json:"key"`
	Label     string    `json:"label"`
	Old       any       `json:"old"`
	New       any       `json:"new"`
	Revision  int       `json:"revision"`
	Reason    string    `json:"reason"`
	User      string    `json:"user"`
	At        time.Time `json:"at"`
}

// History lists an item's changes, newest first.
func (s *Store) History(ctx context.Context, it *Item, limit int) ([]HistoryEntry, error) {
	rows, err := s.Pool.Query(ctx, `SELECT change_set::text, key, old_value, new_value, revision, reason, user_name, changed_at
		FROM config_change WHERE item_id = $1 ORDER BY changed_at DESC, change_id DESC LIMIT $2`, it.ID, limit)
	if err != nil {
		return nil, err
	}
	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		var oldRaw, newRaw []byte
		if err := rows.Scan(&h.ChangeSet, &h.Key, &oldRaw, &newRaw, &h.Revision, &h.Reason, &h.User, &h.At); err != nil {
			return nil, err
		}
		st, ok := it.Setting(h.Key)
		h.Label = h.Key
		if ok {
			h.Label = st.Label
		}
		if oldRaw == nil {
			d, _ := st.Normalize(st.Default)
			h.Old = d
		} else if err := json.Unmarshal(oldRaw, &h.Old); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(newRaw, &h.New); err != nil {
			return nil, fmt.Errorf("configarea: change %s: %w", h.ChangeSet, err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
