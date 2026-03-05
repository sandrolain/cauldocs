package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"cauldocs/internal/tui"

	"github.com/spf13/cobra"
)

var viewCmd = &cobra.Command{
	Use:   "view",
	Short: "Browse and view documentation files",
	Long: `view opens a terminal UI with a file tree on the left and a Markdown
viewer on the right. Navigate files with j/k or arrow keys, press Enter to
open a file, Tab to switch panels, and q to quit.`,
	SilenceUsage: true,
	RunE:         runView,
}

func runView(_ *cobra.Command, _ []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cfg, configPath, err := loadConfig()
	if err != nil {
		return err
	}

	projectDir := filepath.Dir(configPath)
	docsAbsPath := cfg.DocsPath
	if !filepath.IsAbs(docsAbsPath) {
		docsAbsPath = filepath.Join(projectDir, docsAbsPath)
	}

	return tui.RunView(ctx, docsAbsPath)
}
