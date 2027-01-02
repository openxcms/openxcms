// Package publicview keeps the public projection (ADR 0016, ADR 0028): the
// public_* tables on the primary that hold only what the court's
// publication policy discloses. The command processor rewrites a case's
// rows in the transaction of every change to the case, so a seal or an
// expungement leaves the projection when it commits, and the public API,
// reading the replica, never reads anything but these tables.
package publicview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"

	"openxcms/internal/processor"
)

// Policy is the court's publication policy: configuration in the state's
// pack, not code. A case is public when its practice area is listed, it was
// not opened from a confidential filing, it has a case number, and no seal
// or expungement is in effect.
type Policy struct {
	// Practices are the practice areas whose cases are public, such as
	// criminal, civil, and probate.
	Practices []string `yaml:"practices" json:"practices"`
	// County is shown on the court's public records, if the court gives one.
	County string `yaml:"county" json:"county"`
}

// DefaultPolicy is the fictional pilot court's policy: family,
// guardianship, and juvenile records stay confidential (as
// devdata.DefaultPublicPolicy).
var DefaultPolicy = Policy{Practices: []string{"criminal", "civil", "probate"}}

var practices = []string{"criminal", "civil", "family", "probate", "guardianship_conservatorship"}

// Load reads a policy file (YAML).
func Load(path string) (Policy, error) {
	var p Policy
	b, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("%s: %w", path, err)
	}
	return p, p.Validate()
}

// Validate checks the policy's practice areas.
func (p Policy) Validate() error {
	for _, x := range p.Practices {
		if !slices.Contains(practices, x) {
			return fmt.Errorf("public policy: unknown practice area %q (want one of %s)", x, strings.Join(practices, ", "))
		}
	}
	if utf8.RuneCountInString(p.County) > 100 {
		return fmt.Errorf("public policy: county is limited to 100 characters")
	}
	return nil
}

// Digest identifies the policy, so a changed policy rebuilds the projection.
func (p Policy) Digest() string {
	ps := slices.Clone(p.Practices)
	slices.Sort(ps)
	h := sha256.Sum256([]byte(strings.Join(ps, ",") + "\x00" + p.County))
	return hex.EncodeToString(h[:])
}

