package engine

import (
	"cel.dev/cel-go/common/functions"
	"cel.dev/cel-go/common/types/ref"
)

// functionsOverload builds a runtime binding for a declared overload.
type functionsOverload struct {
	id     string
	binary func(a, b ref.Val) ref.Val
}

func (f functionsOverload) overload() *functions.Overload {
	return &functions.Overload{Operator: f.id, Binary: f.binary}
}
