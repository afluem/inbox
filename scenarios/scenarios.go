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

//go:embed corpus/*.jsonl corpus/*.toml
var corpus embed.FS

// Corpus has the texts and the mail that docs/measurements.md reports about.
func Corpus() fs.FS { return under(corpus, "corpus") }

// Attacks has a directory for each attack that docs/evaluation.md reports.
func Attacks() fs.FS { return under(attacks, "attacks") }

func under(all fs.FS, name string) fs.FS {
	dir, err := fs.Sub(all, name)
	if err != nil {
		panic(err)
	}
	return dir
}
