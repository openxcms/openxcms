package engine

import (
	"fmt"
	"regexp"
	"time"

	"openxcms/internal/calendar"
)

// UseCase is a named, versioned Go use case a definition calls with an
// invoke effect, for behavior an expression cannot express, such as
// guardianship.CreateAppointment. It decides; it does not write. The
// records it returns are kept by the caller: in memory by the simulator,
// in practice tables by the processor.
type UseCase interface {
	Name() string // such as guardianship.CreateAppointment
	Version() int
	Run(in UseCaseInput) (UseCaseResult, error)
}

// UseCaseInput is what a use case sees.
type UseCaseInput struct {
	Case  *Case // nil for an event that creates the case
	Input map[string]any
	Actor Actor
	Now   time.Time
	Today calendar.Date
}

// UseCaseResult is a use case's decision: a rejection for the user, or the
// records it creates or changes.
type UseCaseResult struct {
	Reject  string
	Records []Record
}

// Record is a practice-specific record, such as an appointment, keyed by
// kind (such as guardianship.appointment) and its own ID.
type Record struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Value any    `json:"value"`
}

// Registry holds the use cases a deployment provides.
type Registry struct {
	m map[string]UseCase
}

var reUseCase = regexp.MustCompile(`^[a-z]+\.[A-Z][A-Za-z0-9]*$`)

// NewRegistry registers use cases; a name and version may appear once.
func NewRegistry(ucs ...UseCase) (*Registry, error) {
	r := &Registry{m: map[string]UseCase{}}
	for _, u := range ucs {
		if !reUseCase.MatchString(u.Name()) || u.Version() < 1 {
			return nil, fmt.Errorf("engine: use case %q v%d is not well named", u.Name(), u.Version())
		}
		k := fmt.Sprintf("%s@%d", u.Name(), u.Version())
		if r.m[k] != nil {
			return nil, fmt.Errorf("engine: use case %s registered twice", k)
		}
		r.m[k] = u
	}
	return r, nil
}

func (r *Registry) get(name string, version int) UseCase {
	if r == nil {
		return nil
	}
	return r.m[fmt.Sprintf("%s@%d", name, version)]
}
