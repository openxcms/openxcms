// Package brand provides artwork shared by the OPEN x CMS page generators.
package brand

import _ "embed"

// Logo is the inline SVG product mark, displayed beside the product name.
//
//go:embed logo.svg
var Logo string
