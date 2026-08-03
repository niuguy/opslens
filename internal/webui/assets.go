package webui

import "embed"

// assets contains the production React build. Keeping the generated files in
// the Go package preserves OpsLens' single-binary distribution.
//
//go:embed assets
var assets embed.FS
