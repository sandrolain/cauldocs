package instructions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Sentinel errors for the package.
var (
	ErrInstructionSetNotFound = errors.New("instruction set not found")
)

// customInstructionsFile is the path relative to the project root where
// a user-defined instructions override can be placed.
const customInstructionsFile = ".cauldocs/instructions.md"

// InstructionSet holds the final system message to pass to the agent.
type InstructionSet struct {
	// SystemMessage is the complete system message composed from base + optional custom instructions.
	SystemMessage string
}

// Loader is the interface for loading instruction sets.
type Loader interface {
	// Load returns the instruction set for the given id.
	// Returns ErrInstructionSetNotFound if the id is unknown.
	Load(id string) (*InstructionSet, error)
}

// EmbeddedLoader reads instruction sets from an embedded filesystem and
// optionally appends user-defined custom instructions from the project root.
type EmbeddedLoader struct {
	fsys       fs.ReadFileFS
	projectDir string // project root to look for .cauldocs/instructions.md
}

// NewEmbeddedLoader creates a new EmbeddedLoader that reads from fsys.
// projectDir is the project root where .cauldocs/instructions.md may be found.
// fsys must implement fs.ReadFileFS (embed.FS and fstest.MapFS both satisfy this).
func NewEmbeddedLoader(fsys fs.ReadFileFS, projectDir string) *EmbeddedLoader {
	return &EmbeddedLoader{fsys: fsys, projectDir: projectDir}
}

// Load implements Loader for embedded instruction sets.
func (l *EmbeddedLoader) Load(id string) (*InstructionSet, error) {
	basePath := filepath.ToSlash(filepath.Join("instructions", id, "instructions.md"))

	data, err := l.fsys.ReadFile(basePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrInstructionSetNotFound, id)
		}
		return nil, fmt.Errorf("reading instruction set %s: %w", id, err)
	}

	systemMessage := strings.TrimRight(string(data), "\n")

	// Append custom instructions if present.
	if custom, customErr := l.loadCustom(); customErr == nil && custom != "" {
		systemMessage = systemMessage + "\n\n---\n\n" + custom
	}

	return &InstructionSet{SystemMessage: systemMessage}, nil
}

// loadCustom reads .cauldocs/instructions.md from the project root.
// Returns an empty string (no error) if the file does not exist.
func (l *EmbeddedLoader) loadCustom() (string, error) {
	if l.projectDir == "" {
		return "", nil
	}
	path := filepath.Join(l.projectDir, customInstructionsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("reading custom instructions: %w", err)
	}
	return string(data), nil
}
