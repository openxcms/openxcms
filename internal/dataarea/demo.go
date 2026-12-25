package dataarea

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Development only. No integration exchanges data with a partner yet, so
// the development service simulates runs: the schedule, the repeats, and
// the log are real, and the outcome, time, and count are made up. The page
// says so wherever it shows them.

// Simulate makes up one attempt, always the same for the same time. About
// one first attempt in eight fails, and a repeat usually succeeds.
func Simulate(id, direction string, due time.Time, attempt int) Result {
	roll := func(what string, n uint32) int {
		h := fnv.New32a()
		fmt.Fprint(h, id, direction, due.Unix(), attempt, what)
		x := h.Sum32() // fnv's low bits barely differ for near inputs
		x ^= x >> 15
		x *= 0x2c1b3c6d
		x ^= x >> 12
		return int(x % n)
	}
	took := time.Duration(8+roll("took", 70)) * time.Second
	odds := 12
	if attempt > 1 {
		odds = 30
	}
	if roll("fails", 100) < odds {
		problem := []string{"unreachable", "timeout", "refused"}[roll("problem", 3)]
		if problem == "timeout" {
			took = 30*time.Second + took
		}
		return Result{Took: took, Problem: problem}
	}
	return Result{Took: took, Records: 5 + roll("records", 60)}
}

type demo struct {
	id, direction string
	party         party
	definition    definition
	schedule      RunSchedule
}

// The case, court and defendant of a criminal count, by the links in
// editor_link.
const ofCount = `
JOIN court_case ON criminal_count.case_id = court_case.case_id
JOIN court ON court_case.court_id = court.court_id
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
LEFT JOIN case_participation ON criminal_count.case_id = case_participation.case_id
  AND criminal_count.defendant = case_participation.participant_key
  AND case_participation.role = 'defendant'
LEFT JOIN party ON case_participation.party_id = party.party_id
LEFT JOIN party_name ON party.party_id = party_name.party_id
  AND party_name.name_type = 'legal'
  AND party_name.valid_during LIKE '%,)'
  AND party_name.recorded_during LIKE '%,)'`

const jailOrders = `SELECT court.code AS court,
  case_number.number AS case_number,
  party_name.full_name AS defendant,
  criminal_count.number AS count,
  criminal_count.statute,
  criminal_count.level,
  criminal_sentence.imposed_on,
  criminal_sentence.jail_days,
  criminal_sentence.jail_stayed,
  criminal_sentence.credit_days,
  criminal_sentence.consecutive_to
FROM criminal_sentence
JOIN criminal_count ON criminal_sentence.case_id = criminal_count.case_id
  AND criminal_sentence.count_key = criminal_count.count_key` + ofCount + `
WHERE criminal_sentence.jail_days > 0
ORDER BY criminal_sentence.imposed_on, case_number.number, criminal_count.number;`

const dispositions = `SELECT court.code AS court,
  case_number.number AS case_number,
  party_name.full_name AS defendant,
  criminal_count.number AS count,
  criminal_count.offense_date,
  criminal_count.original_statute,
  criminal_count.statute,
  criminal_count.level,
  criminal_count.disposition,
  criminal_count.disposed_on,
  criminal_sentence.jail_days,
  criminal_sentence.probation_months,
  criminal_sentence.fine_minor
FROM criminal_count
LEFT JOIN criminal_sentence ON criminal_count.case_id = criminal_sentence.case_id
  AND criminal_count.count_key = criminal_sentence.count_key` + ofCount + `
WHERE criminal_count.disposition IS NOT NULL
ORDER BY criminal_count.disposed_on, case_number.number, criminal_count.number;`

const abstracts = `SELECT court.code AS court,
  case_number.number AS case_number,
  party_name.full_name AS defendant,
  criminal_count.statute,
  criminal_count.level,
  criminal_count.offense_date,
  criminal_count.disposition,
  criminal_count.disposed_on
FROM criminal_count` + ofCount + `
JOIN case_type_version ON court_case.case_type_version_id = case_type_version.case_type_version_id
WHERE criminal_count.disposition IS NOT NULL
  AND case_type_version.case_type_code LIKE 'TR-%'
ORDER BY criminal_count.disposed_on, case_number.number;`

