package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"cauldocs/internal/core/extractor"

	"github.com/charmbracelet/huh"
)

// SelectExtractor presents a TUI prompt to the user to choose which extractor
// to use for the given filename.
//
//   - If candidates is empty, an error is returned (no extractor available).
//   - If candidates has exactly one entry, a simple confirmation is shown.
//   - If candidates has two or more entries, a selection list is shown.
//
// Returns the selected extractor, or nil + nil if the user cancels.
func SelectExtractor(ctx context.Context, filename string, candidates []extractor.TextExtractor) (extractor.TextExtractor, error) {
	fmt.Println()

	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w for file %q — install docling (pip install docling) or pandoc (brew install pandoc)",
			extractor.ErrUnsupportedFormat, filename)
	}

	if len(candidates) == 1 {
		ex := candidates[0]
		var confirmed bool
		prompt := fmt.Sprintf("File %q requires conversion to Markdown. Use %s?",
			filename, strings.ToUpper(ex.Name()))
		err := huh.NewForm(
			huh.NewGroup(
				huh.NewConfirm().
					Title(prompt).
					Value(&confirmed),
			),
		).RunWithContext(ctx)
		if err != nil || !confirmed {
			if errors.Is(err, huh.ErrUserAborted) {
				err = nil
			}
			return nil, err
		}
		return ex, nil
	}

	// Multiple candidates — let the user choose.
	opts := make([]huh.Option[int], len(candidates))
	for i, ex := range candidates {
		label := fmt.Sprintf("%s", strings.ToUpper(ex.Name()))
		if i == 0 {
			label += "  (recommended)"
		}
		opts[i] = huh.NewOption(label, i)
	}

	var choice int
	err := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[int]().
				Title(fmt.Sprintf("File %q needs conversion. Choose an extractor:", filename)).
				Options(opts...).
				Value(&choice),
		),
	).RunWithContext(ctx)
	if err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return nil, nil
		}
		return nil, fmt.Errorf("extractor selection: %w", err)
	}
	return candidates[choice], nil
}

// ShowExtractionStart prints a message indicating extraction has started.
func ShowExtractionStart(name, filename string) {
	fmt.Printf("\n%s\n",
		infoStyle.Render(fmt.Sprintf("⟳ Extracting text from %q using %s…", filename, name)))
}

// ShowExtractionDone prints a success message after extraction.
func ShowExtractionDone(filename string, chars int) {
	fmt.Printf("%s\n\n",
		dimStyle.Render(fmt.Sprintf("✓ Extracted %d characters from %q", chars, filename)))
}
