package api

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/domain/standing"
)

// SearchAddresses is the right to find a party by address. Each court
// decides which role holds it (docs/requirements/ui.md, UI-48).
const SearchAddresses = "search_addresses"

// AddressQuery tells whether a search reads as an address: a number and a
// street, long enough not to list everyone on the street by accident.
func AddressQuery(q string) bool {
	digit, letters := false, 0
	for _, r := range q {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case r != ' ' && r != ',' && r != '.':
			letters++
		}
	}
	return digit && letters >= 3
}

// searchAddresses finds parties by their current address. An address can
// lead someone to a person in danger, so it leaves out whoever is in a case
// that is not open to this reader's role without restriction, in any case
// that has or had a protection order, and whoever shares a name with such a
// person, whose records may never have been linked. Nothing says that
// someone was left out.
func (s *Server) searchAddresses(ctx context.Context, v viewer, q string) ([]searchResult, error) {
	out := []searchResult{}
	if !v.staff() || !AddressQuery(q) {
		return out, nil
	}
	if ok, err := s.permitted(ctx, v.ID, SearchAddresses); err != nil || !ok {
		return out, err
	}
	held, err := access.Of(ctx, s.cfg.Replica.Pool, v.ID)
	if err != nil {
		return nil, err
	}
	if _, may := held.Redact("party", map[string]any{"address": ""})["address"]; !may {
		return out, nil
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `WITH found AS (
			SELECT a.party_id, pn.full_name FROM party_address_current a
			JOIN party_name_current pn ON pn.party_id = a.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
			WHERE upper_inf(a.valid_during) AND a.restriction_id IS NULL
				AND (SELECT bool_and(lower(a.address) ~ p) FROM unnest($4::text[]) p))
		SELECT DISTINCT ON (f.full_name, f.party_id) f.party_id::text, f.full_name, COALESCE(n.number, ''), c.case_id::text
		FROM found f JOIN case_participation p ON p.party_id = f.party_id JOIN court_case c ON c.case_id = p.case_id
			LEFT JOIN case_number n ON n.case_id = c.case_id
		WHERE NOT EXISTS (
			SELECT 1 FROM party_name same JOIN case_participation o ON o.party_id = same.party_id
			WHERE same.name_type = 'legal' AND lower(same.full_name) = lower(f.full_name)
				AND (case_disclosure(o.case_id, $1, $2, $3) <> 'open'
					OR EXISTS (SELECT 1 FROM case_standing st WHERE st.case_id = o.case_id AND st.kind = $6)))
		ORDER BY f.full_name, f.party_id, c.opened_at DESC LIMIT $5`, append(v.args(), wordsPattern(strings.NewReplacer(",", " ", ".", " ").Replace(q)), searchLimit, standing.ProtectionOrder)...)
	if err != nil {
		return nil, err
	}
	err = forRows(rows, func(r pgx.Rows) error {
		hit := searchResult{Kind: "party", KindLabel: "Party", Icon: "person"}
		if err := r.Scan(&hit.ID, &hit.Title, &hit.Subtitle, &hit.CaseID); err != nil {
			return err
		}
		out = append(out, hit)
		return nil
	})
	return out, err
}
