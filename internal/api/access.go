package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/queue"
	"openxcms/internal/tracing"
)

// Access on the read path (roadmap step 5, ADR 0028). Every read applies
// the primary's case_disclosure (and filing_disclosure) rule through
// visibleCases and visibleFilings; this file holds what goes beyond a
// yes or no: masking sealed cases in lists, auditing each read of
// restricted material before releasing it, and finding a case by number
// for break-glass access.

// Disclosure levels, as case_disclosure returns them.
const (
	levelOpen         = "open"
	levelConfidential = "confidential"
	levelSealed       = "sealed"
)

// sealedCaption stands for a sealed case's caption wherever the case is
// listed; only an audited read of the case shows it.
const sealedCaption = "Sealed case"

// auditReadType is the command the API enqueues for each read of
// restricted material. Users cannot submit it.
const auditReadType = "audit.read"

// audited reports whether a level needs an audited read.
func audited(level string) bool { return level == levelSealed || level == levelConfidential }

// auditRead records the viewer's read of restricted material by putting an
// audit.read command in the queue database, and reports whether it may be
// released: only once that insert has committed. The processor writes the
// audit entry on the primary. partition is the record's partition key: its
// case, or its filing.
func (s *Server) auditRead(w http.ResponseWriter, r *http.Request, v viewer, partition, targetKey, read, row, level string) bool {
	ctx, span := tracing.Tracer().Start(tracing.FromRequest(r), "audit read")
	defer span.End()
	tb, _ := json.Marshal(map[string]string{targetKey: partition})
	in, _ := json.Marshal(map[string]string{"read": read, "row": row, "level": level})
	_, err := queue.Enqueue(ctx, s.cfg.Queue, queue.Submission{Authority: v.ID, RequestID: "read-" + uuid.NewString(), PartitionKey: partition,
		CorrelationID: correlation(r), TraceParent: tracing.Parent(ctx), Body: queue.Body{Type: auditReadType, Target: tb, Input: in}})
	if err != nil {
		auditFailures.Add(1)
		s.cfg.Log.Error("audited read not recorded", "error", err)
		fail(w, http.StatusServiceUnavailable, "Your access to this restricted record could not be recorded, so it is not shown. Try again.")
		return false
	}
	auditedReads.Add(1)
	return true
}

// caseDisclosure is the viewer's level for a case: hidden, open,
// confidential, or sealed.
func (s *Server) caseDisclosure(ctx context.Context, v viewer, caseID string) (string, error) {
	var level string
	err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT case_disclosure(c.case_id, $1, $2, $3) FROM court_case c WHERE c.case_id::text = $4`,
		append(v.args(), caseID)...).Scan(&level)
	if errors.Is(err, pgx.ErrNoRows) {
		return "hidden", nil
	}
	return level, err
}

// filingDisclosure is the viewer's level for a filing.
func (s *Server) filingDisclosure(ctx context.Context, v viewer, filingID string) (string, error) {
	var level string
	err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT filing_disclosure(f.filing_id, $1, $2, $3) FROM filing f WHERE f.filing_id::text = $4`,
		append(v.args(), filingID)...).Scan(&level)
	if errors.Is(err, pgx.ErrNoRows) {
		return "hidden", nil
	}
	return level, err
}

// onCaseNumber routes break-glass access (access.breakGlass, input
// { caseNumber, reason }) to the case with that number on the write path.
// A user who may not see a case cannot select it, so they name it.
func (s *Server) onCaseNumber(r *http.Request, me string, c wireCommand) (string, any, error) {
	var in struct {
		CaseNumber string `json:"caseNumber"`
	}
	_ = json.Unmarshal(c.Input, &in)
	number := strings.TrimSpace(in.CaseNumber)
	if number == "" {
		if id, err := uuid.Parse(c.Target["list"]); err == nil { // a case already on screen
			return id.String(), map[string]string{"caseId": id.String()}, nil
		}
		return "", nil, errors.New("give the case number")
	}
	if len(number) > 64 {
		return "", nil, errors.New("that is not a case number")
	}
	var caseID string
	switch err := s.cfg.Replica.Pool.QueryRow(r.Context(), `SELECT case_id::text FROM case_number WHERE upper(number) = upper($1)`, number).Scan(&caseID); {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil, errElsewhere
	case err != nil:
		s.cfg.Log.Error("case number lookup failed", "error", err)
		return "", nil, errors.New("the case could not be read; try again")
	}
	return caseID, map[string]string{"caseId": caseID}, nil
}

// mask hides a sealed case's caption in a listing.
func (c *caseRow) mask() {
	c.FullCaption = c.Caption
	if c.Disclosure == levelSealed {
		c.Caption = sealedCaption
	}
}
