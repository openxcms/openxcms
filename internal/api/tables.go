package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/ui/roles"
)

// Table rows give the query editor (/data/) the rows of a database table
// that the viewer may read. The editor's SQL runs in the browser over these
// rows, never here: this handler takes only table names from tableRules.
//
// The rules are stricter than a case page. Reading a confidential or sealed
// case is audited one case at a time, which a query over a whole table is
// not, so only rows of cases and filings the viewer reads as open are
// given. A table without a rule gives nothing.

// maxTableRows is the most rows one table gives, as for a report listing.
const maxTableRows = 10000

// tableRule says who may read a table and which of its rows. where is a
// condition on the row t, over the CTEs in openRecords and the viewer's
// arguments ($1 = user ID); empty means no rows at all.
type tableRule struct {
	object, field string // the role right it needs, as in ui/roles; "" for any staff
	where         string
	withheld      []string // columns never given
}

// openRecords are the cases and filings the viewer reads as open, and the
// documents on them that are not marked confidential anywhere.
const openRecords = `WITH open_case AS MATERIALIZED (
	SELECT c.case_id FROM court_case c WHERE case_disclosure(c.case_id, $1, $2, $3) = 'open'),
open_filing AS MATERIALIZED (
	SELECT f.filing_id FROM filing f WHERE filing_disclosure(f.filing_id, $1, $2, $3) = 'open'),
open_document AS NOT MATERIALIZED (
	SELECT document_version_id FROM (
		SELECT document_version_id FROM filing_document WHERE filing_id IN (SELECT filing_id FROM open_filing)
		UNION SELECT document_version_id FROM docket_entry_document WHERE case_id IN (SELECT case_id FROM open_case)
		UNION SELECT document_version_id FROM court_order WHERE case_id IN (SELECT case_id FROM open_case)
		UNION SELECT archival_version_id FROM court_order WHERE case_id IN (SELECT case_id FROM open_case)) d
	WHERE document_version_id IS NOT NULL AND document_version_id NOT IN (
		SELECT document_version_id FROM filing_document WHERE document_version_id IS NOT NULL
			AND (confidential OR filing_id NOT IN (SELECT filing_id FROM open_filing))
		UNION ALL SELECT document_version_id FROM docket_entry_document WHERE case_id NOT IN (SELECT case_id FROM open_case)
		UNION ALL SELECT v FROM court_order, unnest(ARRAY[document_version_id, archival_version_id]) v
			WHERE v IS NOT NULL AND (confidential OR case_id NOT IN (SELECT case_id FROM open_case))))
`

const (
	allRows     = `true`
	ofOpenCase  = `t.case_id IN (SELECT case_id FROM open_case)`
	ofOpenParty = `t.party_id IN (SELECT party_id FROM case_participation WHERE case_id IN (SELECT case_id FROM open_case))`
	mine        = `t.user_id::text = $1`
	myGroups    = `(SELECT group_id FROM user_group WHERE user_id::text = $1)`
	myMessages  = `(t.sender_id::text = $1 OR t.recipient_user_id::text = $1 OR t.recipient_group_id IN ` + myGroups + `)`
)

