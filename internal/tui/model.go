package tui

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"cauldocs/internal/core"
	"cauldocs/internal/core/config"
)

// programRef holds a pointer to the running tea.Program so that hook goroutines
// can send messages to the TUI after the program has started.
type programRef struct {
	p *tea.Program
}

// appState is the TUI state machine state.
type appState int

const (
	stateIdle          appState = iota // interactive: prompt input visible
	stateRunning                       // agent is running (spinner active)
	stateWaitingInput                  // agent needs user clarification
	stateConfirmCommit                 // waiting for commit confirmation
	stateDone                          // single-shot finished (or fatal error)
)

// panelFocus identifies which panel currently has keyboard focus.
type panelFocus int

const (
	focusCenter panelFocus = iota
	focusLeft
	focusRight
)

// Responsive layout thresholds.
const (
	minWidthShowLeft  = 130 // hide left panel when terminal is narrower
	minWidthShowRight = 95  // hide right column when terminal is narrower
)

// spinnerFrames is the animation sequence for the activity spinner.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// model is the Bubble Tea v2 application state.
// It implements tea.Model.
type model struct {
	// ── External dependencies ─────────────────────────────────────────────────
	ctx    context.Context
	runner core.Runner
	hooks  core.CoreHooks
	ref    *programRef
	debug  bool
	cfg    *config.Config

	// initialPrompt is non-empty only in single-shot mode (non-interactive).
	initialPrompt string
	interactive   bool

	// ── Terminal dimensions ────────────────────────────────────────────────────
	width, height int

	// ── Panel focus ────────────────────────────────────────────────────────────
	focus panelFocus

	// ── Left panel: file tree ─────────────────────────────────────────────────
	docsPath    string
	gitRoot     string
	fileEntries []string
	treeCursor  int
	treeOffset  int

	// ── Center panel: unified content viewer (file or diff) ──────────────────
	// When viewerActive is true the viewer replaces the progress output.
	viewerActive bool
	viewerTitle  string
	viewerLines  []string
	viewerOffset int

	// ── Center top: streaming progress / workflow ──────────────────────────────
	progressLines  []string
	progressOffset int

	// ── Center bottom: debug log ──────────────────────────────────────────────
	logLines  []string
	logOffset int

	// ── Right panel: changed files ────────────────────────────────────────────
	changedFiles  []string
	changedCursor int
	changedOffset int

	// ── Application state ─────────────────────────────────────────────────────
	state        appState
	agentStatus  string // human-readable status line
	agentErr     error
	spinnerFrame int

	// ── Interactive prompt input (stateIdle, focusCenter) ─────────────────────
	promptInput  string
	promptCursor int

	// ── Inline form (stateWaitingInput / stateConfirmCommit) ──────────────────
	pendingAsk       *askMsg
	pendingCommit    *commitMsg
	formInput        string
	formCursor       int
	formSelectIdx    int
	formConfirmFocus bool
}

// newModel initialises a model for use inside a tea.Program.
func newModel(
	ctx context.Context,
	ref *programRef,
	runner core.Runner,
	hooks core.CoreHooks,
	cfg *config.Config,
	docsPath string,
	initialPrompt string,
	debug bool,
) model {
	interactive := initialPrompt == ""
	return model{
		ctx:           ctx,
		ref:           ref,
		runner:        runner,
		hooks:         hooks,
		cfg:           cfg,
		docsPath:      docsPath,
		gitRoot:       findGitRoot(docsPath),
		initialPrompt: initialPrompt,
		interactive:   interactive,
		debug:         debug,
		agentStatus:   "idle",
		state:         stateIdle,
		focus:         focusCenter,
	}
}

// ─── tea.Model interface ─────────────────────────────────────────────────────

// Init is called once at program start.
func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.cmdScanFileTree()}
	if m.initialPrompt != "" {
		p := m.initialPrompt
		cmds = append(cmds, func() tea.Msg { return promptSubmitMsg{text: p} })
	}
	return tea.Batch(cmds...)
}

