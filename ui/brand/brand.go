// Package brand provides artwork shared by the OPEN x CMS page generators.
package brand

import _ "embed"

// Logo is the inline SVG product mark, displayed beside the product name.
//
//go:embed logo.svg
var Logo string

// ThemeKey is the localStorage key that holds the user's theme, "dark" or
// "light". The workspace sets it (View menu and the rail's theme toggle),
// and every OPEN x CMS page that has a light theme follows it.
const ThemeKey = "openxcms.theme"

// ThemeScript applies the user's theme before the page draws. Pages put it
// in <head>, after an <html data-theme="dark"> default, so the page never
// flashes the other theme.
const ThemeScript = `<script>try{const t=localStorage.getItem('` + ThemeKey + `');if(t==='dark'||t==='light')document.documentElement.dataset.theme=t}catch(_){}</script>`