// tableRules has a rule for every table of the primary's schema, so that a
// migration which adds one must decide who reads it (TestTableRowsCoverTheSchema).
var tableRules = func() map[string]tableRule {
	m := map[string]tableRule{
		// The court, its case types and staff.
		"court":              {where: allRows},
		"case_number_series": {where: allRows},
		"case_type_version":  {where: allRows},
		"app_group":          {where: allRows},
		"group_role":         {where: allRows},
		"workspace_role":     {where: allRows},
		"app_user":           {where: allRows, withheld: []string{"oidc_issuer", "oidc_subject", "email"}},
		"user_role":          {where: mine},
		"user_group":         {where: mine},
		"user_permission":    {where: mine},

		// The viewer's own messages and notices.
		"message":           {where: myMessages},
		"message_reference": {where: `t.message_id IN (SELECT message_id FROM message t WHERE ` + myMessages + `)`},
		"message_read":      {where: mine},
		"user_notice":       {where: mine},

		// Filings and documents.
		"filing":           {object: "court_case", where: `t.filing_id IN (SELECT filing_id FROM open_filing)`},
		"filing_document":  {object: "court_case", where: `t.filing_id IN (SELECT filing_id FROM open_filing) AND NOT t.confidential`},
		"filing_recording": {object: "court_case", where: `t.filing_id IN (SELECT filing_id FROM open_filing) AND ` + ofOpenCase},
		"document_version": {object: "court_case", where: `t.document_version_id IN (SELECT document_version_id FROM open_document)`,
			withheld: []string{"storage_ref", "sha256"}},
		// The case page hides an entry for a confidential document.
		"docket_entry": {object: "docket_entry", where: ofOpenCase + ` AND NOT EXISTS (SELECT FROM docket_entry_document dd JOIN filing_document fd USING (document_version_id)
			WHERE dd.case_id = t.case_id AND dd.entry_number = t.entry_number AND fd.confidential)`},
		"docket_entry_document": {object: "docket_entry",
			where: ofOpenCase + ` AND t.document_version_id IN (SELECT document_version_id FROM open_document)`},
		"court_order": {object: "court_case", where: ofOpenCase + ` AND NOT t.confidential`},

		// Cases. An event's outcome may quote restricted answers.
		"case_event":   {object: "court_case", where: ofOpenCase, withheld: []string{"outcome"}},
		"access_grant": {object: "court_case", where: ofOpenCase + ` AND ` + mine},

		// Parties.
		"party":         {object: "party", where: ofOpenParty},
		"party_name":    {object: "party", field: "name", where: ofOpenParty + ` AND t.restriction_id IS NULL`},
		"party_address": {object: "party", field: "address", where: ofOpenParty + ` AND t.restriction_id IS NULL`},
		"party_notice": {object: "party", field: "address", where: ofOpenCase + ` AND NOT EXISTS (
			SELECT FROM party_name n WHERE n.party_id = t.party_id AND n.restriction_id IS NOT NULL
			UNION ALL SELECT FROM party_address a WHERE a.party_id = t.party_id AND a.restriction_id IS NOT NULL)`},

		// Hearings.
		"calendar_session": {object: "hearing", where: allRows},
		"hearing":          {object: "hearing", where: ofOpenCase},
		"hearing_outcome":  {object: "hearing", where: `t.hearing_id IN (SELECT hearing_id FROM hearing WHERE case_id IN (SELECT case_id FROM open_case))`},

		// Money.
		"ledger_account":     {object: "payment", where: allRows},
		"obligation":         {object: "payment", where: ofOpenCase},
		"payment":            {object: "payment", where: ofOpenCase, withheld: []string{"processor_transaction_id", "card_token", "card_last4", "check_number"}},
		"ledger_transaction": {object: "payment", where: ofOpenCase},
		"ledger_entry":       {object: "payment", where: `t.transaction_id IN (SELECT transaction_id FROM ledger_transaction WHERE case_id IN (SELECT case_id FROM open_case))`},
		"waiver_scope":       {object: "payment", where: `t.order_id IN (SELECT order_id FROM court_order WHERE NOT confidential AND case_id IN (SELECT case_id FROM open_case))`},
	}
	for _, name := range []string{"court_case", "case_caption", "case_number", "case_participation", "appearance", "judicial_assignment",
		"deadline", "task", "disclosure_restriction", "service_record", "gc_appointment",
		"civil_judgment", "civil_judgment_debtor", "civil_judgment_payment", "civil_service", "civil_writ",
		"criminal_count", "criminal_count_change", "criminal_plea", "criminal_sentence", "criminal_arrest", "criminal_excluded_time", "case_standing"} {
		m[name] = tableRule{object: "court_case", where: ofOpenCase}
	}
	m["court_case"] = tableRule{object: "court_case", where: ofOpenCase, withheld: []string{"fields"}} // the same answers as an event's outcome
	// The public projection holds only what the court publishes.
	for _, name := range []string{"public_case", "public_docket", "public_hearing", "public_party"} {
		m[name] = tableRule{where: allRows}
	}
	// The engine's own records and the audit trail give no rows to anyone.
	for _, name := range []string{"audit_entry", "command_receipt", "outbox", "partition_fence", "public_projection_state", "schema_migration", "access_change"} {
		m[name] = tableRule{}
	}
	return m
}()