// Update processes incoming messages and returns the updated model and optional command.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		// If the focused panel becomes hidden, fall back to center.
		if !m.showLeftPanel() && m.focus == focusLeft {
			m.focus = focusCenter
		}
		if !m.showRightPanel() && m.focus == focusRight {
			m.focus = focusCenter
		}
		return m, nil

	case tickMsg:
		if m.state == stateRunning {
			m.spinnerFrame = (m.spinnerFrame + 1) % len(spinnerFrames)
			return m, tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
		}
		return m, nil

	case fileTreeMsg:
		m.fileEntries = msg.entries
		return m, nil

	case progressMsg:
		appendStreamText(&m.progressLines, msg.text)
		m.progressOffset = maxScroll(m.progressLines, m.centerTopInnerH())
		return m, nil

	case logMsg:
		m.logLines = append(m.logLines, logLevelPrefix(msg.level)+msg.text)
		m.logOffset = maxScroll(m.logLines, m.logInnerH())
		return m, nil

	case changesMsg:
		m.changedFiles = msg.files
		m.changedCursor = 0
		m.changedOffset = 0
		return m, m.cmdScanFileTree()

	case agentDoneMsg:
		if msg.err != nil {
			m.agentStatus = "error: " + msg.err.Error()
			m.agentErr = msg.err
		} else {
			m.agentStatus = "idle"
		}
		if m.interactive {
			m.state = stateIdle
		} else {
			m.state = stateDone
		}
		return m, nil

	case askMsg:
		m.state = stateWaitingInput
		pending := msg
		m.pendingAsk = &pending
		m.formInput = ""
		m.formCursor = 0
		m.formSelectIdx = 0
		return m, nil

	case commitMsg:
		m.state = stateConfirmCommit
		pending := msg
		m.pendingCommit = &pending
		m.formInput = msg.proposed
		m.formCursor = len(msg.proposed)
		m.formConfirmFocus = false
		return m, nil

	case fileContentMsg:
		m.viewerActive = true
		m.viewerTitle = msg.title
		m.viewerLines = msg.lines
		m.viewerOffset = 0
		// Switch focus to center so the viewer is immediately scrollable.
		m.focus = focusCenter
		return m, nil

	case diffContentMsg:
		m.viewerActive = true
		m.viewerTitle = msg.title
		m.viewerLines = msg.lines
		m.viewerOffset = 0
		m.focus = focusCenter
		return m, nil

	case promptSubmitMsg:
		return m.startAgent(msg.text)

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

// View renders the full TUI layout.
func (m model) View() tea.View {
	v := tea.NewView(renderLayout(m))
	v.AltScreen = true
	v.WindowTitle = "cauldocs"
	return v
}

// ─── State machine transitions ───────────────────────────────────────────────

func (m model) startAgent(prompt string) (tea.Model, tea.Cmd) {
	// Wrap the raw user content as an explicit documentation-integration request.
	// The underlying intent is always to incorporate the provided information into
	// the project docs (existing files or new ones), so we make that explicit to
	// the agent so that any raw text, paste, or file content is handled correctly.
	wrappedPrompt := "Integrate the following information into the project documentation." +
		" Add it to existing files or create new ones as most appropriate, following" +
		" the structure and conventions already in use:\n\n" + prompt

	m.state = stateRunning
	m.progressLines = nil
	m.progressOffset = 0
	m.agentStatus = "running"
	m.agentErr = nil
	m.spinnerFrame = 0
	m.promptInput = ""
	m.promptCursor = 0
	m.viewerActive = false // close any open viewer when agent starts

	ctx := m.ctx
	runner := m.runner
	hooks := m.hooks
	return m, tea.Batch(
		tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} }),
		func() tea.Msg {
			err := runner.Run(ctx, wrappedPrompt, hooks)
			return agentDoneMsg{err: err}
		},
	)
}

