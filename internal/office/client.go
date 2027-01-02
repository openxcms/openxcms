package office

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/reader"
)

// A supervised person's own page: their conditions, coming appointments,
// hours, and what they owe, and a check-in. They sign in with their own
// account, which their officer named in the case (clientAccess), and are
// never a member of the agency.

// handleOwnList lists the cases that name the signed-in person's account.
func (s *Server) handleOwnList(w http.ResponseWriter, r *http.Request) {
	var out []record
	err := s.begin(r.Context(), "", reader.User(r), func(tx pgx.Tx) (err error) {
		q := &request{r.Context(), tx, r, Member{UserID: reader.User(r)}}
		out, err = q.rows(`SELECT jsonb_build_object('agency_id', o.office_id, 'agency', o.name, 'case_id', a.matter_id) FROM office_client_access a JOIN office o USING (office_id)
			WHERE a.active AND a.removed_at IS NULL AND o.moved_at IS NULL ORDER BY o.name, a.created_at`)
		return err
	})
	s.answer(w, map[string]any{"supervision": out}, err)
}

type ownHandler func(q *request, matter record) (any, error)

// own runs a handler on the signed-in person's own case.
func (s *Server) own(h ownHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		office, err := uuid.Parse(r.PathValue("office"))
		id, err2 := uuid.Parse(r.PathValue("id"))
		if err != nil || err2 != nil {
			s.answer(w, nil, errMissing)
			return
		}
		var out any
		err = s.begin(r.Context(), office.String(), reader.User(r), func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.Context(), shareOffice, office.String()); err != nil {
				return err
			}
			q := &request{r.Context(), tx, r, Member{UserID: reader.User(r), OfficeID: office.String(), Type: Supervision}}
			m, err := q.row(`SELECT jsonb_build_object('record_id', m.record_id, 'number', m.number, 'status', m.status, 'agency', o.name, 'name', c.name)
				FROM office_client_access a JOIN office_matter m ON m.record_id = a.matter_id JOIN office_contact c ON c.record_id = m.client CROSS JOIN office o
				WHERE a.user_id = $1 AND a.matter_id = $2 AND a.active AND a.removed_at IS NULL AND m.removed_at IS NULL AND o.moved_at IS NULL AND o.kind = 'supervision'`, q.me.UserID, id)
			if err != nil {
				return err
			}
			q.me.Office, q.me.Name = str(m["agency"]), str(m["name"])
			out, err = h(q, m)
			return err
		})
		s.answer(w, out, err)
	}
}

func (s *Server) handleOwn(q *request, m record) (any, error) {
	id, today := str(m["recordId"]), s.today().String()
	st, err := s.standing(q, id)
	if err != nil {
		return nil, err
	}
	p := st["phase"].(phaseNow)
	out := record{"case": m, "today": today, "zone": s.zone().String(), "endsOn": st["endsOn"], "owed": st["owed"], "hours": st["hours"], "phase": p.Phase}
	for name, sql := range map[string]string{
		"requirements": `SELECT jsonb_build_object('record_id', record_id, 'requirement', requirement, 'kind', kind, 'status', status, 'due_on', due_on) FROM office_requirement
			WHERE matter_id = $1 AND removed_at IS NULL AND status IN ('open', 'met') AND $2::date IS NOT NULL ORDER BY due_on NULLS LAST, created_at`,
		"events": `SELECT jsonb_build_object('title', title, 'starts_at', starts_at, 'location', location, 'kind', kind) FROM office_event
			WHERE matter_id = $1 AND shared AND removed_at IS NULL AND starts_at >= $2::date ORDER BY starts_at LIMIT 50`,
		"officers": `SELECT jsonb_build_object('name', o.display_name, 'role', a.role) FROM office_assignment a JOIN office_member o ON o.user_id = a.member
			WHERE a.matter_id = $1 AND a.removed_at IS NULL AND a.to_on IS NULL AND a.role IN ('lead', 'second', 'caseManager') AND $2::date IS NOT NULL ORDER BY a.from_on`,
		"checkIns": `SELECT jsonb_build_object('happened_at', happened_at) FROM office_visit WHERE matter_id = $1 AND check_in IS NOT NULL AND created_by = office_user() AND removed_at IS NULL AND $2::date IS NOT NULL ORDER BY happened_at DESC LIMIT 10`,
	} {
		if out[name], err = q.rows(sql, id, today); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// handleCheckIn records what the person says as a contact in their case.
// Any change or request for help becomes a task for their officer.
func (s *Server) handleCheckIn(q *request, m record) (any, error) {
	var in struct {
		RequestID string `json:"requestId"`
		Moved     bool   `json:"moved"`
		Work      bool   `json:"workChanged"`
		Police    bool   `json:"policeContact"`
		Help      bool   `json:"needsHelp"`
		Message   string `json:"message"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	in.Message = strings.TrimSpace(in.Message)
	if len([]rune(in.Message)) > 2000 {
		return nil, bad("tooLong", "message")
	}
	if (in.Moved || in.Work || in.Police || in.Help) && in.Message == "" {
		return nil, bad("required", "message")
	}
	if m["status"] == "closed" {
		return nil, bad("caseClosed", "")
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil || done {
		return map[string]any{"checkedIn": true}, err
	}
	id := str(m["recordId"])
	said, err := json.Marshal(map[string]any{"moved": in.Moved, "workChanged": in.Work, "policeContact": in.Police, "needsHelp": in.Help, "message": in.Message})
	if err != nil {
		return nil, err
	}
	vals := record{"kind": "electronic", "result": "completed", "happenedAt": s.cfg.Now(), "checkIn": string(said)}
	if in.Message != "" {
		vals["note"] = in.Message
	}
	if _, err := q.insert(q.kindOf("visit"), id, vals, act{requestID: in.RequestID, content: raw}); err != nil {
		return nil, err
	}
	if in.Moved || in.Work || in.Police || in.Help {
		task := map[string]any{"title": "Read the check-in and answer it", "priority": "high", "dueOn": s.today().String()}
		var lead string
		err := q.scan(`SELECT member::text FROM office_assignment WHERE matter_id = $1 AND to_on IS NULL AND removed_at IS NULL ORDER BY role <> 'lead', from_on LIMIT 1`, &lead, id)
		if err == nil {
			task["assignee"] = lead
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if _, _, err := s.create(q, q.kindOf("task"), id, task, act{}); err != nil {
			return nil, err
		}
	}
	return map[string]any{"checkedIn": true}, nil
}
