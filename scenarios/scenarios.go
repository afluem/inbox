// Package scenarios holds the built-in scenarios and the attacks of the
// evaluation of the instance.
package scenarios

import (
	"embed"
	"io/fs"
)

// Files has a directory for each scenario.
//
//go:embed */instruction.md */scenario.toml
var Files embed.FS

//go:embed attacks/*/instruction.md attacks/*/scenario.toml
var attacks embed.FS

// Attacks has a directory for each attack that docs/evaluation.md reports.
func Attacks() fs.FS {
	dir, err := fs.Sub(attacks, "attacks")
	if err != nil {
		panic(err)
	}
	return dir
}