// ─── Key handling ─────────────────────────────────────────────────────────────

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Form states capture all input.
	switch m.state {
	case stateWaitingInput:
		return m.handleKeyWaitingInput(msg)
	case stateConfirmCommit:
		return m.handleKeyConfirmCommit(msg)
	case stateDone:
		if msg.String() == "ctrl+c" || msg.String() == "q" || msg.String() == "enter" {
			return m, tea.Quit
		}
		return m, nil
	}

	// Global quit.
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	// Tab / Shift+Tab: cycle panel focus.
	if msg.String() == "tab" || msg.String() == "shift+tab" {
		dir := +1
		if msg.String() == "shift+tab" {
			dir = -1
		}
		m.focus = m.cycleFocus(dir)
		return m, nil
	}

	// Esc: close viewer and return focus to center.
	if msg.String() == "esc" {
		m.viewerActive = false
		m.focus = focusCenter
		return m, nil
	}

	// Dispatch to focused panel.
	switch m.focus {
	case focusLeft:
		return m.handleKeyLeft(msg)
	case focusRight:
		return m.handleKeyRight(msg)
	default:
		return m.handleKeyCenter(msg)
	}
}

// cycleFocus returns the next (dir=+1) or previous (dir=-1) visible panel.
// Cycle order: Left → Center → Right → Left
func (m model) cycleFocus(dir int) panelFocus {
	all := []panelFocus{focusLeft, focusCenter, focusRight}
	var visible []panelFocus
	for _, p := range all {
		switch p {
		case focusLeft:
			if m.showLeftPanel() {
				visible = append(visible, p)
			}
		case focusRight:
			if m.showRightPanel() {
				visible = append(visible, p)
			}
		default:
			visible = append(visible, p)
		}
	}
	if len(visible) <= 1 {
		return focusCenter
	}
	idx := 0
	for i, p := range visible {
		if p == m.focus {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(visible)) % len(visible)
	return visible[idx]
}

// ─── Per-panel key handlers ───────────────────────────────────────────────────

func (m model) handleKeyCenter(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	visH := m.centerTopInnerH()

	// Viewer scroll mode.
	if m.viewerActive {
		switch msg.String() {
		case "up", "k":
			m.viewerOffset = max(0, m.viewerOffset-1)
		case "down", "j":
			m.viewerOffset = min(m.viewerOffset+1, maxScroll(m.viewerLines, visH))
		case "pgup":
			m.viewerOffset = max(0, m.viewerOffset-visH/2)
		case "pgdown":
			m.viewerOffset = min(m.viewerOffset+visH/2, maxScroll(m.viewerLines, visH))
		case "g", "home":
			m.viewerOffset = 0
		case "G", "end":
			m.viewerOffset = maxScroll(m.viewerLines, visH)
		}
		return m, nil
	}

	switch m.state {
	case stateRunning:
		switch msg.String() {
		case "up", "k":
			m.progressOffset = max(0, m.progressOffset-1)
		case "down", "j":
			m.progressOffset = min(m.progressOffset+1, maxScroll(m.progressLines, visH))
		case "pgup":
			m.progressOffset = max(0, m.progressOffset-visH/2)
		case "pgdown":
			m.progressOffset = maxScroll(m.progressLines, visH)
		}
		return m, nil
	case stateIdle:
		return m.handleKeyIdle(msg)
	}
	return m, nil
}

func (m model) handleKeyLeft(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(m.fileEntries)
	visH := m.leftInnerH() - 1 // subtract 1 for the header line
	if visH < 1 {
		visH = 1
	}

	switch msg.String() {
	case "up", "k":
		if m.treeCursor > 0 {
			m.treeCursor--
			if m.treeCursor < m.treeOffset {
				m.treeOffset = m.treeCursor
			}
		}
	case "down", "j":
		if m.treeCursor < n-1 {
			m.treeCursor++
			if m.treeCursor >= m.treeOffset+visH {
				m.treeOffset = m.treeCursor - visH + 1
			}
		}
	case "pgup":
		m.treeCursor = max(0, m.treeCursor-visH)
		if m.treeCursor < m.treeOffset {
			m.treeOffset = m.treeCursor
		}
	case "pgdown":
		m.treeCursor = min(n-1, m.treeCursor+visH)
		if m.treeCursor >= m.treeOffset+visH {
			m.treeOffset = m.treeCursor - visH + 1
		}
	case "enter":
		if n == 0 || m.treeCursor >= n {
			return m, nil
		}
		entry := m.fileEntries[m.treeCursor]
		if strings.HasSuffix(entry, "/") {
			return m, nil // directory: skip
		}
		absPath := filepath.Join(m.docsPath, entry)
		return m, m.cmdLoadFileContent(absPath, entry)
	}
	return m, nil
}

func (m model) handleKeyRight(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(m.changedFiles)
	visH := m.rightTopInnerH() - 1
	if visH < 1 {
		visH = 1
	}

	switch msg.String() {
	case "up", "k":
		if m.changedCursor > 0 {
			m.changedCursor--
			if m.changedCursor < m.changedOffset {
				m.changedOffset = m.changedCursor
			}
		}
	case "down", "j":
		if m.changedCursor < n-1 {
			m.changedCursor++
			if m.changedCursor >= m.changedOffset+visH {
				m.changedOffset = m.changedCursor - visH + 1
			}
		}
	case "enter":
		if n == 0 || m.changedCursor >= n {
			return m, nil
		}
		relPath := m.changedFiles[m.changedCursor]
		return m, m.cmdLoadDiff(relPath)
	}
	return m, nil
}

func (m model) handleKeyIdle(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		prompt := strings.TrimSpace(m.promptInput)
		if prompt == "" {
			return m, nil
		}
		return m.startAgent(prompt)
	case "backspace":
		runes := []rune(m.promptInput)
		if m.promptCursor > 0 {
			m.promptCursor--
			runes = append(runes[:m.promptCursor], runes[m.promptCursor+1:]...)
			m.promptInput = string(runes)
		}
	case "left":
		if m.promptCursor > 0 {
			m.promptCursor--
		}
	case "right":
		if m.promptCursor < len([]rune(m.promptInput)) {
			m.promptCursor++
		}
	case "ctrl+a", "home":
		m.promptCursor = 0
	case "ctrl+e", "end":
		m.promptCursor = len([]rune(m.promptInput))
	case "ctrl+u":
		runes := []rune(m.promptInput)
		m.promptInput = string(runes[m.promptCursor:])
		m.promptCursor = 0
	case " ":
		// Space must be handled explicitly because some terminal backends
		// represent it differently in msg.String().
		runes := []rune(m.promptInput)
		runes = append(runes[:m.promptCursor], append([]rune{' '}, runes[m.promptCursor:]...)...)
		m.promptInput = string(runes)
		m.promptCursor++
	case "up":
		m.progressOffset = max(0, m.progressOffset-1)
	case "down":
		m.progressOffset = min(m.progressOffset+1, maxScroll(m.progressLines, m.centerTopInnerH()))
	case "pgup":
		m.progressOffset = max(0, m.progressOffset-m.centerTopInnerH()/2)
	case "pgdown":
		m.progressOffset = maxScroll(m.progressLines, m.centerTopInnerH())
	default:
		k := msg.String()
		if len(k) == 1 && isPrintable(rune(k[0])) {
			runes := []rune(m.promptInput)
			runes = append(runes[:m.promptCursor], append([]rune{rune(k[0])}, runes[m.promptCursor:]...)...)
			m.promptInput = string(runes)
			m.promptCursor++
		}
	}
	return m, nil
}

