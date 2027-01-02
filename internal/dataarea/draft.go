package dataarea

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/configarea"
)

const maxDraftQueries = 20

// draft is what a user has not saved yet: the definition's own query, then
// the others open beside it. Base is the revision they started from.
type draft struct {
	Base     int          `json:"base"`
	Template string       `json:"template"`
	Active   int          `json:"active"`
	Queries  []draftQuery `json:"queries"`
}

type draftQuery struct {
	Name string `json:"name"`
	SQL  string `json:"sql"`
}

func (d draft) valid() bool {
	if d.Base < 0 || len(d.Template) > 200 || len(d.Queries) == 0 || len(d.Queries) > maxDraftQueries || d.Active < 0 || d.Active >= len(d.Queries) {
		return false
	}
	for _, q := range d.Queries {
		if len(q.Name) > 400 || utf8.RuneCountInString(q.SQL) > maxSQL || (strings.TrimSpace(q.SQL) != "" && !isQuery(q.SQL)) {
			return false
		}
	}
	return true
}

// draft gives the viewer's own draft of a definition, or null.
func (s *Server) draft(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	var body []byte
	err := s.pool.QueryRow(r.Context(), `SELECT body FROM editor_draft WHERE owner_id=$1 AND definition=$2`,
		v.UserID, r.URL.Query().Get("key")).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		body, err = []byte("null"), nil
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Write(body)
}

// saveDraft replaces the viewer's own draft, or deletes it for a null body.
func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDraftQueries*(maxSQL*2+1024)))
	dec.DisallowUnknownFields()
	var in struct {
		Key  string `json:"key"`
		Body *draft `json:"body"`
	}
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Key == "" || len(in.Key) > 200 || (in.Body != nil && !in.Body.valid()) {
		w.WriteHeader(400)
		return
	}
	var err error
	if in.Body == nil {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM editor_draft WHERE owner_id=$1 AND definition=$2`, v.UserID, in.Key)
	} else {
		_, err = s.pool.Exec(r.Context(), `INSERT INTO editor_draft(owner_id,definition,body) VALUES($1,$2,$3)
 ON CONFLICT(owner_id,definition) DO UPDATE SET body=excluded.body, changed_at=now()`, v.UserID, in.Key, in.Body)
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Write([]byte("true"))
}
