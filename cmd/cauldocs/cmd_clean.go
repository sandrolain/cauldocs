package main

import (
	"errors"
	"fmt"
	"os"

	"cauldocs/internal/core/config"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
)

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove the .cauldocs cache directory",
	Long: `clean deletes the .cauldocs directory which contains the models cache and
other temporary files. The next run will re-fetch the model list from the API.`,
	SilenceUsage: true,
	RunE:         runClean,
}

func runClean(_ *cobra.Command, _ []string) error {
	_, configPath, err := loadConfig()
	if err != nil {
		return err
	}

	cauldocsDir, err := config.EnsureCauldocsDir(configPath)
	if err != nil {
		return fmt.Errorf("locating .cauldocs dir: %w", err)
	}

	// Check whether the directory actually has any content to remove.
	if _, statErr := os.Stat(cauldocsDir); os.IsNotExist(statErr) {
		fmt.Println("Cache is already empty (.cauldocs directory does not exist).")
		return nil
	}

	fmt.Printf("This will remove: %s\n", cauldocsDir)

	var confirm bool
	confirmErr := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Remove .cauldocs cache?").
				Value(&confirm),
		),
	).Run()
	if confirmErr != nil {
		if errors.Is(confirmErr, huh.ErrUserAborted) {
			return nil
		}
		return fmt.Errorf("confirmation: %w", confirmErr)
	}
	if !confirm {
		fmt.Println("Aborted.")
		return nil
	}

	if err := os.RemoveAll(cauldocsDir); err != nil {
		return fmt.Errorf("removing cache: %w", err)
	}
	fmt.Println("Cache removed.")
	return nil
}