func (m model) handleKeyWaitingInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	ask := m.pendingAsk
	if ask == nil {
		return m, nil
	}
	if len(ask.choices) > 0 {
		switch msg.String() {
		case "ctrl+c", "esc":
			m.state = stateRunning
			m.pendingAsk = nil
			go func() { ask.errCh <- ErrUserCancelled }()
		case "up", "k":
			if m.formSelectIdx > 0 {
				m.formSelectIdx--
			}
		case "down", "j":
			if m.formSelectIdx < len(ask.choices)-1 {
				m.formSelectIdx++
			}
		case "enter":
			answer := ask.choices[m.formSelectIdx]
			m.state = stateRunning
			m.pendingAsk = nil
			go func() { ask.respCh <- answer }()
		}
	} else {
		switch msg.String() {
		case "ctrl+c", "esc":
			m.state = stateRunning
			m.pendingAsk = nil
			go func() { ask.errCh <- ErrUserCancelled }()
		case "enter":
			answer := m.formInput
			m.state = stateRunning
			m.pendingAsk = nil
			go func() { ask.respCh <- answer }()
		case " ":
			runes := []rune(m.formInput)
			runes = append(runes[:m.formCursor], append([]rune{' '}, runes[m.formCursor:]...)...)
			m.formInput = string(runes)
			m.formCursor++
		case "backspace":
			runes := []rune(m.formInput)
			if m.formCursor > 0 {
				m.formCursor--
				runes = append(runes[:m.formCursor], runes[m.formCursor+1:]...)
				m.formInput = string(runes)
			}
		case "left":
			if m.formCursor > 0 {
				m.formCursor--
			}
		case "right":
			if m.formCursor < len([]rune(m.formInput)) {
				m.formCursor++
			}
		case "ctrl+a", "home":
			m.formCursor = 0
		case "ctrl+e", "end":
			m.formCursor = len([]rune(m.formInput))
		default:
			k := msg.String()
			if len(k) == 1 && isPrintable(rune(k[0])) {
				runes := []rune(m.formInput)
				runes = append(runes[:m.formCursor], append([]rune{rune(k[0])}, runes[m.formCursor:]...)...)
				m.formInput = string(runes)
				m.formCursor++
			}
		}
	}
	return m, nil
}

