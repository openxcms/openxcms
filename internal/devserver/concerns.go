package devserver

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"openxcms/internal/domain"
	"openxcms/internal/forms"
)

// What a filed form's figures show its reviewer, and what a reviewer
// cleared, as the API gives it (internal/api/concerns.go). Here it lasts
// until the server restarts.

type clearedConcern struct {
	reason, by string
	at         time.Time
}

// addConcernsLocked adds a filing's concerns to its task.
func (s *Server) addConcernsLocked(fl *filing, d map[string]any) {
	open, cleared := []map[string]any{}, []map[string]any{}
	for _, f := range fl.Sub.Forms {
		if !slices.Contains(domain.ConcernForms(), f.Code) {
			continue
		}
		for _, c := range domain.Concerns(f.Code, forms.Texts(f.Values), nil) {
			row := map[string]any{"code": c.Code, "text": c.Text}
			if n, ok := s.cleared[fl.TaskID+"/"+c.Code]; ok {
				row["reason"], row["by"], row["at"] = n.reason, n.by, n.at
				cleared = append(cleared, row)
			} else {
				open = append(open, row)
			}
		}
	}
	d["concerns"], d["clearedConcerns"], d["hasConcerns"] = open, cleared, len(open) > 0
}

func (s *Server) clearConcern(actor user, cmd command) string {
	id := cmd.Target["list"]
	code, _ := cmd.Input["concern"].(string)
	reason, _ := cmd.Input["reason"].(string)
	reason = strings.TrimSpace(reason)
	switch _, ok := s.tasks.get(id, actor.UserID); {
	case !ok:
		return "Only a filing you can see can be reviewed."
	case code == "":
		return "Choose what to clear."
	case reason == "":
		return "Say why it is cleared."
	case utf8.RuneCountInString(reason) > 500:
		return "The reason is limited to 500 characters."
	}
	s.mu.Lock()
	if fl, ok := s.filingByTask[id]; ok && fl.By == actor.UserID {
		s.mu.Unlock()
		return "Someone else reviews a filing you submitted."
	}
	s.cleared[id+"/"+code] = clearedConcern{reason, actor.DisplayName, s.cfg.Now()}
	fl := s.filingByTask[id]
	s.mu.Unlock()
	if fl != nil {
		s.pushQueueChange(fl, true) // everyone who has the filing open
	}
	return ""
}
