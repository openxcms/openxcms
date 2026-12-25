package reports

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// SQL writes the mapping as expressions for the query editor's SQLite
// dialect (ADR 0055), so that a report's query classifies a case as the
// report does. They read court, case_type_version, court_case and deadline
// or filing by table name.
type SQL struct{ *Mapping }

// ExampleSQL is the SQL of the example court's mapping.
func ExampleSQL() SQL { return SQL{example} }

const typeSQL = `case_type_version.case_type_code || ' ' || case_type_version.version`

func (k typeKey) sql() string { return fmt.Sprintf("%s %d", k.Code, k.Version) }

func quoted(values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = "'" + strings.ReplaceAll(v, "'", "''") + "'"
	}
	return strings.Join(out, ", ")
}

// cases writes a CASE with one WHEN for each distinct result.
func cases(subject string, results map[string][]string, first ...string) string {
	var b strings.Builder
	b.WriteString("CASE" + strings.Join(first, ""))
	for _, result := range slices.Sorted(maps.Keys(results)) {
		slices.Sort(results[result])
		fmt.Fprintf(&b, "\n    WHEN %s IN (%s) THEN %s", subject, quoted(slices.Compact(results[result])), quoted([]string{result}))
	}
	return b.String() + " END"
}

// Mapped is true for a case the mapping classifies.
func (s SQL) Mapped() string {
	var keys []string
	for k := range s.types {
		keys = append(keys, k.sql())
	}
	slices.Sort(keys)
	return "court.code IN (" + quoted(s.courts) + ")\n  AND " + typeSQL + " IN (" + quoted(keys) + ")"
}

// Type is a case's category, NODS type or CSP type.
func (s SQL) Type(field string) (string, error) {
	results := map[string][]string{}
	for k, c := range s.types {
		value, ok := map[string]string{"category": c.Category, "type": c.Type, "csp": c.CSP}[field]
		if !ok {
			return "", fmt.Errorf("no classification %q", field)
		}
		results[value] = append(results[value], k.sql())
	}
	return cases(typeSQL, results, "\n    WHEN court.code NOT IN ("+quoted(s.courts)+") THEN NULL"), nil
}

// Status is a case's reporting status, blank when the mapping has no such case.
func (s SQL) Status() (string, error) {
	state, err := s.State("court_case.state")
	return "CASE WHEN " + s.Mapped() + " THEN " + state + " END", err
}

// State is the reporting status of a local state. Two groups of case types
// that give one state different meanings need a rule by case type first.
func (s SQL) State(state string) (string, error) {
	results, seen := map[string][]string{}, map[string]string{}
	for _, group := range s.states {
		for local, code := range group {
			if before, ok := seen[local]; ok && before != code {
				return "", fmt.Errorf("state %q means both %s and %s", local, before, code)
			}
			seen[local] = code
			results[statuses[code]] = append(results[statuses[code]], local)
		}
	}
	return cases(state, results), nil
}

// Decision is true for the event that decides a case of its type.
func (s SQL) Decision(event string) string {
	var keys []string
	for k, c := range s.types {
		if c.Decision != "" {
			keys = append(keys, k.sql()+" "+c.Decision)
		}
	}
	slices.Sort(keys)
	return typeSQL + " || ' ' || " + event + " IN (" + quoted(keys) + ")"
}

// Duty is the report type or NODS item of a deadline's rule.
func (s SQL) Duty(field string) string {
	results := map[string][]string{}
	for rule, d := range s.duties {
		value := d.Type
		if field == "due" {
			value = d.Due
		}
		results[value] = append(results[value], rule)
	}
	return cases("deadline.rule", results)
}

// Rules and Packets are the values that name an oversight duty.
func (s SQL) Rules() string   { return quoted(slices.Sorted(maps.Keys(s.duties))) }
func (s SQL) Packets() string { return quoted(slices.Sorted(maps.Keys(s.packets))) }

// Packet is the report type of a filed packet.
func (s SQL) Packet() string {
	results := map[string][]string{}
	for packet, d := range s.packets {
		results[d.Type] = append(results[d.Type], packet)
	}
	return cases("filing.packet_code", results)
}

// Practice is the name of a case type's practice area.
func (s SQL) Practice() string {
	var b strings.Builder
	b.WriteString("CASE")
	for _, p := range practiceOrder {
		fmt.Fprintf(&b, "\n    WHEN case_type_version.practice_area = '%s' THEN '%s'", p, PracticeLabels[p])
	}
	return b.String() + "\n    ELSE case_type_version.practice_area END"
}

// StandInType is the case type that a generated case's label stands for,
// and the court whose types these are. ok is false for an unmapped label.
func StandInType(label string) (court, code string, version int, ok bool) {
	c := example.demo[label]
	return cmp.Or(example.courts...), c.Code, c.Version, c.Code != ""
}
