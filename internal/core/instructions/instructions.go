package instructions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Sentinel errors for the package.
var (
	ErrInstructionSetNotFound = errors.New("instruction set not found")
)

// File paths relative to the project root (.cauldocs/ directory).
const (
	customInstructionsFile = ".cauldocs/instructions.md"
	projectContextFile     = ".cauldocs/project.md"
	contextDir             = ".cauldocs/context"
)

// InstructionSet holds the final system message to pass to the agent.
type InstructionSet struct {
	// SystemMessage is the complete system message composed from base + optional custom instructions.
	SystemMessage string
	// AuditSystemMessage is the audit-specific overlay loaded from instructions/<id>/audit.md.
	// Empty string if the file does not exist for the current instruction set.
	AuditSystemMessage string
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
	fsys               fs.ReadFileFS
	projectDir         string // project root to look for .cauldocs/ files
	projectDescription string // from Config.ProjectDescription YAML field
}

// NewEmbeddedLoader creates a new EmbeddedLoader that reads from fsys.
// projectDir is the project root where .cauldocs/instructions.md may be found.
// fsys must implement fs.ReadFileFS (embed.FS and fstest.MapFS both satisfy this).
func NewEmbeddedLoader(fsys fs.ReadFileFS, projectDir string) *EmbeddedLoader {
	return &EmbeddedLoader{fsys: fsys, projectDir: projectDir}
}

// WithProjectDescription sets the project description text injected into the system
// message under "## Project Context". If .cauldocs/project.md also exists, the file
// takes precedence over this field.
func (l *EmbeddedLoader) WithProjectDescription(desc string) *EmbeddedLoader {
	l.projectDescription = desc
	return l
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

	// Inject project context sections (project.md and context/*.md).
	if ctx := l.buildProjectContext(); ctx != "" {
		systemMessage = systemMessage + "\n\n---\n\n" + ctx
	}

	// Append custom style/structure instructions if present.
	if custom, customErr := l.loadCustom(); customErr == nil && custom != "" {
		systemMessage = systemMessage + "\n\n---\n\n" + custom
	}

	// Load audit overlay (optional).
	auditPath := filepath.ToSlash(filepath.Join("instructions", id, "audit.md"))
	var auditMsg string
	if auditData, auditErr := l.fsys.ReadFile(auditPath); auditErr == nil {
		auditMsg = strings.TrimRight(string(auditData), "\n")
	}

	return &InstructionSet{SystemMessage: systemMessage, AuditSystemMessage: auditMsg}, nil
}

// buildProjectContext composes the ## Project Context and ## Additional Context
// sections that are injected into the system message.
func (l *EmbeddedLoader) buildProjectContext() string {
	var sections []string

	// Project description: file takes precedence over YAML field.
	projectContent := l.loadProjectFile()
	if projectContent == "" {
		projectContent = strings.TrimSpace(l.projectDescription)
	}
	if projectContent != "" {
		sections = append(sections, "## Project Context\n\n"+strings.TrimRight(projectContent, "\n"))
	}

	// Additional context from .cauldocs/context/*.md (alphabetical order).
	if additional := l.loadContextDir(); additional != "" {
		sections = append(sections, "## Additional Context\n\n"+additional)
	}

	return strings.Join(sections, "\n\n---\n\n")
}

// loadProjectFile reads .cauldocs/project.md from the project root.
// Returns an empty string if the file does not exist.
func (l *EmbeddedLoader) loadProjectFile() string {
	if l.projectDir == "" {
		return ""
	}
	path := filepath.Join(l.projectDir, filepath.FromSlash(projectContextFile))
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(data), "\n")
}

// loadContextDir reads all .md files inside .cauldocs/context/ in alphabetical
// order and returns their contents joined by blank lines.
// Returns an empty string if the directory does not exist.
func (l *EmbeddedLoader) loadContextDir() string {
	if l.projectDir == "" {
		return ""
	}
	dir := filepath.Join(l.projectDir, filepath.FromSlash(contextDir))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	// Collect and sort filenames for deterministic ordering.
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var parts []string
	for _, name := range names {
		fp := filepath.Join(dir, name)
		// Security: reject any path that escapes the context directory.
		if !strings.HasPrefix(fp, dir+string(filepath.Separator)) {
			continue
		}
		data, readErr := os.ReadFile(fp)
		if readErr != nil {
			continue
		}
		parts = append(parts, strings.TrimRight(string(data), "\n"))
	}
	return strings.Join(parts, "\n\n")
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
