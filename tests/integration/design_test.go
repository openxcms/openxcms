package integration

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// docs/database-model.md, "Validate the design": the schema keeps each
// docket's recording of one submission apart, and each hearing in one
// sitting has its own outcome. (Their commands come with the workspace's
// move onto the real API; this checks the tables can say it.)
func TestValidateTheDesignSchema(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	ctx, db := wp.ctx, wp.primary.Pool
	exec := func(q string, args ...any) error {
		_, err := db.Exec(ctx, q, args...)
		return err
	}
	must := func(q string, args ...any) {
		t.Helper()
		if err := exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	court := "11111111-2222-4333-8444-555555555555"
	ctv, cmd, now := uuid.New(), uuid.New(), time.Now()
	must(`INSERT INTO case_type_version (case_type_version_id, court_id, case_type_code, version, practice_area, effective, digest, definition, published_at, command_id)
		VALUES ($1, $2, 'GC-CONS-ESTATE', 3, 'guardianship_conservatorship', '[2027-01-01,)', repeat('a', 64), '{}', $3, $4)`, ctv, court, now, cmd)
	var cases [2]uuid.UUID
	var events [2]int64
	for i := range cases {
		cases[i] = uuid.New()
		must(`INSERT INTO court_case (case_id, court_id, case_type_version_id, state, revision, opened_at, command_id) VALUES ($1, $2, $3, 'pending', 1, $4, $5)`, cases[i], court, ctv, now, cmd)
		if err := db.QueryRow(ctx, `INSERT INTO case_event (case_id, revision, event_code, to_state, case_type_version_id, actor, occurred_at, outcome, command_id)
			VALUES ($1, 1, 'open', 'pending', $2, 'fictional', $3, '{}', $4) RETURNING case_event_id`, cases[i], ctv, now, cmd).Scan(&events[i]); err != nil {
			t.Fatal(err)
		}
	}

	// One submission reaches two dockets; only one records.
	filing := uuid.New()
	must(`INSERT INTO filing (filing_id, receipt_number, packet_code, caption, filer_name, submitted_by, queue, received_at, command_id) VALUES ($1, 'WEB-20270201-0001', 'GC-PETITION-PACKET', 'Fictional', 'Fictional Filer', $2, 'probate_clerk', $3, $4)`, filing, rosaU, now, uuid.New())
	must(`INSERT INTO docket_entry (case_id, entry_number, text, entered_at, case_event_id, command_id) VALUES ($1, 1, 'Fictional joint filing.', $2, $3, $4)`, cases[0], now, events[0], cmd)
	must(`INSERT INTO filing_recording (filing_id, case_id, attempted_at, result, entry_number, command_id) VALUES ($1, $2, $3, 'recorded', 1, $4)`, filing, cases[0], now, cmd)
	must(`INSERT INTO filing_recording (filing_id, case_id, attempted_at, result, reason, command_id) VALUES ($1, $2, $3, 'refused', 'The case is closed.', $4)`, filing, cases[1], now, cmd)
	if exec(`INSERT INTO filing_recording (filing_id, case_id, attempted_at, result, command_id) VALUES ($1, $2, $3, 'refused', $4)`, filing, cases[1], now.Add(time.Second), cmd) == nil {
		t.Error("a refusal without a reason")
	}
	if exec(`INSERT INTO filing_recording (filing_id, case_id, attempted_at, result, entry_number, command_id) VALUES ($1, $2, $3, 'recorded', 9, $4)`, filing, cases[1], now.Add(time.Second), cmd) == nil {
		t.Error("recorded on a docket entry that does not exist")
	}
	if n := wp.count(t, db, `SELECT count(*) FROM filing_recording WHERE filing_id = $1 AND result = 'recorded'`, filing); n != 1 {
		t.Errorf("%d recorded", n)
	}

	// One sitting decides one case and continues another.
	session := uuid.New()
	must(`INSERT INTO calendar_session (session_id, court_id, starts_at, location, command_id) VALUES ($1, $2, $3, 'Fictional Dept. 9', $4)`, session, court, now, cmd)
	var h [2]uuid.UUID
	for i := range h {
		h[i] = uuid.New()
		must(`INSERT INTO hearing (hearing_id, session_id, case_id, purpose, command_id) VALUES ($1, $2, $3, 'petition', $4)`, h[i], session, cases[i], cmd)
	}
	must(`INSERT INTO hearing_outcome (hearing_id, outcome, case_event_id, recorded_at, command_id) VALUES ($1, 'decided', $2, $3, $4)`, h[0], events[0], now, cmd)
	must(`INSERT INTO hearing_outcome (hearing_id, outcome, note, recorded_at, command_id) VALUES ($1, 'continued', 'Fictional: to a later session.', $2, $3)`, h[1], now, cmd)
	later, next := uuid.New(), uuid.New()
	must(`INSERT INTO calendar_session (session_id, court_id, starts_at, location, command_id) VALUES ($1, $2, $3, 'Fictional Dept. 9', $4)`, later, court, now.AddDate(0, 0, 14), cmd)
	must(`INSERT INTO hearing (hearing_id, session_id, case_id, purpose, continued_from, command_id) VALUES ($1, $2, $3, 'petition', $4, $5)`, next, later, cases[1], h[1], cmd)
	if exec(`INSERT INTO hearing_outcome (hearing_id, outcome, recorded_at, command_id) VALUES ($1, 'vacated', $2, $3)`, h[0], now, cmd) == nil {
		t.Error("a second outcome for one hearing")
	}
	if n := wp.count(t, db, `SELECT count(DISTINCT o.outcome) FROM hearing_outcome o JOIN hearing USING (hearing_id) WHERE session_id = $1`, session); n != 2 {
		t.Errorf("%d outcomes in the sitting", n)
	}
	// The record is append-only where it must be.
	if exec(`UPDATE docket_entry SET text = 'rewritten' WHERE case_id = $1`, cases[0]) == nil || exec(`DELETE FROM case_event WHERE case_id = $1`, cases[0]) == nil {
		t.Error("docket or case event changed in place")
	}
}