var demos = []demo{
	{"efiling", incoming, party{Organization: "Example E-Filing Provider", Contact: "Integration desk", Email: "integrations@efsp.example.invalid",
		Mechanism: "rest", Endpoint: "https://court.example.invalid/ecf/filings", Auth: "mtls", Credential: "kv/demo/efiling"},
		definition{Process: "filing.submit"}, RunSchedule{Frequency: "hourly", At: "00:15", Retry: true, Attempts: 4, Wait: 5, Backoff: true}},
	{"jail", incoming, party{Organization: "Riverbend County Jail (fictional)", Contact: "Records desk", Email: "records@jail.example.invalid",
		Mechanism: "sftp", Host: "sftp.jail.example.invalid", Port: 22, Path: "/outbound/bookings", Username: "court", Credential: "kv/demo/jail"},
		definition{Process: "custody.booking"}, RunSchedule{Frequency: "daily", At: "05:30", Retry: true, Attempts: 3, Wait: 15}},
	{"jail", outgoing, party{Organization: "Riverbend County Jail (fictional)", Contact: "Records desk", Email: "records@jail.example.invalid",
		Mechanism: "sftp", Host: "sftp.jail.example.invalid", Port: 22, Path: "/inbound/orders", Username: "court", Credential: "kv/demo/jail"},
		definition{Source: "criminal_sentence", SQL: jailOrders}, RunSchedule{Frequency: "hourly", At: "00:45", Retry: true, Attempts: 5, Wait: 2, Backoff: true}},
	{"criminal-history", outgoing, party{Organization: "State Criminal History Repository (fictional)", Contact: "Disposition reporting", Email: "dispositions@repository.example.invalid",
		Mechanism: "sftp", Host: "sftp.repository.example.invalid", Port: 22, Path: "/dispositions", Username: "riverbend", Credential: "kv/demo/criminal-history"},
		definition{Source: "criminal_count", SQL: dispositions}, RunSchedule{Frequency: "daily", At: "19:00", Retry: true, Attempts: 4, Wait: 10, Backoff: true}},
	{"motor-vehicles", outgoing, party{Organization: "Motor Vehicle Agency (fictional)", Contact: "Abstract unit", Email: "abstracts@dmv.example.invalid",
		Mechanism: "link", ExpiresHours: 72},
		definition{Source: "criminal_count", SQL: abstracts}, RunSchedule{Frequency: "daily", At: "18:30", Attempts: 1}},
}

// Demo gives the example integrations a fictional partner, a schedule, and
// two weeks of simulated runs, where nobody has published anything yet.
func Demo(ctx context.Context, pool *pgxpool.Pool, zone *time.Location, now time.Time) error {
	for _, d := range demos {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('integration demo',0))`); err != nil {
				return err
			}
			var used bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM integration_revision WHERE integration_id=$1 AND direction=$2)`, d.id, d.direction).Scan(&used); err != nil {
				return err
			}
			if used {
				// Keep an example's own query current until someone publishes theirs.
				raw, err := json.Marshal(d.definition)
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `INSERT INTO integration_revision
 SELECT integration_id,direction,part,revision+1,$3,changed_by,$4 FROM (SELECT * FROM integration_revision
  WHERE integration_id=$1 AND direction=$2 AND part='definition' ORDER BY revision DESC LIMIT 1) latest
 WHERE changed_by=$5 AND body<>$3::jsonb`, d.id, d.direction, raw, now, noUser)
				return err
			}
			parts := map[string]any{"definition": d.definition, "party": d.party, "schedule": d.schedule}
			start := now.AddDate(0, 0, -14)
			for name, value := range parts {
				raw, err := json.Marshal(value)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO integration_revision VALUES ($1,$2,$3,1,$4,$5,$6)`, d.id, d.direction, name, raw, noUser, start); err != nil {
					return err
				}
			}
			for due := d.schedule.next(start, zone); due.Before(now); due = d.schedule.next(due, zone) {
				at := due
				for attempt := 1; attempt <= d.schedule.Attempts && at.Before(now); attempt++ {
					got := Simulate(d.id, d.direction, due, attempt)
					if _, err := tx.Exec(ctx, `INSERT INTO integration_run VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,true)`,
						d.id, d.direction, due, attempt, at, at.Add(got.Took), got.Problem == "", got.Records, got.Problem); err != nil {
						return err
					}
					if got.Problem == "" {
						break
					}
					at = at.Add(got.Took + d.schedule.pause(attempt))
				}
			}
			return setNext(ctx, tx, d.id, d.direction, d.schedule, now, zone)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// noUser marks what the development service published itself.
const noUser = "00000000-0000-0000-0000-000000000000"