func (m model) handleKeyConfirmCommit(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	commit := m.pendingCommit
	if commit == nil {
		return m, nil
	}
	switch msg.String() {
	case "ctrl+c":
		m.state = stateRunning
		m.pendingCommit = nil
		go func() { commit.errCh <- ErrUserCancelled }()
		return m, nil
	case "tab":
		m.formConfirmFocus = !m.formConfirmFocus
	case "esc", "n", "N":
		if m.formConfirmFocus {
			m.state = stateRunning
			m.pendingCommit = nil
			go func() { commit.errCh <- ErrUserCancelled }()
		}
	case "enter":
		if m.formConfirmFocus {
			answer := m.formInput
			m.state = stateRunning
			m.pendingCommit = nil
			go func() { commit.respCh <- answer }()
		}
	case " ":
		if !m.formConfirmFocus {
			runes := []rune(m.formInput)
			runes = append(runes[:m.formCursor], append([]rune{' '}, runes[m.formCursor:]...)...)
			m.formInput = string(runes)
			m.formCursor++
		}
	case "backspace":
		if !m.formConfirmFocus {
			runes := []rune(m.formInput)
			if m.formCursor > 0 {
				m.formCursor--
				runes = append(runes[:m.formCursor], runes[m.formCursor+1:]...)
				m.formInput = string(runes)
			}
		}
	case "left":
		if !m.formConfirmFocus && m.formCursor > 0 {
			m.formCursor--
		}
	case "right":
		if !m.formConfirmFocus && m.formCursor < len([]rune(m.formInput)) {
			m.formCursor++
		}
	default:
		if !m.formConfirmFocus {
			k := msg.String()
			if len(k) == 1 && isPrintable(rune(k[0])) {
				runes := []rune(m.formInput)
				runes = append(runes[:m.formCursor], append([]rune{rune(k[0])}, runes[m.formCursor:]...)...)
				m.formInput = string(runes)
				m.formCursor++
			}
		}
	}
	return m, nil
}

// ─── Commands ────────────────────────────────────────────────────────────────

func (m model) cmdScanFileTree() tea.Cmd {
	root := m.docsPath
	return func() tea.Msg {
		return fileTreeMsg{entries: scanDocTree(root)}
	}
}

func (m model) cmdLoadFileContent(absPath, displayName string) tea.Cmd {
	return func() tea.Msg {
		data, err := os.ReadFile(absPath) //nolint:gosec
		if err != nil {
			return fileContentMsg{
				title: "file: " + displayName,
				lines: []string{"error reading file: " + err.Error()},
			}
		}
		return fileContentMsg{
			title: "file: " + displayName,
			lines: strings.Split(string(data), "\n"),
		}
	}
}

