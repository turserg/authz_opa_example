package policy

import "embed"

// schemasFS stores all Rego modules bundled into the binary.
//
//go:embed schemas/*.rego
var schemasFS embed.FS
