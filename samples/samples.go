// Package samples holds the use cases of the sample instance.
package samples

import "embed"

// Files has a directory for each use case.
//
//go:embed */*
var Files embed.FS
