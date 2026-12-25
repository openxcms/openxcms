package olap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"strings"
	"time"

	"openxcms/internal/reports"
)

// The external table exists for this request only. A missing or changed
// revision yields an unmatched row. ALL preserves duplicates so that even
// a malformed snapshot cannot silently inflate a dashboard.
const aggregateSQL = `
WITH %s AS starts, %s AS ends
SELECT f.practice AS practice, count() AS cases,
    %s
FROM visible AS v
LEFT ALL JOIN case_flow_v1 AS f ON v.case_id = f.case_id AND v.revision = f.revision
GROUP BY f.practice FORMAT JSONEachRow`

// PostgreSQL stores instants to microseconds. Round each exclusive upper
// and inclusive lower bound up to the first representable instant.
func bound(t time.Time) string {
	us := t.UnixMicro()
	if t.Nanosecond()%1000 != 0 {
		us++
	}
	return "toInt64(" + strconv.FormatInt(us, 10) + ")"
}

var ErrIncomplete = errors.New("ClickHouse snapshot does not cover the visible case revisions")

// Flow receives the IDs authorized in the same PostgreSQL snapshot used
// for fallback. No identifiers, SQL or credentials come from the browser.
func (r *Reader) Flow(ctx context.Context, visible map[string]int, now time.Time, zone *time.Location) (reports.Flow, error) {
	return r.caseCounts(ctx, visible, now, zone, false)
}

func (r *Reader) Cohorts(ctx context.Context, visible map[string]int, now time.Time, zone *time.Location) (reports.Flow, error) {
	return r.caseCounts(ctx, visible, now, zone, true)
}

func (r *Reader) caseCounts(ctx context.Context, visible map[string]int, now time.Time, zone *time.Location, cohort bool) (reports.Flow, error) {
	windows := reports.FlowWindows(now, zone)
	const filed = "f.filed_us >= a AND f.filed_us < b"
	disposed := "f.disposed_us >= a AND f.disposed_us < b"
	if cohort {
		windows = reports.CohortWindows(now, zone)
		disposed = filed + " AND f.disposed_us < " + bound(windows[12].End)
	}
	measures := fmt.Sprintf(`sumForEach(arrayMap((a,b) -> toUInt64(%s), starts, ends)) AS filed,
    sumForEach(arrayMap((a,b) -> toUInt64(ifNull(%s, 0)), starts, ends)) AS disposed`, filed, disposed)
	b, err := r.aggregate(ctx, visible, windows[:], measures)
	if err != nil {
		return nil, err
	}
	flow, err := decodeFlow(b, len(visible))
	if err != nil {
		return nil, err
	}
	if cohort {
		for _, cells := range flow {
			var sum reports.Counts
			for _, c := range cells[:12] {
				if c.Disposed > c.Filed {
					return nil, ErrIncomplete
				}
				sum.Filed += c.Filed
				sum.Disposed += c.Disposed
			}
			if sum != cells[12] {
				return nil, ErrIncomplete
			}
		}
	}
	return flow, nil
}

func (r *Reader) aggregate(ctx context.Context, visible map[string]int, windows []reports.Window, measures string) ([]byte, error) {
	var data bytes.Buffer
	m := multipart.NewWriter(&data)
	part, err := m.CreateFormFile("visible", "visible.tsv")
	if err != nil {
		return nil, err
	}
	for id, revision := range visible {
		if revision <= 0 || strings.ContainsAny(id, "\r\n\t\\") {
			return nil, ErrIncomplete
		}
		fmt.Fprintf(part, "%s\t%d\n", id, revision)
	}
	if err = m.Close(); err != nil {
		return nil, err
	}
	var starts, ends []string
	for _, w := range windows {
		starts = append(starts, bound(w.Start))
		ends = append(ends, bound(w.End))
	}
	query := fmt.Sprintf(aggregateSQL, "["+strings.Join(starts, ",")+"]", "["+strings.Join(ends, ",")+"]", measures)
	return r.c.post(ctx, query, data.Bytes(), m.FormDataContentType())
}

