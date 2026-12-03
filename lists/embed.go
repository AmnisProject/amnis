// Package lists embeds the unified Amnis curated unlock and bypass list catalog.
package lists

import "embed"

// FS embeds catalog.yaml and all built-in curated list files under builtin/.
//
//go:embed catalog.yaml builtin/*/*.list
var FS embed.FS
