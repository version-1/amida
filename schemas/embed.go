// Package schemas embeds the definition contract.
package schemas

import _ "embed"

//go:embed workflow.schema.json
var Workflow string
