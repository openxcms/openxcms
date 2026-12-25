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
    sumForEach(arrayMap((a,b) -> toUInt64(f.filed_us >= a AND f.filed_us < b), starts, ends)) AS filed,
    sumForEach(arrayMap((a,b) -> toUInt64(ifNull(f.disposed_us >= a AND f.disposed_us < b, 0)), starts, ends)) AS disposed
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
	for _, w := range reports.FlowWindows(now, zone) {
		starts = append(starts, bound(w.Start))
		ends = append(ends, bound(w.End))
	}
	query := fmt.Sprintf(aggregateSQL, "["+strings.Join(starts, ",")+"]", "["+strings.Join(ends, ",")+"]")
	b, err := r.c.post(ctx, query, data.Bytes(), m.FormDataContentType())
	if err != nil {
		return nil, err
	}
	return decodeFlow(b, len(visible))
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
