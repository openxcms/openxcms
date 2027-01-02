// Package roles shares the workspace role configuration with the API.
package roles

import (
	_ "embed"
	"slices"

	"openxcms/internal/uigen"
)

// SystemAdmin is the one role that opens the configuration area (/config/)
// and the data binder (/data/).
const SystemAdmin = "system_admin"

//go:embed clerk.roles.json
var clerk []byte

var workspace = func() *uigen.Roles {
	cfg, err := uigen.ParseRoles(clerk)
	if err != nil {
		panic(err)
	}
	return cfg
}()

// Workspace is the workspace's role file. Treat it as read-only.
func Workspace() *uigen.Roles { return workspace }

// AllowsView applies the union of direct and inherited role grants.
func AllowsView(names []string, view string) bool {
	for _, name := range names {
		if workspace.Roles[name].AllowsView(view) {
			return true
		}
	}
	return false
}

// AllowsField reports whether any of the roles may view a field of a kind
// of record. An empty field asks for the record type itself.
func AllowsField(names []string, object, field string) bool {
	o, ok := workspace.Objects[object]
	for _, name := range names {
		shown := workspace.Roles[name].Objects[object].Fields(o, false)
		if ok && len(shown) > 0 && (field == "" || slices.Contains(shown, field)) {
			return true
		}
	}
	return false
}

// LabelsForView returns the roles eligible for sharing a saved view.
func LabelsForView(view string) map[string]string {
	labels := make(map[string]string)
	for id, role := range workspace.Roles {
		if role.AllowsView(view) {
			labels[id] = role.Label
		}
	}
	return labels
}
