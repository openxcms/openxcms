// Package domain gathers the practice-specific packages for the processes
// that run every practice: the command processor and the simulator.
package domain

import (
	"slices"

	"openxcms/internal/domain/civil"
	"openxcms/internal/domain/criminal"
	"openxcms/internal/domain/guardianship"
	"openxcms/internal/engine"
)

// UseCases is the registry of every practice's named, versioned use cases.
func UseCases() *engine.Registry {
	r, err := engine.NewRegistry(slices.Concat(guardianship.UseCases(), civil.UseCases(), criminal.UseCases())...)
	if err != nil {
		panic(err)
	}
	return r
}
