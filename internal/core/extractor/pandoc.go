package extractor

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// pandocExtensions lists the file extensions supported by pandoc.
var pandocExtensions = map[string]bool{
	".docx": true,
	".odt":  true,
	".html": true,
	".htm":  true,
	".rst":  true,
	".adoc": true,
	".epub": true,
}

// PandocExtractor extracts text using the pandoc CLI.
type PandocExtractor struct {
	binaryPath string
}

// NewPandocExtractor creates a PandocExtractor.
// binaryPath is the path to the pandoc executable; if empty, "pandoc" is
// searched in the system PATH.
func NewPandocExtractor(binaryPath string) *PandocExtractor {
	if binaryPath == "" {
		binaryPath = "pandoc"
	}
	return &PandocExtractor{binaryPath: binaryPath}
}

func (e *PandocExtractor) Name() string              { return "pandoc" }
func (e *PandocExtractor) Supports(ext string) bool  { return pandocExtensions[strings.ToLower(ext)] }
func (e *PandocExtractor) Available() bool {
	_, err := exec.LookPath(e.binaryPath)
	return err == nil
}

// Extract runs `pandoc -t markdown <path>` and returns the Markdown output.
// The path is cleaned before use; no shell interpolation is performed.
func (e *PandocExtractor) Extract(ctx context.Context, path string) (string, error) {
	abs := filepath.Clean(path)
	// #nosec G204 — abs is filepath.Clean(path), not raw user input interpolated into a shell string
	cmd := exec.CommandContext(ctx, e.binaryPath, "-t", "markdown", abs)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("pandoc: %w — %s", err, detail)
	}

	out := stdout.String()
	if len(out) > maxOutputBytes {
		out = out[:maxOutputBytes]
	}
	return out, nil
}
