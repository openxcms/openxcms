// Package roles shares the workspace role configuration with the API.
package roles

import (
	_ "embed"

	"openxcms/internal/uigen"
)

//go:embed clerk.roles.json
var clerk []byte

var workspace = func() *uigen.Roles {
	cfg, err := uigen.ParseRoles(clerk)
	if err != nil {
		panic(err)
	}
	return cfg
}()

// AllowsView applies the union of direct and inherited role grants.
func AllowsView(names []string, view string) bool {
	for _, name := range names {
		if workspace.Roles[name].AllowsView(view) {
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
