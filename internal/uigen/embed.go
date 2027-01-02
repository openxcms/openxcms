package uigen

import (
	_ "embed"
	"openxcms/internal/webclient"
)

// The runtime is plain JavaScript and CSS, copied next to every generated page.

//go:embed runtime/natui.js
var workspaceJS []byte

var runtimeJS = webclient.WithCommands(workspaceJS)

//go:embed runtime/natui.css
var workspaceCSS []byte

var runtimeCSS = webclient.WithSessionStyles(workspaceCSS)