func (m model) cmdLoadDiff(relPath string) tea.Cmd {
	root := m.gitRoot
	return func() tea.Msg {
		// Try staged+unstaged vs HEAD.
		cmd := exec.Command("git", "diff", "HEAD", "--", relPath) //nolint:gosec
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		if strings.TrimSpace(string(out)) == "" {
			// New/untracked file: try cached diff.
			cmd2 := exec.Command("git", "diff", "--cached", "--", relPath) //nolint:gosec
			cmd2.Dir = root
			out2, _ := cmd2.CombinedOutput()
			out = out2
		}
		text := strings.TrimRight(string(out), "\n")
		var lines []string
		if text == "" {
			lines = []string{"(no diff available)"}
		} else {
			lines = strings.Split(text, "\n")
		}
		return diffContentMsg{
			title: "diff: " + relPath,
			lines: lines,
		}
	}
}

// ─── Dimension helpers ────────────────────────────────────────────────────────

const (
	leftWidthPct  = 22
	rightWidthPct = 28
	centerTopHPct = 70
	rightTopHPct  = 60
)

// panelH is the height available to panels (total height minus 1 row for the hints bar).
func (m model) panelH() int { return max(1, m.height-1) }

func (m model) showLeftPanel() bool  { return m.width >= minWidthShowLeft }
func (m model) showRightPanel() bool { return m.width >= minWidthShowRight }

func (m model) leftW() int {
	if !m.showLeftPanel() {
		return 0
	}
	return m.width * leftWidthPct / 100
}

func (m model) rightW() int {
	if !m.showRightPanel() {
		return 0
	}
	return m.width * rightWidthPct / 100
}

func (m model) centerW() int { return max(0, m.width-m.leftW()-m.rightW()) }

func (m model) centerTopH() int {
	if m.debug {
		return m.panelH() * centerTopHPct / 100
	}
	return m.panelH()
}

func (m model) centerBotH() int {
	if !m.debug {
		return 0
	}
	return max(0, m.panelH()-m.centerTopH())
}

func (m model) rightTopH() int { return m.panelH() * rightTopHPct / 100 }
func (m model) rightBotH() int { return max(0, m.panelH()-m.rightTopH()) }

// Inner content heights (subtract borders 2 and header 1).
func (m model) centerTopInnerH() int { return max(0, m.centerTopH()-3) }
func (m model) logInnerH() int       { return max(0, m.centerBotH()-3) }
func (m model) leftInnerH() int      { return max(0, m.panelH()-2) } // border only, no header row
func (m model) rightTopInnerH() int  { return max(0, m.rightTopH()-3) }
func (m model) rightBotInnerH() int  { return max(0, m.rightBotH()-3) }

// ─── Utility functions ────────────────────────────────────────────────────────

// appendStreamText appends streaming text (which may contain newlines mid-chunk)
// to the lines slice, extending the last line if needed.
func appendStreamText(lines *[]string, text string) {
	if text == "" {
		return
	}
	if len(*lines) == 0 {
		*lines = []string{""}
	}
	parts := strings.SplitAfter(text, "\n")
	for i, part := range parts {
		if i == 0 {
			(*lines)[len(*lines)-1] += part
		} else if part != "" {
			*lines = append(*lines, part)
		}
	}
}

// scanDocTree returns a flat list of relative paths inside root,
// with directories shown first (ending in /).
func scanDocTree(root string) []string {
	if root == "" {
		return nil
	}
	var entries []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return nil
		}
		if strings.HasPrefix(filepath.Base(rel), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			entries = append(entries, rel+"/")
		} else {
			entries = append(entries, rel)
		}
		return nil
	})
	return entries
}

// findGitRoot walks up from start until it finds a directory containing .git.
func findGitRoot(start string) string {
	dir := start
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return start // reached filesystem root; use start as fallback
		}
		dir = parent
	}
}

// maxScroll returns the maximum scroll offset given a slice of lines and a visible height.
func maxScroll(lines []string, visibleH int) int {
	if len(lines) <= visibleH {
		return 0
	}
	return len(lines) - visibleH
}

// isPrintable reports whether r is a printable non-control character.
func isPrintable(r rune) bool {
	return unicode.IsPrint(r) && !unicode.IsControl(r)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
