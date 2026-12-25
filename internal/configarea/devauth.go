package configarea

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/store"
)

// DevCookie is the configuration area's development sign-in. The
// workspace's (natcms_dev_user) is scoped to /workspace/, so the area has
// its own, scoped to its base.
const DevCookie = "openxcms_config_dev_user"

// DevAuth signs in development users by choosing one (OPENXCMS_ENV=DEV
// only), as the workspace's user switcher does. It reads users and their
// roles, held directly and through groups, from the workspace replica.
type DevAuth struct {
	Replica    *store.Replica
	CookieName string // defaults to DevCookie, or the workspace cookie for /data/
	Base       string // the cookie's path, such as /config
}

const viewerSQL = `SELECT u.user_id::text, u.display_name, u.role_title,
		COALESCE((SELECT array_agg(DISTINCT r ORDER BY r) FROM (
			SELECT role AS r FROM user_role WHERE user_id = u.user_id
			UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = u.user_id) x), '{}')
	FROM app_user u WHERE u.status = 'active' AND u.kind = 'staff'`

// Viewer is the signed-in staff member: active, and not an outside user.
func (d DevAuth) Viewer(r *http.Request) (Viewer, bool) {
	c, err := r.Cookie(d.cookieName())
	if err != nil {
		return Viewer{}, false
	}
	if _, err := uuid.Parse(c.Value); err != nil {
		return Viewer{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var v Viewer
	if err := d.Replica.Pool.QueryRow(ctx, viewerSQL+` AND u.user_id = $1`, c.Value).Scan(&v.UserID, &v.Name, &v.Title, &v.Roles); err != nil {
		return Viewer{}, false
	}
	return v, true
}

// Users lists the development staff users, for the switcher.
func (d DevAuth) Users(ctx context.Context) ([]Viewer, error) {
	rows, err := d.Replica.Pool.Query(ctx, viewerSQL+` ORDER BY u.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Viewer{}
	for rows.Next() {
		var v Viewer
		if err := rows.Scan(&v.UserID, &v.Name, &v.Title, &v.Roles); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SignIn signs in as a development staff user.
func (d DevAuth) SignIn(w http.ResponseWriter, r *http.Request, userID string) bool {
	if _, err := uuid.Parse(userID); err != nil {
		return false
	}
	var ok bool
	if err := d.Replica.Pool.QueryRow(r.Context(), `SELECT EXISTS (`+viewerSQL+` AND u.user_id = $1)`, userID).Scan(&ok); err != nil || !ok {
		return false
	}
	d.cookie(w, r, userID, int(SessionTTL/time.Second))
	return true
}

// SignOut ends the development sign-in.
func (d DevAuth) SignOut(w http.ResponseWriter, r *http.Request) { d.cookie(w, r, "", -1) }

func (d DevAuth) cookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: d.cookieName(), Value: value, Path: d.Base + "/", MaxAge: maxAge, HttpOnly: true,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
}

func (d DevAuth) cookieName() string {
	if d.CookieName != "" {
		return d.CookieName
	}
	return DevCookie
}
