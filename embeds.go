// Package cauldocs exposes embedded static assets (instruction sets).
package cauldocs

import "embed"

//go:embed instructions
var InstructionsFS embed.FS
