// Package reporting provides the fictional court's reporting configuration.
package reporting

import _ "embed"

//go:embed nods.v1.json
var Example []byte
