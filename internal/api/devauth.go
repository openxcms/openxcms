package api

import (
	"context"
	"net/http"
	"time"

	"openxcms/internal/store"
)

// DevSessions authenticates development users by the development server's
// session cookie, checked against active users on the replica. It is for
// OPENXCMS_ENV=DEV only; production uses OIDC (roadmap step 6), and cmd/api
// refuses to start without it outside development.
type DevSessions struct {
	Replica *store.Replica
}

// DevCookie is the development session cookie, shared with cmd/devserver.
const DevCookie = "natcms_dev_user"

func (d DevSessions) User(r *http.Request) string {
	c, err := r.Cookie(DevCookie)
	if err != nil || len(c.Value) > 64 {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var id string
	if err := d.Replica.Pool.QueryRow(ctx, `SELECT user_id::text FROM app_user WHERE user_id::text = $1 AND status = 'active'`, c.Value).Scan(&id); err != nil {
		return ""
	}
	return id
}
