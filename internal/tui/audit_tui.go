package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"cauldocs/internal/core"

	"github.com/charmbracelet/huh"
)

// SelectAuditMode presents a TUI prompt to the user to choose the audit operating mode.
// Returns either core.AuditModeInteractive or core.AuditModeFile.
func SelectAuditMode(ctx context.Context) (core.AuditMode, error) {
	fmt.Println()
	var choice core.AuditMode
	err := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[core.AuditMode]().
				Title("How do you want to proceed with the documentation analysis?").
				Options(
					huh.NewOption(
						"Interactive questions in terminal\n      "+
							dimStyle.Render("The agent asks questions here; answers are integrated immediately"),
						core.AuditModeInteractive,
					),
					huh.NewOption(
						"Generate analysis to file\n      "+
							dimStyle.Render("The agent writes a Markdown report with open questions for async review"),
						core.AuditModeFile,
					),
				).
				Value(&choice),
		),
	).RunWithContext(ctx)
	if err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return 0, huh.ErrUserAborted
		}
		return 0, fmt.Errorf("audit mode selection: %w", err)
	}
	return choice, nil
}

// PresentQuestions presents the agent's proposed questions to the user one by one
// using huh forms, then returns a map of question ID → answer string.
// Questions with an empty or skipped answer are omitted from the result map.
func PresentQuestions(ctx context.Context, questions []core.Question) (map[string]string, error) {
	if len(questions) == 0 {
		return nil, nil
	}

	fmt.Println()
	fmt.Println(labelStyle.Render(fmt.Sprintf("The agent has %d question(s) about the documentation:", len(questions))))
	fmt.Println()

	answers := make(map[string]string, len(questions))

	for i, q := range questions {
		prefix := fmt.Sprintf("[%d/%d]", i+1, len(questions))
		if q.Category != "" {
			prefix += " " + dimStyle.Render("("+q.Category+")")
		}
		fmt.Println(prefix)

		var answer string

		if len(q.Choices) > 0 {
			// Build options: include a "Skip" option for non-required questions.
			opts := make([]huh.Option[string], 0, len(q.Choices)+1)
			for _, c := range q.Choices {
				opts = append(opts, huh.NewOption(c, c))
			}
			if !q.Required {
				opts = append(opts, huh.NewOption(dimStyle.Render("⟶ Skip / I don't know yet"), ""))
			}

			err := huh.NewForm(
				huh.NewGroup(
					huh.NewSelect[string]().
						Title(q.Text).
						Options(opts...).
						Value(&answer),
				),
			).RunWithContext(ctx)
			if err != nil {
				if errors.Is(err, huh.ErrUserAborted) {
					break
				}
				return nil, fmt.Errorf("question %s: %w", q.ID, err)
			}
		} else {
			description := ""
			if !q.Required {
				description = "Leave empty to skip"
			}

			err := huh.NewForm(
				huh.NewGroup(
					huh.NewInput().
						Title(q.Text).
						Description(description).
						Value(&answer),
				),
			).RunWithContext(ctx)
			if err != nil {
				if errors.Is(err, huh.ErrUserAborted) {
					break
				}
				return nil, fmt.Errorf("question %s: %w", q.ID, err)
			}
		}

		answer = strings.TrimSpace(answer)
		if answer != "" {
			answers[q.ID] = answer
		}
		fmt.Println()
	}

	return answers, nil
}

// ShowAuditAnalysisWritten prints a message after the analysis file is written.
func ShowAuditAnalysisWritten(path string) {
	fmt.Println()
	fmt.Println(successStyle.Render("✓ Audit analysis written to:"))
	fmt.Println(infoStyle.Render("  " + path))
	fmt.Println()
	fmt.Println(dimStyle.Render("You can answer the questions in the file and run:"))
	fmt.Println(dimStyle.Render("  cauldocs mix -f " + path))
}

// auditSpinner manages a simple terminal spinner for the audit command.
// It writes animated frames to stderr so it does not interfere with agent
// streaming output on stdout.
type auditSpinner struct {
	mu      sync.Mutex
	label   string
	stopCh  chan struct{}
	doneCh  chan struct{}
	running bool
}

// StartAuditSpinner starts an animated spinner on stderr with the given label
// and returns a stop function. The stop function is idempotent.
// The spinner is also stopped automatically when ctx is cancelled.
func StartAuditSpinner(ctx context.Context, label string) func() {
	s := &auditSpinner{
		label:  label,
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	s.running = true
	go s.run(ctx)
	return func() {
		s.mu.Lock()
		if !s.running {
			s.mu.Unlock()
			return
		}
		s.running = false
		s.mu.Unlock()
		close(s.stopCh)
		<-s.doneCh
	}
}

func (s *auditSpinner) run(ctx context.Context) {
	defer close(s.doneCh)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	i := 0
	for {
		select {
		case <-ctx.Done():
			s.clearLine()
			return
		case <-s.stopCh:
			s.clearLine()
			return
		case <-ticker.C:
			frame := spinnerFrames[i%len(spinnerFrames)]
			line := spinnerStyle.Render(frame) + " " + dimStyle.Render(s.label)
			fmt.Fprintf(os.Stderr, "\r%s", line)
			i++
		}
	}
}

func (s *auditSpinner) clearLine() {
	// Overwrite the spinner line with spaces then return to column 0.
	fmt.Fprintf(os.Stderr, "\r%s\r", strings.Repeat(" ", 80))
}

// AuditPhaseLabel returns a human-readable label for an audit phase.
func AuditPhaseLabel(phase core.AuditPhase) string {
	switch phase {
	case core.AuditPhaseAnalysis:
		return "Analysing documentation…"
	case core.AuditPhaseIntegration:
		return "Integrating answers into documentation…"
	default:
		return "Working…"
	}
}