// allows reports whether roles give any of the table's rows.
func (t tableRule) allows(held []string) bool {
	return t.where != "" && (t.object == "" || roles.AllowsField(held, t.object, t.field))
}

type tableRows struct {
	Rows      []json.RawMessage `json:"rows"`
	Allowed   bool              `json:"allowed"`   // the viewer's roles read this table
	Truncated bool              `json:"truncated"` // it holds more rows than one answer gives
	Withheld  []string          `json:"withheld"`  // columns left out of every row
}

// handleTableRows (GET /table-rows?table=…&table=…) reads the tables in one
// snapshot, so joins between them agree.
func (s *Server) handleTableRows(w http.ResponseWriter, r *http.Request) {
	names := r.URL.Query()["table"]
	if len(names) == 0 || len(names) > len(tableRules) {
		fail(w, http.StatusBadRequest, "name the tables to read")
		return
	}
	for _, name := range names {
		if _, ok := tableRules[name]; !ok {
			fail(w, http.StatusNotFound, "no such table")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if !slices.Contains(v.Roles, roles.SystemAdmin) || !roles.AllowsView(v.Roles, "reports") {
		fail(w, http.StatusForbidden, "table rows are for the System Admin")
		return
	}
	// In development the stand-in's generated cases are read too, as for a
	// report, so a query and the report it starts from cover the same cases.
	var more struct{ Tables map[string]tableRows }
	if s.cfg.Fallback != nil && !s.fallbackJSON(w, r, &more) {
		return
	}
	now := time.Now
	if s.cfg.Now != nil {
		now = s.cfg.Now
	}
	tx, err := s.cfg.Reporting.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	defer tx.Rollback(ctx)
	out := map[string]tableRows{}
	for _, name := range names {
		if _, done := out[name]; done {
			continue
		}
		t, err := readTable(ctx, tx, v, name)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		if t.Allowed {
			t.Rows = append(t.Rows, more.Tables[name].Rows...)
		}
		if t.Truncated = t.Truncated || len(t.Rows) > maxTableRows; t.Truncated {
			t.Rows = t.Rows[:maxTableRows]
		}
		out[name] = t
	}
	// asOf is the court's present time for the query, as a report states it.
	writeJSON(w, http.StatusOK, map[string]any{"asOf": now(), "tables": out})
}

func readTable(ctx context.Context, tx pgx.Tx, v viewer, name string) (tableRows, error) {
	rule := tableRules[name]
	t := tableRows{Rows: []json.RawMessage{}, Allowed: rule.allows(v.Roles), Withheld: append([]string{}, rule.withheld...)}
	if !t.Allowed {
		return t, nil
	}
	rows, err := tx.Query(ctx, openRecords+`SELECT to_jsonb(t) - $4::text[] FROM `+pgx.Identifier{name}.Sanitize()+` t
		WHERE `+rule.where+` LIMIT `+strconv.Itoa(maxTableRows+1), append(v.args(), t.Withheld)...)
	if err != nil {
		return t, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		return t, err
	}
	if t.Truncated = len(found) > maxTableRows; t.Truncated {
		found = found[:maxTableRows]
	}
	t.Rows = append(t.Rows, found...)
	return t, nil
}

// TableNames lists the tables that have a rule.
func TableNames() []string {
	names := make([]string, 0, len(tableRules))
	for name := range tableRules {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
