package examples

import "embed"

// FS holds the example packs embedded in the CLI
//
//go:embed jig.yaml app-image commands data helm-chart library manifests stack
var FS embed.FS
