package devserver

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Tasks a user set aside until a day, as the API keeps them in the court's
// annotation database. Here they last until the server restarts.

type taskPause struct{ until, reason string }

func (p taskPause) mark(row map[string]any) {
	row["paused"], row["pausedUntil"], row["pauseReason"], row["dueGroup"] = true, p.until, p.reason, "Set aside"
}

// pausedLocked is a viewer's pause of a task that still holds today.
func (s *Server) pausedLocked(viewer, id string) (taskPause, bool) {
	p, ok := s.pauses[viewer+"/"+id]
	return p, ok && p.until > s.cfg.Now().In(weekZone).Format(time.DateOnly)
}

func (s *Server) pauseTask(actor user, cmd command) string {
	id := cmd.Target["list"]
	if _, ok := s.tasks.get(id, actor.UserID); !ok {
		return "Only a task you can see can be set aside."
	}
	key := actor.UserID + "/" + id
	if cmd.Type == "task.resume" {
		s.mu.Lock()
		delete(s.pauses, key)
		s.mu.Unlock()
		s.pushPause(actor.UserID, id)
		return ""
	}
	until, _ := cmd.Input["until"].(string)
	reason, _ := cmd.Input["reason"].(string)
	now := s.cfg.Now().In(weekZone)
	day, err := time.Parse(time.DateOnly, until)
	switch {
	case err != nil:
		return "Choose the day the task comes back."
	case day.Format(time.DateOnly) <= now.Format(time.DateOnly):
		return "Choose a day after today."
	case until > now.AddDate(0, 0, 90).Format(time.DateOnly):
		return "A task can be set aside for at most 90 days."
	case utf8.RuneCountInString(reason) > 500:
		return "The reason is limited to 500 characters."
	}
	s.mu.Lock()
	s.pauses[key] = taskPause{until, strings.TrimSpace(reason)}
	s.mu.Unlock()
	s.pushPause(actor.UserID, id)
	return ""
}

func (s *Server) pushPause(viewer, id string) {
	s.push(viewer, map[string]any{"type": "changed", "paths": []string{"/api/v1/queues", "/api/v1/tasks/" + id}})
}