func decodeFlow(b []byte, expected int) (reports.Flow, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	flow := reports.Flow{}
	total := 0
	for {
		var row struct {
			Practice        string
			Cases           json.Number
			Filed, Disposed []json.Number
		}
		err := dec.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("invalid ClickHouse result")
		}
		cells, duplicate := flow[row.Practice]
		n, err := row.Cases.Int64()
		if row.Practice == "" || duplicate || err != nil || n <= 0 || n > int64(expected-total) ||
			len(row.Filed) != len(cells) || len(row.Disposed) != len(cells) {
			return nil, ErrIncomplete
		}
		total += int(n)
		for i := range cells {
			f, ef := row.Filed[i].Int64()
			d, ed := row.Disposed[i].Int64()
			if ef != nil || ed != nil || f < 0 || d < 0 || f > n || d > n {
				return nil, ErrIncomplete
			}
			cells[i] = reports.Counts{Filed: int(f), Disposed: int(d)}
		}
		flow[row.Practice] = cells
	}
	if total != expected {
		return nil, ErrIncomplete
	}
	return flow, nil
}

// Calendar counts settings inside each visible case, preserving cases with
// no settings in the coverage check. No hearing identifiers leave PostgreSQL.
func (r *Reader) Calendar(ctx context.Context, id string, visible map[string]int, now time.Time, zone *time.Location) (reports.Calendar, error) {
	if !reports.CalendarReport(id) {
		return nil, ErrIncomplete
	}
	windows := reports.CalendarWindows(id, now, zone)
	const measure = `sumForEach(arrayMap((a,b) -> toUInt64(%s((t,s) -> t >= a AND t < b AND %s, f.hearing_us, f.hearing_status)), starts, ends)) AS %s`
	fields := []string{"sum(length(f.hearing_us)) AS settings"}
	if id == "hearingDemand" {
		fields = append(fields,
			fmt.Sprintf(measure, "arrayCount", "s = 'scheduled'", "scheduled"),
			fmt.Sprintf(measure, "arrayExists", "s = 'scheduled'", "distinct_cases"))
	} else {
		fields = append(fields,
			fmt.Sprintf(measure, "arrayCount", "(s = 'held' OR s = 'decided')", "held"),
			fmt.Sprintf(measure, "arrayCount", "s = 'continued'", "continued"),
			fmt.Sprintf(measure, "arrayCount", "s = 'vacated'", "vacated"))
	}
	b, err := r.aggregate(ctx, visible, windows, strings.Join(fields, ", "))
	if err != nil {
		return nil, err
	}
	return decodeCalendar(b, len(visible), len(windows), id == "hearingDemand")
}

func decodeCalendar(b []byte, expected, periods int, demand bool) (reports.Calendar, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	out := reports.Calendar{}
	for {
		var row struct {
			Practice                            string
			Cases, Settings                     json.Number
			Held, Continued, Vacated, Scheduled []json.Number
			Distinct                            []json.Number `json:"distinct_cases"`
		}
		if err := dec.Decode(&row); err == io.EOF {
			break
		} else if err != nil {
			return nil, ErrIncomplete
		}
		cases, err := row.Cases.Int64()
		left, e := row.Settings.Int64()
		if row.Practice == "" || out[row.Practice] != nil || err != nil || cases <= 0 || cases > int64(expected) || e != nil || left < 0 {
			return nil, ErrIncomplete
		}
		expected -= int(cases)
		cells := make([]reports.Settings, periods)
		for i := range cells {
			c := &cells[i]
			take := func(values []json.Number, dst *int) bool {
				if len(values) != periods {
					return false
				}
				n, err := values[i].Int64()
				if err != nil || n < 0 || n > left {
					return false
				}
				*dst = int(n)
				left -= n
				return true
			}
			if demand {
				if !take(row.Scheduled, &c.Scheduled) || len(row.Distinct) != periods {
					return nil, ErrIncomplete
				}
				n, err := row.Distinct[i].Int64()
				if err != nil || n < 0 || n > cases || n > int64(c.Scheduled) || (n == 0) != (c.Scheduled == 0) {
					return nil, ErrIncomplete
				}
				c.Cases = int(n)
			} else if !take(row.Held, &c.Held) || !take(row.Continued, &c.Continued) || !take(row.Vacated, &c.Vacated) {
				return nil, ErrIncomplete
			}
		}
		out[row.Practice] = cells
	}
	if expected != 0 {
		return nil, ErrIncomplete
	}
	return out, nil
}
