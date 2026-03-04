package tui

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"cauldocs/internal/core"
	"cauldocs/internal/core/config"
)

// RunInteractive starts the full multi-panel TUI in interactive (REPL) mode.
// The user can type prompts repeatedly. The agent runs for each one.
// Press Ctrl+C to quit.
//
// cfg and docsPath are used for the status panel display.
// logWriter, if non-nil, receives all log lines (level + message) regardless of debug mode.
func RunInteractive(ctx context.Context, runner core.Runner, cfg *config.Config, docsPath string, debug bool, logWriter io.Writer) error {
	ref := &programRef{}
	hooks := buildHooks(ref, debug, logWriter)
	docsPath = resolveDocsPath(docsPath)

	m := newModel(ctx, ref, runner, hooks, cfg, docsPath, "", debug)
	p := tea.NewProgram(m, tea.WithContext(ctx))
	ref.p = p

	_, err := p.Run()
	return err
}

// RunProgram starts the full multi-panel TUI in single-shot mode.
// The agent is run once with the given prompt and the TUI quits after done
// (after the user presses q or the commit is completed).
//
// cfg and docsPath are used for the status panel display.
// logWriter, if non-nil, receives all log lines (level + message) regardless of debug mode.
func RunProgram(ctx context.Context, runner core.Runner, cfg *config.Config, docsPath, prompt string, debug bool, logWriter io.Writer) error {
	ref := &programRef{}
	hooks := buildHooks(ref, debug, logWriter)
	docsPath = resolveDocsPath(docsPath)

	m := newModel(ctx, ref, runner, hooks, cfg, docsPath, prompt, debug)
	p := tea.NewProgram(m, tea.WithContext(ctx))
	ref.p = p

	_, err := p.Run()
	return err
}

// buildHooks creates a CoreHooks that forwards all events to the running TUI program.
// ref.p must be set before any of the agents starts calling these hooks.
// logWriter, if non-nil, receives every log line written to the file regardless of debug.
func buildHooks(ref *programRef, debug bool, logWriter io.Writer) core.CoreHooks {
	return core.CoreHooks{
		OnProgress: func(msg string) {
			ref.p.Send(progressMsg{text: msg})
		},
		OnLog: func(level, msg string) {
			if debug {
				ref.p.Send(logMsg{level: level, text: msg})
			}
			if logWriter != nil {
				fmt.Fprintf(logWriter, "[%s] %s\n", level, msg) //nolint:errcheck
			}
		},
		OnChanges: func(files []string) {
			ref.p.Send(changesMsg{files: files})
		},
		OnUserInputRequest: func(question string, choices []string) (string, error) {
			respCh := make(chan string, 1)
			errCh := make(chan error, 1)
			ref.p.Send(askMsg{
				question: question,
				choices:  choices,
				respCh:   respCh,
				errCh:    errCh,
			})
			select {
			case r := <-respCh:
				return r, nil
			case e := <-errCh:
				return "", e
			}
		},
		OnCommitConfirm: func(proposed string) (string, error) {
			respCh := make(chan string, 1)
			errCh := make(chan error, 1)
			ref.p.Send(commitMsg{
				proposed: proposed,
				respCh:   respCh,
				errCh:    errCh,
			})
			select {
			case r := <-respCh:
				return r, nil
			case e := <-errCh:
				return "", e
			}
		},
	}
}

// resolveDocsPath ensures the docs path is absolute.
func resolveDocsPath(p string) string {
	if p == "" {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// ─── Deprecated flat-hook entry point (kept for tests) ───────────────────────

// askPrompt is used only by the legacy non-bubbletea interactive loop (tests).
var errQuit = ErrUserCancelled