// Project is the processor's hook (processor.Processor.Project): it
// rewrites the projection of each case a command changed.
func (p Policy) Project(ctx context.Context, tx pgx.Tx, rows []processor.Row) error {
	seen := map[uuid.UUID]bool{}
	for _, r := range rows {
		id, err := caseOf(ctx, tx, r)
		if err != nil {
			return err
		}
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		if err := p.Refresh(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// caseOf finds the case a changed row belongs to, if any.
func caseOf(ctx context.Context, tx pgx.Tx, r processor.Row) (uuid.UUID, error) {
	var id uuid.UUID
	var err error
	switch r.Table {
	case "court_case":
		return uuid.Parse(r.Row)
	case "hearing":
		err = tx.QueryRow(ctx, `SELECT case_id FROM hearing WHERE hearing_id = as_id($1)`, r.Row).Scan(&id)
	case "filing": // a filing's case, once accepting it opened one
		err = tx.QueryRow(ctx, `SELECT case_id FROM court_case WHERE filing_id = as_id($1)`, r.Row).Scan(&id)
	default:
		return uuid.Nil, nil
	}
	if err == pgx.ErrNoRows {
		return uuid.Nil, nil
	}
	return id, err
}

// Refresh rewrites one case's public rows: removed, then written again
// only if the policy publishes the case as it is now.
func (p Policy) Refresh(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM public_case WHERE case_id = $1`, caseID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO public_case (case_id, number, caption, type, status, filed, county, judge, words)
		SELECT c.case_id, n.number, cap.caption, t.definition->'caseType'->>'title',
			COALESCE((SELECT s->>'name' FROM jsonb_array_elements(t.definition->'states') s WHERE s->>'code' = c.state), c.state),
			(COALESCE(f.received_at, c.opened_at) AT TIME ZONE ct.time_zone)::date, $3,
			COALESCE((SELECT u.display_name FROM judicial_assignment a JOIN app_user u ON u.user_id=a.judge_id
                WHERE a.case_id=c.case_id AND a.until_at IS NULL), ''),
			lower(cap.caption || ' ' || n.number || COALESCE((SELECT ' ' || string_agg(c.fields->>(fd->>'code'), ' ')
				FROM jsonb_array_elements(CASE jsonb_typeof(t.definition->'fields') WHEN 'array' THEN t.definition->'fields' ELSE '[]' END) fd
				WHERE fd->>'publicSearch' = 'true'), ''))
		FROM court_case c
		JOIN court ct USING (court_id)
		JOIN case_type_version t USING (case_type_version_id)
		JOIN case_number n ON n.case_id = c.case_id
		JOIN case_caption_current cap ON cap.case_id = c.case_id AND upper_inf(cap.valid_during)
		LEFT JOIN filing f ON f.filing_id = c.filing_id
		WHERE c.case_id = $1 AND t.practice_area = ANY($2)
			AND NOT COALESCE(f.confidential, false)
			AND NOT EXISTS (SELECT 1 FROM disclosure_restriction r WHERE r.case_id = c.case_id AND r.target = 'case'
				AND r.kind IN ('seal', 'expunge') AND r.ended_event_id IS NULL)`, caseID, p.Practices, p.County)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	// Parties under their current legal or organization name; a name kept
	// under a restriction of its own is never published.
	if _, err := tx.Exec(ctx, `INSERT INTO public_party (case_id, party_id, name, role)
		SELECT DISTINCT p.case_id, p.party_id, nm.full_name, initcap(replace(p.role, '_', ' '))
		FROM case_participation p
		JOIN LATERAL (SELECT full_name, restriction_id FROM party_name_current pn WHERE pn.party_id = p.party_id
			AND pn.name_type IN ('legal', 'organization') AND upper_inf(pn.valid_during) ORDER BY lower(pn.valid_during) DESC LIMIT 1) nm ON true
		WHERE p.case_id = $1 AND p.until_at IS NULL AND nm.restriction_id IS NULL`, caseID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public_hearing (hearing_id, case_id, type, starts_at, time_zone, courtroom, judge, status)
		SELECT h.hearing_id, h.case_id, h.purpose, cs.starts_at, ct.time_zone, cs.location, COALESCE(u.display_name, ''),
			CASE COALESCE(o.outcome, '') WHEN '' THEN 'Scheduled' ELSE initcap(o.outcome) END
		FROM hearing h JOIN calendar_session cs USING (session_id) JOIN court ct ON ct.court_id = cs.court_id
		LEFT JOIN app_user u ON u.user_id = cs.judicial_officer LEFT JOIN hearing_outcome o USING (hearing_id)
		WHERE h.case_id = $1`, caseID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public_docket (case_id, number, entered, text)
		SELECT d.case_id, d.entry_number, COALESCE(d.filed_on, (d.entered_at AT TIME ZONE ct.time_zone)::date), d.text
		FROM docket_entry d JOIN court_case c USING (case_id) JOIN court ct USING (court_id) WHERE d.case_id = $1`, caseID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE public_case SET words = words || ' ' || COALESCE((SELECT lower(string_agg(name, ' ')) FROM public_party WHERE case_id = $1), '')
		WHERE case_id = $1`, caseID)
	return err
}

// Rebuild writes the whole projection again under the policy, if it was
// built under another (or never), and records the policy's digest. The
// processor runs it at start-up.
func (p Policy) Rebuild(ctx context.Context, db interface {
	Begin(context.Context) (pgx.Tx, error)
}, now time.Time) (rebuilt bool, err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var digest string
	switch err := tx.QueryRow(ctx, `SELECT policy_digest FROM public_projection_state FOR UPDATE`).Scan(&digest); {
	case err == pgx.ErrNoRows:
	case err != nil:
		return false, err
	}
	if digest == p.Digest() {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM public_case`); err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, `SELECT case_id FROM court_case`)
	if err != nil {
		return false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if err := p.Refresh(ctx, tx, id); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public_projection_state (policy_digest, built_at) VALUES ($1, $2)
		ON CONFLICT (only_row) DO UPDATE SET policy_digest = EXCLUDED.policy_digest, built_at = EXCLUDED.built_at`, p.Digest(), now); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
