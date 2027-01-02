// Package casework applies case commands on the primary. It is
// practice-neutral: it loads a case and the case type version it pins,
// lets the engine decide (internal/engine), and writes what the engine
// decided in the command's transaction: the case's state, revision, and
// fields, the case event, docket entries, tasks, deadlines, disclosure
// restrictions, participants, notices (through the outbox), and practice
// records through each practice's RecordStore.
package casework

import (
	"time"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/forms"
	"openxcms/internal/ledger"
	"openxcms/internal/pdfa"
	"openxcms/internal/processor"
)

// RecordStore keeps one kind of practice record, such as guardianship
// appointments, in that practice's tables.
type RecordStore interface {
	Kind() string
	// Load returns a case's records of this kind, by ID.
	Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error)
	// Save writes one record the engine returned.
	Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, caseEventID int64, r engine.Record) error
}

// Config is what the handlers need.
type Config struct {
	UseCases  *engine.Registry
	Stores    []RecordStore
	Calendars func(code string) (*calendar.Calendar, error) // the court calendars of the configuration pack
	// Forms and Court are for filing.accept: the packets that say which
	// case a filing opens, and the court (the pilot's one court) it opens in.
	Forms *forms.Library
	Court string
	// Issued documents set the first hearing this many days out, at this
	// time and room, and a report due this many days out, each rolled to
	// the next court day. Zero values take the defaults below.
	HearingAfterDays, ReportAfterDays int
	HearingTime, HearingRoom          string
	// Fees is the court's fee schedule (ADR 0031): filing.accept assesses
	// the fees it sets for the packet, and fee.assess any fee in it.
	Fees *ledger.Schedule
	// Fonts set the archival PDF/A renditions of issued and signed
	// documents (ADR 0032); without them none are made.
	Fonts *pdfa.Fonts
	// BreakGlassFor is how long break-glass access lasts (ADR 0028); zero
	// means two hours.
	BreakGlassFor time.Duration
}

// Handlers returns the case commands.
func Handlers(cfg Config) map[string]processor.Handler {
	if cfg.HearingAfterDays == 0 {
		cfg.HearingAfterDays = 21
	}
	if cfg.BreakGlassFor <= 0 {
		cfg.BreakGlassFor = 2 * time.Hour
	}
	if cfg.ReportAfterDays == 0 {
		cfg.ReportAfterDays = 90
	}
	if cfg.HearingTime == "" {
		cfg.HearingTime = "9:00 AM"
	}
	if cfg.HearingRoom == "" {
		cfg.HearingRoom = "Department 12"
	}
	w := &worker{cfg: cfg, versions: map[string]*engine.Version{}, stores: map[string]RecordStore{}}
	for _, s := range cfg.Stores {
		w.stores[s.Kind()] = s
	}
	return map[string]processor.Handler{
		"caseType.publish":    w.publish,
		"case.open":           w.open,
		"case.event":          w.event,
		"filing.assignJudge":  w.assignJudge,
		"case.assignJudge":    w.assignJudge,
		"filing.accept":       w.accept,
		"filing.issue":        w.issue,
		"docket.addEntry":     w.addEntry,
		"hearing.set":         w.setHearing,
		"hearing.vacate":      w.vacateHearing,
		"hearing.continue":    w.continueHearing,
		"hearing.outcome":     w.recordHearing,
		"deadline.satisfy":    w.satisfyDeadline,
		"deadline.extend":     w.extendDeadline,
		"deadline.remind":     w.remindDeadlines,
		"case.seal":           w.sealCase,
		"case.unseal":         w.unsealCase,
		"case.expunge":        w.expungeCase,
		"access.breakGlass":   w.breakGlass,
		"audit.read":          w.auditRead,
		"appearance.enter":    w.enterAppearance,
		"appearance.withdraw": w.withdrawAppearance,
		"fee.assess":          w.assess,
		"fee.waive":           w.waive,
		"payment.record":      w.recordPayment,
		"ledger.reverse":      w.reverse,
		"service.record":      w.recordService,
		"order.sign":          w.signOrder,
		"order.enter":         w.enterOrder,
	}
}

type worker struct {
	cfg      Config
	mu       sync.Mutex
	versions map[string]*engine.Version // by digest
	stores   map[string]RecordStore
}

func reject(format string, args ...any) (any, string, error) {
	return nil, fmt.Sprintf(format, args...), nil
}

