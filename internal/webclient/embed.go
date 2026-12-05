// Package webclient supplies the command transport shared by the browser UIs.
package webclient

import (
	"bytes"
	_ "embed"
)

//go:embed commands.js
var commands []byte

// WithCommands bundles the shared client into a generated page's script.
func WithCommands(runtime []byte) []byte {
	return bytes.Join([][]byte{commands, runtime}, []byte("\n"))
}
