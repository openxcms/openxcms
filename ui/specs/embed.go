// Package specs shares the workspace's UI spec with the services that
// enforce its roles.
package specs

import (
	_ "embed"

	"openxcms/internal/uigen"
)

//go:embed clerk.ui.yaml
var clerk []byte

// Workspace is the workspace's UI spec. Treat it as read-only.
var Workspace = func() *uigen.Spec {
	s, err := uigen.Parse(clerk)
	if err != nil {
		panic(err)
	}
	return s
}()
