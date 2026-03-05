package main

import (
	"errors"
	"fmt"
	"os"

	"cauldocs/internal/core/config"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var initCmd = &cobra.Command{
	Use:          "init",
	Short:        "Initialise cauldocs in the current directory",
	SilenceUsage: true,
	RunE:         runInit,
}

func runInit(_ *cobra.Command, _ []string) error {
	fmt.Println()
	fmt.Println("Initialising cauldocs…")
	fmt.Println()

	instrSet := "software-project"
	model := "gpt-4o"
	auth := "copilot"
	docsPath := "./docs"
	language := "en"

	err := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Instruction set").
				Options(
					huh.NewOption("Software Project", "software-project"),
					huh.NewOption("API Documentation", "api-docs"),
					huh.NewOption("Wiki / Knowledge Base", "wiki"),
					huh.NewOption("Technical Specification", "technical-spec"),
				).
				Value(&instrSet),

			huh.NewSelect[string]().
				Title("Model").
				Options(
					huh.NewOption("GPT-4o (recommended)", "gpt-4o"),
					huh.NewOption("GPT-4o mini", "gpt-4o-mini"),
					huh.NewOption("Claude 3.5 Sonnet", "claude-3-5-sonnet-20241022"),
					huh.NewOption("Claude 3.7 Sonnet", "claude-3-7-sonnet-20250219"),
				).
				Value(&model),

			huh.NewSelect[string]().
				Title("Authentication").
				Options(
					huh.NewOption("GitHub Copilot", "copilot"),
					huh.NewOption("Bring Your Own Key (BYOK)", "byok"),
				).
				Value(&auth),
		),
		huh.NewGroup(
			huh.NewInput().
				Title("Documentation path (relative to project root)").
				Value(&docsPath),

			huh.NewInput().
				Title("Language (BCP-47 tag, e.g. en, it, fr)").
				Value(&language),
		),
	).Run()

	if err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf("init wizard: %w", err)
	}

	cfg := config.Config{
		Instructions: instrSet,
		Model:        model,
		Auth:         auth,
		DocsPath:     docsPath,
		Language:     language,
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}

	const destPath = ".cauldocs.yaml"
	if _, statErr := os.Stat(destPath); statErr == nil {
		var overwrite bool
		confirmErr := huh.NewForm(
			huh.NewGroup(
				huh.NewConfirm().
					Title(".cauldocs.yaml already exists. Overwrite?").
					Value(&overwrite),
			),
		).Run()
		if confirmErr != nil || !overwrite {
			fmt.Println("Aborted.")
			return nil
		}
	}

	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return fmt.Errorf("writing .cauldocs.yaml: %w", err)
	}

	fmt.Printf("\n.cauldocs.yaml created with instruction set '%s'.\n", instrSet)
	fmt.Println("Run 'cauldocs mix' to start documenting your project.")
	return nil
}
