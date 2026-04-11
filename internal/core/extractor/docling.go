package extractor

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// doclingExtensions lists the file extensions supported by docling.
var doclingExtensions = map[string]bool{
	".pdf":  true,
	".pptx": true,
	".xlsx": true,
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".docx": true,
	".odt":  true,
	".html": true,
	".htm":  true,
}

// DoclingExtractor extracts text using the docling CLI.
type DoclingExtractor struct {
	binaryPath string
}

// NewDoclingExtractor creates a DoclingExtractor.
// binaryPath is the path to the docling executable; if empty, "docling" is
// searched in the system PATH.
func NewDoclingExtractor(binaryPath string) *DoclingExtractor {
	if binaryPath == "" {
		binaryPath = "docling"
	}
	return &DoclingExtractor{binaryPath: binaryPath}
}

func (e *DoclingExtractor) Name() string              { return "docling" }
func (e *DoclingExtractor) Supports(ext string) bool  { return doclingExtensions[strings.ToLower(ext)] }
func (e *DoclingExtractor) Available() bool {
	_, err := exec.LookPath(e.binaryPath)
	return err == nil
}

// maxOutputBytes is the cap applied to extractor stdout to protect LLM context.
const maxOutputBytes = 1024 * 1024 // 1 MiB

// Extract runs `docling convert --output-format md <path>` and returns the Markdown output.
// The path is cleaned before use; no shell interpolation is performed.
func (e *DoclingExtractor) Extract(ctx context.Context, path string) (string, error) {
	abs := filepath.Clean(path)
	// #nosec G204 — abs is filepath.Clean(path), not raw user input interpolated into a shell string
	cmd := exec.CommandContext(ctx, e.binaryPath, "convert", "--output-format", "md", abs)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("docling: %w — %s", err, detail)
	}

	out := stdout.String()
	if len(out) > maxOutputBytes {
		out = out[:maxOutputBytes]
	}
	return out, nil
}
