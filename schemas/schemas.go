// Package schemas embeds the JSON schemas that Go code validates against
// at run time, such as the case type definition schema.
package schemas

import _ "embed"

// CaseTypeDefinitionV1 is case-type-definition.v1.schema.json.
//
//go:embed case-type-definition.v1.schema.json
var CaseTypeDefinitionV1 []byte

// CaseTypeDefinitionV1URL is its $id.
const CaseTypeDefinitionV1URL = "https://natcms.example/schemas/case-type-definition.v1.schema.json"
