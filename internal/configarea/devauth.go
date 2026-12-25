package configarea

import (
	"context"
	"net/http"
	"time"

	"openxcms/internal/store"
	"openxcms/ui/roles"
)

// DevAdmin signs every visitor in as the development System Admin without
// asking (OPENXCMS_ENV=DEV only). It sets no cookie, so the workspace keeps
// its own user. It reads users and their roles, held directly and through
// groups, from the workspace replica.
type DevAdmin struct {
	Replica *store.Replica
}

const viewerSQL = `SELECT * FROM (SELECT u.user_id::text, u.display_name, u.role_title,
		COALESCE((SELECT array_agg(DISTINCT r ORDER BY r) FROM (
			SELECT role AS r FROM user_role WHERE user_id = u.user_id
			UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = u.user_id) x), '{}') AS roles
	FROM app_user u WHERE u.status = 'active' AND u.kind = 'staff') staff`

// Viewer is the System Admin, while that account is active.
func (d DevAdmin) Viewer(r *http.Request) (Viewer, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var v Viewer
	err := d.Replica.Pool.QueryRow(ctx, viewerSQL+` WHERE $1 = ANY(roles) ORDER BY display_name, user_id LIMIT 1`, roles.SystemAdmin).Scan(&v.UserID, &v.Name, &v.Title, &v.Roles)
	return v, err == nil
}

// Users lists the active staff, for scheduled delivery.
func (d DevAdmin) Users(ctx context.Context) ([]Viewer, error) {
	rows, err := d.Replica.Pool.Query(ctx, viewerSQL+` ORDER BY display_name`)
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
