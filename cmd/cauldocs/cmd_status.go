package main

import (
	"fmt"
	"path/filepath"
	"strings"

	rootpkg "cauldocs"
	"cauldocs/internal/core/docstructure"

	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:          "status",
	Short:        "Show documentation status against expected structure",
	SilenceUsage: true,
	RunE:         runStatus,
}

func runStatus(_ *cobra.Command, _ []string) error {
	cfg, _, err := loadConfig()
	if err != nil {
		return err
	}

	structurePath := filepath.ToSlash(filepath.Join("instructions", cfg.Instructions, "structure.yaml"))
	sf, err := docstructure.ParseFromFS(rootpkg.InstructionsFS, structurePath)
	if err != nil {
		return fmt.Errorf("loading doc structure: %w", err)
	}

	missing, err := docstructure.MissingEntries(sf, cfg.DocsPath)
	if err != nil {
		return fmt.Errorf("checking doc structure: %w", err)
	}

	if len(missing) == 0 {
		fmt.Println("✓ All expected documentation files are present.")
		return nil
	}

	fmt.Printf("Missing documentation entries (%d):\n\n", len(missing))
	for _, entry := range missing {
		if strings.HasSuffix(entry.Path, "/") {
			fmt.Printf("  DIR  %s\n", entry.Path)
		} else {
			fmt.Printf("  FILE %s\n", entry.Path)
		}
	}
	return nil
}
