// Package tui provides terminal UI adapters that implement the cauldocs CoreHooks.
// It glues the core runner to the terminal, showing streaming output, huh-based
// forms for user input and commit confirmation, and glamour-rendered previews.
package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/huh"
)

// ErrUserCancelled is returned by ConfirmCommit when the user declines the commit.
var ErrUserCancelled = errors.New("user cancelled commit")

// ShowProgress prints a streaming text chunk directly to stdout.
// It is designed to be used as the OnProgress hook in CoreHooks.
func ShowProgress(msg string) {
	fmt.Print(outputStyle.Render(msg))
}

// ShowLog writes a diagnostic log line to stderr.
// level is one of: "debug", "info", "warn", "error".
// It is designed to be used as the OnLog hook in CoreHooks.
func ShowLog(level, msg string) {
	fmt.Fprintln(os.Stderr, logLevelPrefix(level)+debugMsgStyle.Render(msg))
}

// ShowChanges prints the list of files modified by the agent as a final summary.
// It is designed to be used as the OnChanges hook in CoreHooks.
func ShowChanges(files []string) {
	fmt.Println()
	if len(files) == 0 {
		fmt.Println(dimStyle.Render("No files were changed."))
		return
	}
	fmt.Println(labelStyle.Render(fmt.Sprintf("Changed files (%d):", len(files))))
	renderFileList(files)
}

// AskQuestion presents an interactive question to the user.
// When choices is non-empty, a selection list is shown; otherwise a free-form input is shown.
func AskQuestion(question string, choices []string) (string, error) {
	fmt.Println()
	fmt.Println(infoStyle.Render("⟳ The agent is asking for clarification:"))
	fmt.Println()
	var answer string

	if len(choices) > 0 {
		opts := make([]huh.Option[string], len(choices))
		for i, c := range choices {
			opts[i] = huh.NewOption(c, c)
		}
		err := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title(question).
					Options(opts...).
					Value(&answer),
			),
		).Run()
		if err != nil {
			return "", fmt.Errorf("selection form: %w", err)
		}
	} else {
		err := huh.NewForm(
			huh.NewGroup(
				huh.NewInput().
					Title(question).
					Value(&answer),
			),
		).Run()
		if err != nil {
			return "", fmt.Errorf("input form: %w", err)
		}
	}

	return answer, nil
}

// ConfirmCommit presents a commit confirmation UI:
//  1. Shows an editable commit message input (pre-filled with proposedMessage).
//  2. Asks for confirmation before committing.
//
// The list of changed files is shown separately via ShowChanges (OnChanges hook).
// Returns the final commit message to use, or ErrUserCancelled if the user
// declines the commit.
func ConfirmCommit(proposedMessage string) (string, error) {
	commitMsg := proposedMessage
	var confirmed bool

	err := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Git commit message").
				Value(&commitMsg),
			huh.NewConfirm().
				Title("Create commit with these changes?").
				Value(&confirmed),
		),
	).Run()
	if err != nil {
		return "", fmt.Errorf("commit form: %w", err)
	}

	if !confirmed {
		fmt.Println(dimStyle.Render("Commit cancelled. Changes remain unstaged."))
		return "", ErrUserCancelled
	}

	return commitMsg, nil
}

// renderFileList prints a glamour-styled list of changed files.
func renderFileList(files []string) {
	var sb strings.Builder
	for _, f := range files {
		sb.WriteString("- `")
		sb.WriteString(f)
		sb.WriteString("`\n")
	}

	rendered, err := glamour.Render(sb.String(), "dark")
	if err != nil {
		// Fallback to plain list if glamour fails.
		for _, f := range files {
			fmt.Fprintf(os.Stdout, "  %s\n", dimStyle.Render(f))
		}
		return
	}
	fmt.Print(rendered)
}
