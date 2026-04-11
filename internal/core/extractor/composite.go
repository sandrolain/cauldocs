package extractor

import (
	"context"
	"fmt"
	"strings"
)

// CompositeExtractor selects the best available extractor for a given file extension.
type CompositeExtractor struct {
	extractors []TextExtractor
}

// NewCompositeExtractor creates a CompositeExtractor from the provided list.
// When multiple extractors support the same extension, the primary one (according
// to extensionPrimary) is preferred; remaining extractors are offered as alternatives.
func NewCompositeExtractor(extractors ...TextExtractor) *CompositeExtractor {
	return &CompositeExtractor{extractors: extractors}
}

// CandidatesFor returns all available (installed) extractors that support ext,
// ordered so that the primary extractor (per extensionPrimary) comes first.
func (c *CompositeExtractor) CandidatesFor(ext string) []TextExtractor {
	ext = strings.ToLower(ext)
	primary := extensionPrimary[ext]
	alternate := extensionAlternate[ext]

	var primaries, alts []TextExtractor
	for _, ex := range c.extractors {
		if !ex.Supports(ext) || !ex.Available() {
			continue
		}
		switch ex.Name() {
		case primary:
			primaries = append(primaries, ex)
		case alternate:
			alts = append(alts, ex)
		default:
			alts = append(alts, ex)
		}
	}
	return append(primaries, alts...)
}

// Extract uses the best available extractor for path.
// Returns ErrUnsupportedFormat if no installed extractor supports the file extension.
func (c *CompositeExtractor) Extract(ctx context.Context, path string) (string, error) {
	ext := ExtensionOf(path)
	candidates := c.CandidatesFor(ext)
	if len(candidates) == 0 {
		return "", fmt.Errorf("%w: %s", ErrUnsupportedFormat, ext)
	}
	return candidates[0].Extract(ctx, path)
}

// Detect creates a CompositeExtractor populated with all discoverable extractors,
// using doclingPath / pandocPath as binary paths (empty string = search in PATH).
func Detect(doclingPath, pandocPath string) *CompositeExtractor {
	return NewCompositeExtractor(
		NewDoclingExtractor(doclingPath),
		NewPandocExtractor(pandocPath),
	)
}
