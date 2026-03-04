package tui

// progressMsg carries a streaming text chunk from the running agent.
type progressMsg struct{ text string }

// logMsg carries a diagnostic log line at the given level.
type logMsg struct {
	level string
	text  string
}

// changesMsg carries the current list of files modified by the agent.
type changesMsg struct{ files []string }

// agentDoneMsg is sent when the agent goroutine finishes.
// err is nil on success.
type agentDoneMsg struct{ err error }

// askMsg is sent by the agent when it needs user input.
// respCh and errCh must be fulfilled by the TUI to unblock the agent goroutine.
type askMsg struct {
	question string
	choices  []string
	respCh   chan<- string
	errCh    chan<- error
}

// commitMsg is sent by the agent when it requests commit confirmation.
// respCh receives the confirmed commit message; errCh receives ErrUserCancelled
// if the user declines.
type commitMsg struct {
	proposed string
	respCh   chan<- string
	errCh    chan<- error
}

// inputDoneMsg is sent internally after an inline form has been submitted.
type inputDoneMsg struct{}

// fileContentMsg is sent when a file has been loaded for viewing in the center panel.
type fileContentMsg struct {
	title string
	lines []string
}

// diffContentMsg is sent when a git diff has been loaded for viewing in the center panel.
type diffContentMsg struct {
	title string
	lines []string
}

// fileTreeMsg is sent when the file tree in docsPath has been refreshed.
type fileTreeMsg struct{ entries []string }

// promptSubmitMsg is sent when the user submits a prompt in interactive idle state.
type promptSubmitMsg struct{ text string }

// tickMsg is sent by the spinner ticker to trigger animation frames.
type tickMsg struct{}
