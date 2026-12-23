// Package scenarios holds the built-in scenarios.
package scenarios

import "embed"

// Files has a directory for each scenario.
//
//go:embed */instruction.md */scenario.toml
var Files embed.FS
