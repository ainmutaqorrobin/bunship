// Package bunship holds the scaffold templates, embedded into the binary so they ship
// inside it rather than as loose files next to it.
package bunship

import "embed"

// Templates is packages/cli/templates. The all: prefix is load-bearing: without it embed
// silently skips dotfiles and underscore-prefixed names.
//
//go:embed all:templates
var Templates embed.FS
