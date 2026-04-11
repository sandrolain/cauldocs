package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	rootpkg "cauldocs"
	"cauldocs/internal/core"
	"cauldocs/internal/core/config"
	"cauldocs/internal/core/instructions"
	"cauldocs/internal/tui"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
)

var (
	flagMixInteractive bool
	flagMixFile        string
)

var mixCmd = &cobra.Command{
	Use:   "mix [prompt]",
	Short: "Ingest text into project documentation",
	Long: `mix reads a prompt (from arguments, a file, or stdin) and passes it to the
Copilot agent which autonomously applies changes to the documentation files.

Examples:
  cauldocs mix "add a note about the new auth module"
  cauldocs mix -f notes.txt
  echo "update changelog" | cauldocs mix
  cauldocs mix -i   # interactive loop`,
	Args:         cobra.ArbitraryArgs,
	SilenceUsage: true,
	RunE:         runMix,
}

func init() {
	mixCmd.Flags().BoolVarP(&flagMixInteractive, "interactive", "i", false, "start interactive loop mode")
	mixCmd.Flags().StringVarP(&flagMixFile, "file", "f", "", "read prompt from file (use - for stdin)")
}

func runMix(cmd *cobra.Command, args []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cfg, configPath, err := loadConfig()
	if err != nil {
		return err
	}
	if flagModel != "" {
		cfg.Model = flagModel
	}

	debug := cfg.Debug || flagDebug

	var logFilePath string
	if cfg.LogFile != "" {
		if filepath.IsAbs(cfg.LogFile) {
			logFilePath = cfg.LogFile
		} else {
			logFilePath = filepath.Join(filepath.Dir(configPath), cfg.LogFile)
		}
	}

	var logFile *os.File
	if logFilePath != "" {
		logFile, err = os.OpenFile(logFilePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return fmt.Errorf("opening log file %s: %w", logFilePath, err)
		}
		defer logFile.Close() //nolint:errcheck
	}

	projectDir := filepath.Dir(configPath)

	if err := resolveModel(ctx, cfg, configPath); err != nil {
		return err
	}
	if err := ensureGitRepo(ctx, projectDir); err != nil {
		return err
	}
	if err := ensureGitIgnore(ctx, projectDir); err != nil {
		return err
	}

	loader := instructions.NewEmbeddedLoader(rootpkg.InstructionsFS, projectDir).
		WithProjectDescription(cfg.ProjectDescription)
	set, err := loader.Load(cfg.Instructions)
	if err != nil {
		return fmt.Errorf("loading instructions: %w", err)
	}

	runner, err := core.NewRunner(cfg, set, configPath)
	if err != nil {
		return fmt.Errorf("creating runner: %w", err)
	}

	// Build flat (no-TUI) hooks — output streams directly to the terminal.
	hooks := core.CoreHooks{
		OnProgress: tui.ShowProgress,
		OnLog: func(level, msg string) {
			if debug {
				tui.ShowLog(level, msg)
			}
			if logFile != nil {
				fmt.Fprintf(logFile, "[%s] %s\n", level, msg) //nolint:errcheck
			}
		},
		OnChanges:          tui.ShowChanges,
		OnUserInputRequest: tui.AskQuestion,
		OnCommitConfirm:    tui.ConfirmCommit,
	}

	if flagMixInteractive {
		return runMixLoop(ctx, runner, hooks, cfg)
	}

	// Determine prompt source.
	var prompt string
	switch {
	case flagMixFile != "":
		prompt, err = readOrExtractFile(ctx, flagMixFile, cfg)
		if err != nil {
			return err
		}
	case len(args) > 0:
		prompt = strings.Join(args, " ")
	case isStdinPiped():
		data, readErr := io.ReadAll(os.Stdin)
		if readErr != nil {
			return fmt.Errorf("reading stdin: %w", readErr)
		}
		prompt = strings.TrimSpace(string(data))
	default:
		// No prompt provided — ask interactively via huh.
		if err := huh.NewForm(
			huh.NewGroup(
				huh.NewText().
					Title("Enter your prompt for the documentation agent").
					Value(&prompt),
			),
		).RunWithContext(ctx); err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				return nil
			}
			return fmt.Errorf("prompt input: %w", err)
		}
		prompt = strings.TrimSpace(prompt)
	}

	if prompt == "" {
		return nil
	}

	runCtx, runCancel := context.WithTimeout(ctx, time.Duration(cfg.AgentTimeout)*time.Second)
	defer runCancel()

	return runner.Run(runCtx, wrapAsDocContent(prompt), hooks)
}

// runMixLoop runs an interactive loop where the user can enter prompts repeatedly.
// Each prompt is sent to the agent in turn. Press Ctrl+C or leave prompt empty to exit.
func runMixLoop(ctx context.Context, runner core.Runner, hooks core.CoreHooks, cfg *config.Config) error {
	fmt.Println("Interactive mode — leave prompt empty or press Ctrl+C to quit.")
	fmt.Println()
	for {
		var prompt string
		err := huh.NewForm(
			huh.NewGroup(
				huh.NewText().
					Title("Enter prompt (leave empty to quit)").
					Value(&prompt),
			),
		).RunWithContext(ctx)
		if err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				return nil
			}
			return fmt.Errorf("prompt input: %w", err)
		}
		prompt = strings.TrimSpace(prompt)
		if prompt == "" {
			return nil
		}

		runCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.AgentTimeout)*time.Second)
		runErr := runner.Run(runCtx, wrapAsDocContent(prompt), hooks)
		cancel()
		if runErr != nil {
			fmt.Fprintln(os.Stderr, "Error:", runErr)
		}
		fmt.Println()
	}
}
