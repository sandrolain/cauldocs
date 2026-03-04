package docstructure

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrPathNotAllowed is returned when a path attempts to escape the DocsPath sandbox.
var ErrPathNotAllowed = errors.New("path not allowed: outside docs_path")

// Entry represents a single file or directory in the expected documentation structure.
type Entry struct {
	Path     string `yaml:"path"`
	Template string `yaml:"template,omitempty"`
}

// StructureFile represents the contents of a structure.yaml file.
type StructureFile struct {
	Entries []Entry `yaml:"entries"`
}

// Parse deserializes the YAML content of a structure.yaml file.
func Parse(data []byte) (*StructureFile, error) {
	var sf StructureFile
	if err := yaml.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("parsing structure.yaml: %w", err)
	}
	return &sf, nil
}

// ParseFromFS reads and deserializes a structure.yaml from a fs.ReadFileFS.
func ParseFromFS(fsys fs.ReadFileFS, path string) (*StructureFile, error) {
	data, err := fsys.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return Parse(data)
}

// MissingEntries compares the expected structure against the files present in docsPath
// and returns the entries that have not been created yet.
func MissingEntries(sf *StructureFile, docsPath string) ([]Entry, error) {
	var missing []Entry
	for _, entry := range sf.Entries {
		target := filepath.Join(docsPath, filepath.FromSlash(entry.Path))
		_, err := os.Stat(target)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, entry)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", target, err)
		}
	}
	return missing, nil
}

// Scaffold creates any missing entries in docsPath (directories and files with their template content).
// Returns the number of files created.
func Scaffold(sf *StructureFile, docsPath string) (int, error) {
	count := 0
	for _, entry := range sf.Entries {
		absPath := filepath.Join(docsPath, filepath.FromSlash(entry.Path))

		if !IsAllowedPath(docsPath, absPath) {
			return count, fmt.Errorf("%w: %s", ErrPathNotAllowed, entry.Path)
		}

		isDir := strings.HasSuffix(entry.Path, "/")
		if isDir {
			if err := os.MkdirAll(absPath, 0o755); err != nil {
				return count, fmt.Errorf("mkdir %s: %w", absPath, err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
				return count, fmt.Errorf("mkdir parent %s: %w", absPath, err)
			}
			if _, statErr := os.Stat(absPath); errors.Is(statErr, os.ErrNotExist) {
				if err := os.WriteFile(absPath, []byte(entry.Template), 0o644); err != nil {
					return count, fmt.Errorf("writing %s: %w", absPath, err)
				}
				count++
			}
		}
	}
	return count, nil
}

// IsAllowedPath reports whether target is inside the base directory.
// It rejects path traversal attempts (e.g. "../"). Both base and target
// must be absolute paths.
func IsAllowedPath(base, target string) bool {
	cleanBase := filepath.Clean(base)
	cleanTarget := filepath.Clean(target)

	// Ensure cleanBase ends with a separator to avoid false positives
	// such as /docs vs /docs-extra.
	if !strings.HasSuffix(cleanBase, string(filepath.Separator)) {
		cleanBase += string(filepath.Separator)
	}

	return strings.HasPrefix(cleanTarget+string(filepath.Separator), cleanBase)
}
