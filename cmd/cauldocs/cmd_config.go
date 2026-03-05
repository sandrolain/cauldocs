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

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Show and modify cauldocs configuration",
	Long: `config displays the current .cauldocs.yaml settings and optionally lets
you edit them interactively.`,
	SilenceUsage: true,
	RunE:         runConfig,
}

func runConfig(_ *cobra.Command, _ []string) error {
	cfg, configPath, err := loadConfig()
	if err != nil {
		return err
	}

	// Display current configuration as YAML.
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}
	fmt.Printf("Configuration file: %s\n\n", configPath)
	fmt.Print(string(data))

	// Ask whether to edit.
	var doEdit bool
	editErr := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Edit configuration?").
				Value(&doEdit),
		),
	).Run()
	if editErr != nil {
		if errors.Is(editErr, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf("edit prompt: %w", editErr)
	}
	if !doEdit {
		return nil
	}

	// Pre-fill fields from the current config.
	instrSet := cfg.Instructions
	model := cfg.Model
	auth := cfg.Auth
	docsPath := cfg.DocsPath
	language := cfg.Language

	err = huh.NewForm(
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
				Title("Authentication").
				Options(
					huh.NewOption("GitHub Copilot", "copilot"),
					huh.NewOption("Bring Your Own Key (BYOK)", "byok"),
				).
				Value(&auth),
		),
		huh.NewGroup(
			huh.NewInput().
				Title("Model").
				Value(&model),

			huh.NewInput().
				Title("Documentation path").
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
		return fmt.Errorf("config form: %w", err)
	}

	cfg.Instructions = instrSet
	cfg.Model = model
	cfg.Auth = auth
	cfg.DocsPath = docsPath
	cfg.Language = language

	// Use the unexported-safe Config type to avoid surprises with omitempty.
	updated, err := yaml.Marshal(&config.Config{
		Instructions: cfg.Instructions,
		Model:        cfg.Model,
		Auth:         cfg.Auth,
		DocsPath:     cfg.DocsPath,
		Language:     cfg.Language,
		CommitLanguage: cfg.CommitLanguage,
		Provider:     cfg.Provider,
		Debug:        cfg.Debug,
		LogFile:      cfg.LogFile,
		AgentTimeout: cfg.AgentTimeout,
	})
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}
	if err := os.WriteFile(configPath, updated, 0o644); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	fmt.Printf("\nConfiguration saved to %s\n", configPath)
	return nil
}
