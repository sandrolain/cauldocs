package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	rootpkg "cauldocs"
	"cauldocs/internal/core"
	"cauldocs/internal/core/instructions"
	"cauldocs/internal/tui"

	"github.com/spf13/cobra"
)

var (
	flagAuditOutput       string
	flagAuditMaxQuestions int
)

var auditCmd = &cobra.Command{
	Use:   "audit",
	Short: "Analyse documentation coverage and collect missing information",
	Long: `audit runs a documentation gap-analysis session.

The agent inspects the current documentation structure and proposes questions
about information that is missing or incomplete.

Modes:
  interactive  The agent asks questions right here in the terminal; answers are
               integrated into the documentation immediately and committed.

  file         The agent writes a Markdown report with all open questions to a
               file (default: .cauldocs/audit-YYYYMMDD.md). You can answer the
               questions offline and feed the file back with "cauldocs mix -f".

The mode is selected interactively via a TUI prompt at startup.`,
	SilenceUsage: true,
	RunE:         runAudit,
}

func init() {
	auditCmd.Flags().StringVarP(&flagAuditOutput, "output", "o", "", "output file path (Mode: file only)")
	auditCmd.Flags().IntVar(&flagAuditMaxQuestions, "max-questions", 10, "maximum number of questions the agent may generate")
}

func runAudit(cmd *cobra.Command, args []string) error {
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

	// Prompt the user to choose the operating mode via TUI.
	mode, err := tui.SelectAuditMode(ctx)
	if err != nil {
		return err
	}

	var stopSpinner func()
	stopSpinnerOnce := func() {
		if stopSpinner != nil {
			stopSpinner()
			stopSpinner = nil
		}
	}

	hooks := core.AuditHooks{
		OnProgress: func(msg string) {
			// Stop the spinner on first streaming chunk so output does not mix.
			stopSpinnerOnce()
			tui.ShowProgress(msg)
		},
		OnLog: func(level, msg string) {
			if debug {
				tui.ShowLog(level, msg)
			}
			if logFile != nil {
				fmt.Fprintf(logFile, "[%s] %s\n", level, msg) //nolint:errcheck
			}
		},
		OnPhaseStart: func(phase core.AuditPhase) {
			stopSpinner = tui.StartAuditSpinner(ctx, tui.AuditPhaseLabel(phase))
		},
		OnPhaseEnd: func(_ core.AuditPhase) {
			stopSpinnerOnce()
		},
		OnQuestionsReady: func(questions []core.Question) (map[string]string, error) {
			return tui.PresentQuestions(ctx, questions)
		},
		OnAnalysisWritten: tui.ShowAuditAnalysisWritten,
		OnChanges:         tui.ShowChanges,
		OnCommitConfirm:   tui.ConfirmCommit,
	}

	// Pass the raw signal context to Audit: per-phase timeouts are managed
	// inside the runner so Turn 2 gets a fresh full timeout after user interaction.
	return runner.Audit(ctx, mode, flagAuditOutput, hooks)
}
