// Package webclient supplies the command transport shared by the browser UIs.
package webclient

import (
	"bytes"
	_ "embed"
)

//go:embed commands.js
var commands []byte

// Session is watchSession, the warning before a session ends (ADR 0062).
//
//go:embed session.js
var Session []byte

// SessionStyles style its dialog with the page's own theme colors.
//
//go:embed session.css
var SessionStyles []byte

// WithCommands bundles the shared client into a generated page's script.
func WithCommands(runtime []byte) []byte {
	return bytes.Join([][]byte{commands, Session, runtime}, []byte("\n"))
}

// WithSessionStyles adds the session dialog's styles to a page's own.
func WithSessionStyles(css []byte) []byte {
	return bytes.Join([][]byte{css, SessionStyles}, nil)
}
