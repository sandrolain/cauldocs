// Package extractor provides text extraction from non-Markdown files
// using external tools such as docling and pandoc.
package extractor

import (
	"context"
	"os/exec"
	"strings"
)

// ErrUnsupportedFormat is returned when no extractor supports the given file extension.
const ErrUnsupportedFormat = extractorError("unsupported file format: no extractor available")

// ErrExtractorNotInstalled is returned when the backing binary is not found in PATH.
const ErrExtractorNotInstalled = extractorError("extractor binary not found in PATH")

// extractorError is an unexported error type used for sentinel error constants.
type extractorError string

func (e extractorError) Error() string { return string(e) }

// TextExtractor extracts plain Markdown from a file.
type TextExtractor interface {
	// Name returns the human-readable name of the extractor (e.g. "docling", "pandoc").
	Name() string
	// Extract returns the textual content of the file at path as Markdown.
	Extract(ctx context.Context, path string) (string, error)
	// Supports reports whether this extractor can handle the given lowercase file extension (e.g. ".pdf").
	Supports(ext string) bool
	// Available reports whether the backing binary is installed on this system.
	Available() bool
}

// extensionPrimary maps a lowercase file extension to the name of its primary extractor.
var extensionPrimary = map[string]string{
	".pdf":  "docling",
	".pptx": "docling",
	".xlsx": "docling",
	".png":  "docling",
	".jpg":  "docling",
	".jpeg": "docling",
	".docx": "pandoc",
	".odt":  "pandoc",
	".html": "pandoc",
	".htm":  "pandoc",
	".rst":  "pandoc",
	".adoc": "pandoc",
	".epub": "pandoc",
}

// extensionAlternate maps a file extension to the name of its fallback extractor.
var extensionAlternate = map[string]string{
	".docx": "docling",
	".odt":  "docling",
	".html": "docling",
	".htm":  "docling",
}

// NeedsExtraction reports whether path requires text extraction (i.e., its extension
// is not a native text format like .md, .txt, or .markdown).
func NeedsExtraction(path string) bool {
	ext := ExtensionOf(path)
	if ext == "" {
		return false
	}
	switch ext {
	case ".md", ".txt", ".markdown":
		return false
	}
	_, known := extensionPrimary[ext]
	return known
}

// ExtensionOf returns the lowercase extension of a file path (e.g. ".pdf").
// Returns an empty string if path has no extension.
func ExtensionOf(path string) string {
	idx := strings.LastIndex(path, ".")
	if idx < 0 {
		return ""
	}
	return strings.ToLower(path[idx:])
}

// PrimaryName returns the name of the primary extractor for ext, or "".
func PrimaryName(ext string) string { return extensionPrimary[ext] }

// AlternateName returns the name of the fallback extractor for ext, or "".
func AlternateName(ext string) string { return extensionAlternate[ext] }

// IsAvailable reports whether the named binary is present in the system PATH.
func IsAvailable(cmd string) bool {
	_, err := exec.LookPath(cmd)
	return err == nil
}
