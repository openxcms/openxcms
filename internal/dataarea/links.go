package dataarea

// reference is a link between two tables that the primary keeps without a
// foreign key. SyncSchema stores it with the foreign keys, marked declared.
type reference struct {
	table, name   string
	columns       []string
	target        string
	targetColumns []string
}

// references are the links no constraint states. A participant key names a
// participant within its case, who may hold several roles there, so a join on
// it can give one row for each role. The public projection's keys are those
// of the court record it copies. References that can name different tables
// (source_id, row_id) or a command are not links.
var references = func() []reference {
	list := []reference{
		{"party_name", "restriction", []string{"restriction_id"}, "disclosure_restriction", []string{"restriction_id"}},
		{"party_address", "restriction", []string{"restriction_id"}, "disclosure_restriction", []string{"restriction_id"}},
		{"criminal_sentence", "consecutive_count", []string{"case_id", "consecutive_to"}, "criminal_count", []string{"case_id", "count_key"}},
		{"public_case", "court_record", []string{"case_id"}, "court_case", []string{"case_id"}},
		{"public_hearing", "court_record", []string{"hearing_id"}, "hearing", []string{"hearing_id"}},
		{"public_party", "court_record", []string{"party_id"}, "party", []string{"party_id"}},
		{"public_docket", "court_record", []string{"case_id", "number"}, "docket_entry", []string{"case_id", "entry_number"}},
	}
	for _, p := range [][2]string{
		{"appearance", "participant_key"}, {"civil_judgment", "creditor"}, {"civil_judgment_debtor", "participant"},
		{"civil_judgment_payment", "paid_by"}, {"civil_service", "defendant"}, {"civil_writ", "against"}, {"case_standing", "participant"},
		{"criminal_count", "defendant"}, {"criminal_excluded_time", "defendant"}, {"deadline", "responsible_participant"}, {"gc_appointment", "protected_person"},
		{"obligation", "payer_key"}, {"party_notice", "participant_key"}, {"service_record", "participant_key"},
	} {
		list = append(list, reference{p[0], "participant", []string{"case_id", p[1]}, "case_participation", []string{"case_id", "participant_key"}})
	}
	return list
}()