func decode(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// version returns the runnable version a case pins, from its stored,
// published definition.
func (w *worker) version(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*engine.Version, error) {
	var digest string
	var def []byte
	if err := tx.QueryRow(ctx, `SELECT digest, definition FROM case_type_version WHERE case_type_version_id = $1`, id).Scan(&digest, &def); err != nil {
		return nil, err
	}
	w.mu.Lock()
	v := w.versions[digest]
	w.mu.Unlock()
	if v != nil {
		return v, nil
	}
	var d engine.Definition
	if err := json.Unmarshal(def, &d); err != nil {
		return nil, err
	}
	v, err := engine.Validate(&d, engine.Options{UseCases: w.cfg.UseCases})
	if err != nil {
		return nil, err
	}
	if v.Digest != digest {
		return nil, fmt.Errorf("casework: case type version %s does not match its digest", id)
	}
	w.mu.Lock()
	w.versions[digest] = v
	w.mu.Unlock()
	return v, nil
}

type court struct {
	ID       uuid.UUID
	Code     string
	Calendar *calendar.Calendar
}

func (w *worker) court(ctx context.Context, tx pgx.Tx, where string, arg any) (court, error) {
	var c court
	var calCode string
	if err := tx.QueryRow(ctx, `SELECT court_id, code, calendar_code FROM court WHERE `+where, arg).Scan(&c.ID, &c.Code, &calCode); err != nil {
		return c, err
	}
	if w.cfg.Calendars == nil {
		return c, errors.New("casework: no court calendars configured")
	}
	cal, err := w.cfg.Calendars(calCode)
	c.Calendar = cal
	return c, err
}

// actorRoles are the actor's roles in a case: staff and judicial roles of
// the case type that the user holds as workspace roles, directly or
// through a group. (Participant and appearance roles follow from
// case_participation once users are linked to parties.)
func actorRoles(ctx context.Context, tx pgx.Tx, user string, v *engine.Version) ([]string, error) {
	held, err := workspaceRoles(ctx, tx, user)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range v.Def.Roles {
		if (r.Kind == "staff" || r.Kind == "judicial_officer") && slices.Contains(held, r.Code) {
			out = append(out, r.Code)
		}
	}
	return out, nil
}

// loadCase reads and locks a case for an event.
func (w *worker) loadCase(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (*engine.Case, uuid.UUID, uuid.UUID, error) {
	c := &engine.Case{ID: caseID.String(), Records: map[string]map[string]any{}}
	var versionID, courtID uuid.UUID
	var fields []byte
	err := tx.QueryRow(ctx, `SELECT state, revision, fields, case_type_version_id, court_id FROM court_case WHERE case_id = $1 FOR UPDATE`, caseID).
		Scan(&c.State, &c.Revision, &fields, &versionID, &courtID)
	if err != nil {
		return nil, versionID, courtID, err
	}
	if err := json.Unmarshal(fields, &c.Fields); err != nil {
		return nil, versionID, courtID, err
	}
	rows, err := tx.Query(ctx, `SELECT participant_key, role FROM case_participation WHERE case_id = $1 AND until_at IS NULL ORDER BY from_at, participant_key`, caseID)
	if err != nil {
		return nil, versionID, courtID, err
	}
	if c.Participants, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (engine.Participant, error) {
		var p engine.Participant
		return p, r.Scan(&p.ID, &p.Role)
	}); err != nil {
		return nil, versionID, courtID, err
	}
	rows, err = tx.Query(ctx, `SELECT rule, due::text, COALESCE(responsible_role, ''), COALESCE(responsible_participant, '') FROM deadline WHERE case_id = $1 AND status = 'open' ORDER BY due`, caseID)
	if err != nil {
		return nil, versionID, courtID, err
	}
	if c.Deadlines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (engine.OpenDeadline, error) {
		var d engine.OpenDeadline
		var due string
		if err := r.Scan(&d.Rule, &due, &d.Responsible, &d.Participant); err != nil {
			return d, err
		}
		d.Due, err = calendar.ParseDate(due)
		return d, err
	}); err != nil {
		return nil, versionID, courtID, err
	}
	for kind, s := range w.stores {
		recs, err := s.Load(ctx, tx, caseID)
		if err != nil {
			return nil, versionID, courtID, err
		}
		if len(recs) > 0 {
			c.Records[kind] = recs
		}
	}
	return c, versionID, courtID, nil
}

// Result is what a case command returns to its submitter.
type Result struct {
	CaseID     string `json:"caseId"`
	CaseNumber string `json:"caseNumber,omitempty"`
	State      string `json:"state"`
	Revision   int    `json:"revision"`
	Docket     []int  `json:"docket,omitempty"`
}

// rejection turns an engine rejection into the reason the user sees, and
// passes other errors on as failures to retry.
func rejection(err error) (any, string, error) {
	if err == nil {
		return nil, "", nil
	}
	var r *engine.Rejection
	if errors.As(err, &r) {
		return nil, r.Message, nil
	}
	// A deadline rule can run past the court's published calendar.
	// Report this the same way as issuance and manual extensions.
	why, err := uncovered(err)
	return nil, why, err
}

var reCalendar = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// CalendarDir serves court calendars from <dir>/<code>.calendar.yaml, the
// layout of a configuration pack, loading each once.
func CalendarDir(dir string) func(code string) (*calendar.Calendar, error) {
	var mu sync.Mutex
	cache := map[string]*calendar.Calendar{}
	return func(code string) (*calendar.Calendar, error) {
		if !reCalendar.MatchString(code) {
			return nil, fmt.Errorf("casework: calendar code %q", code)
		}
		mu.Lock()
		defer mu.Unlock()
		if c := cache[code]; c != nil {
			return c, nil
		}
		c, err := calendar.Load(filepath.Join(dir, code+".calendar.yaml"))
		if err == nil {
			cache[code] = c
		}
		return c, err
	}
}
