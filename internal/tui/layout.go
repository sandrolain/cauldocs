package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// ─── Top-level layout renderer ────────────────────────────────────────────────

// renderLayout composes all columns and the hints bar into the final terminal output.
func renderLayout(m model) string {
	if m.width == 0 || m.height == 0 {
		return "Loading…"
	}

	var columns []string
	if m.showLeftPanel() {
		columns = append(columns, renderLeftPanel(m))
	}
	columns = append(columns, renderCenterColumn(m))
	if m.showRightPanel() {
		columns = append(columns, renderRightColumn(m))
	}

	// Wrap the column row in a fixed-size container so that any lipgloss overflow
	// in individual panels never changes the total reported dimensions.
	row := lipgloss.NewStyle().
		Width(m.width).
		MaxWidth(m.width).
		Height(m.panelH()).
		MaxHeight(m.panelH()).
		Render(lipgloss.JoinHorizontal(lipgloss.Top, columns...))

	hintsBar := renderHintsBar(m)
	return row + "\n" + hintsBar
}

// ─── Left panel: file tree ────────────────────────────────────────────────────

func renderLeftPanel(m model) string {
	w := m.leftW()
	innerW := panelInnerW(w)
	// leftInnerH already accounts for borders; reserve 1 row for the header.
	innerH := m.leftInnerH()
	headerH := 1
	listH := innerH - headerH
	if listH < 0 {
		listH = 0
	}
	focused := m.focus == focusLeft

	header := panelHeader("docs", focused)
	lines := renderFileTree(m.fileEntries, m.treeCursor, m.treeOffset, listH, innerW)
	lines = padToHeight(lines, listH, innerW)
	content := header + "\n" + lines

	return panelStyle(false, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(innerH).
		Render(content)
}

func renderFileTree(entries []string, cursor, offset, height, width int) string {
	if len(entries) == 0 {
		return dimStyle.Render("  (empty)")
	}
	visible := scrollLines(entries, offset, height)
	var sb strings.Builder
	for i, e := range visible {
		idx := offset + i
		var prefix, icon string
		if strings.HasSuffix(e, "/") {
			icon = "▸ "
			e = strings.TrimSuffix(e, "/")
		} else {
			icon = "  "
		}
		prefix = icon
		line := truncateLine(prefix+e, width)
		if idx == cursor {
			sb.WriteString(selectedStyle.Render(line))
		} else {
			sb.WriteString(dimStyle.Render(line))
		}
		if i < len(visible)-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// ─── Center column ────────────────────────────────────────────────────────────

func renderCenterColumn(m model) string {
	top := renderProgressPanel(m)
	if !m.debug {
		return top
	}
	bot := renderLogPanel(m)
	return lipgloss.JoinVertical(lipgloss.Left, top, bot)
}

func renderProgressPanel(m model) string {
	w := m.centerW()
	innerW := panelInnerW(w)
	// innerH = number of body lines available (excluding the header line)
	innerH := m.centerTopInnerH()
	focused := m.focus == focusCenter
	agentActive := m.state == stateRunning || m.state == stateWaitingInput || m.state == stateConfirmCommit

	header := buildProgressHeader(m)
	var body string

	switch {
	case m.viewerActive:
		body = renderViewer(m, innerW, innerH)
	case m.state == stateWaitingInput:
		body = renderAskForm(m, innerW, innerH)
	case m.state == stateConfirmCommit:
		body = renderCommitForm(m, innerW, innerH)
	case m.interactive && m.state == stateIdle:
		// Always show the prompt area in idle mode regardless of focus.
		body = renderProgressWithPrompt(m, innerW, innerH)
	default:
		body = renderProgressLines(m, innerW, innerH)
	}

	// Pad body to exactly innerH lines so the panel height never fluctuates.
	body = padToHeight(body, innerH, innerW)

	content := header + "\n" + body
	return panelStyle(agentActive, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(innerH + 1). // +1 for the header line
		Render(content)
}

func buildProgressHeader(m model) string {
	if m.viewerActive {
		return titleStyle.Render(" "+m.viewerTitle+" ") + dimStyle.Render("  Esc: close")
	}
	switch m.state {
	case stateRunning:
		spinner := spinnerStyle.Render(spinnerFrames[m.spinnerFrame])
		return spinner + " " + infoStyle.Render("agent running…")
	case stateWaitingInput:
		return infoStyle.Render("⟳  agent is asking a question")
	case stateConfirmCommit:
		return infoStyle.Render("💬  confirm commit")
	case stateDone:
		if m.agentErr != nil {
			return errorStyle.Render("✗  " + m.agentErr.Error())
		}
		return successStyle.Render("✓  done  (press q to quit)")
	case stateIdle:
		if m.agentErr != nil {
			return errorStyle.Render("✗  " + m.agentErr.Error())
		}
		return dimStyle.Render("○  idle")
	}
	return ""
}

// ─── Viewer (file content or diff) ───────────────────────────────────────────

func renderViewer(m model, width, height int) string {
	if len(m.viewerLines) == 0 {
		return dimStyle.Render("  (empty)")
	}
	lines := scrollLines(m.viewerLines, m.viewerOffset, height)
	var sb strings.Builder
	for i, l := range lines {
		sb.WriteString(styledViewerLine(l, width))
		if i < len(lines)-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// styledViewerLine applies diff coloring for +/-/@ lines, otherwise plain output.
func styledViewerLine(l string, width int) string {
	t := truncateLine(l, width)
	switch {
	case strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---"):
		return outputStyle.Bold(true).Render(t)
	case strings.HasPrefix(l, "+"):
		return diffAddStyle.Render(t)
	case strings.HasPrefix(l, "-"):
		return diffDelStyle.Render(t)
	case strings.HasPrefix(l, "@@"):
		return diffHunkStyle.Render(t)
	default:
		return outputStyle.Render(t)
	}
}

// ─── Progress ────────────────────────────────────────────────────────────────

func renderProgressLines(m model, width, height int) string {
	if len(m.progressLines) == 0 {
		return dimStyle.Render("  (waiting for output…)")
	}
	lines := scrollLines(m.progressLines, m.progressOffset, height)
	var sb strings.Builder
	for i, l := range lines {
		sb.WriteString(outputStyle.Render(truncateLine(l, width)))
		if i < len(lines)-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

func renderProgressWithPrompt(m model, width, height int) string {
	// Reserve 3 rows at the bottom for the prompt area: separator + hint + input.
	const inputReserve = 3
	progressH := height - inputReserve
	if progressH < 0 {
		progressH = 0
	}

	upper := renderProgressLines(m, width, progressH)
	upper = padToHeight(upper, progressH, width)

	// Build the prompt area.
	// The separator is exactly `width` columns wide.
	// The input line is `width-2` to leave room for the "> " prefix (2 columns).
	sepLine := strings.Repeat("─", width)
	hintText := truncateLine("Type your request (Enter to send):", width)
	inputLine := buildInputLine(m.promptInput, m.promptCursor, width-2)
	lower := dimStyle.Render(sepLine) + "\n" +
		dimStyle.Render(hintText) + "\n" +
		infoStyle.Render("> ") + inputLine

	return upper + "\n" + lower
}

// ─── Log panel ────────────────────────────────────────────────────────────────

func renderLogPanel(m model) string {
	w := m.centerW()
	innerW := panelInnerW(w)
	innerH := m.logInnerH()
	focused := m.focus == focusCenter

	header := panelHeader("logs", false)
	lines := scrollLines(m.logLines, m.logOffset, innerH)
	var sb strings.Builder
	for i, l := range lines {
		sb.WriteString(debugMsgStyle.Render(truncateLine(l, innerW)))
		if i < len(lines)-1 {
			sb.WriteString("\n")
		}
	}
	body := sb.String()
	if body == "" {
		body = dimStyle.Render("  (no logs)")
	}
	body = padToHeight(body, innerH, innerW)
	content := header + "\n" + body

	return panelStyle(false, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(innerH + 1).
		Render(content)
}

// ─── Right column ─────────────────────────────────────────────────────────────

func renderRightColumn(m model) string {
	top := renderChangedFilesPanel(m)
	bot := renderStatusPanel(m)
	// Wrap in a fixed-width container matching rightW() so that JoinHorizontal
	// always sees the same column width regardless of content.
	col := lipgloss.JoinVertical(lipgloss.Left, top, bot)
	return lipgloss.NewStyle().
		Width(m.rightW()).
		MaxWidth(m.rightW()).
		Height(m.panelH()).
		MaxHeight(m.panelH()).
		Render(col)
}

func renderChangedFilesPanel(m model) string {
	w := m.rightW()
	innerW := panelInnerW(w)
	innerH := m.rightTopInnerH()
	focused := m.focus == focusRight

	header := panelHeader("changed files", focused)
	var body string
	if len(m.changedFiles) == 0 {
		body = dimStyle.Render("  (none)")
	} else {
		lines := scrollLines(m.changedFiles, m.changedOffset, innerH)
		var sb strings.Builder
		for i, f := range lines {
			idx := m.changedOffset + i
			line := truncateLine("✎ "+f, innerW-2)
			if idx == m.changedCursor && focused {
				sb.WriteString(selectedStyle.Render("  " + line))
			} else {
				sb.WriteString(successStyle.Render("  " + line))
			}
			if i < len(lines)-1 {
				sb.WriteString("\n")
			}
		}
		body = sb.String()
	}
	body = padToHeight(body, innerH, innerW)
	content := header + "\n" + body

	return panelStyle(false, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(innerH + 1).
		Render(content)
}

func renderStatusPanel(m model) string {
	w := m.rightW()
	innerW := panelInnerW(w)
	innerH := m.rightBotInnerH()
	focused := m.focus == focusRight

	header := panelHeader("status", false)

	var lines []string
	if m.cfg != nil {
		lines = append(lines,
			labelStyle.Render("model  ")+dimStyle.Render(truncateLine(m.cfg.Model, innerW-9)),
			labelStyle.Render("docs   ")+dimStyle.Render(shortenPath(m.docsPath, innerW-9)),
			labelStyle.Render("type   ")+dimStyle.Render(truncateLine(m.cfg.Instructions, innerW-9)),
			labelStyle.Render("lang   ")+dimStyle.Render(truncateLine(m.cfg.Language, innerW-9)),
		)
	}
	lines = append(lines, "")
	lines = append(lines, buildAgentStatusLine(m))

	var sb strings.Builder
	for i, l := range lines {
		sb.WriteString(truncateLine(l, innerW))
		if i < len(lines)-1 {
			sb.WriteString("\n")
		}
	}
	body := sb.String()
	body = padToHeight(body, innerH, innerW)
	content := header + "\n" + body

	return panelStyle(false, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(innerH + 1).
		Render(content)
}

func buildAgentStatusLine(m model) string {
	switch m.state {
	case stateRunning:
		return infoStyle.Render("● running")
	case stateWaitingInput:
		return infoStyle.Render("? waiting input")
	case stateConfirmCommit:
		return infoStyle.Render("💬 confirm commit")
	case stateDone:
		if m.agentErr != nil {
			return errorStyle.Render("✗ error")
		}
		return successStyle.Render("✓ done")
	}
	return dimStyle.Render("○ idle")
}

// ─── Inline forms ─────────────────────────────────────────────────────────────

func renderAskForm(m model, width, height int) string {
	ask := m.pendingAsk
	if ask == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(infoStyle.Render("Question: ") + truncateLine(ask.question, width-10))
	sb.WriteString("\n")

	if len(ask.choices) > 0 {
		maxShow := height - 3
		if maxShow < 1 {
			maxShow = 1
		}
		start := 0
		if m.formSelectIdx >= maxShow {
			start = m.formSelectIdx - maxShow + 1
		}
		end := start + maxShow
		if end > len(ask.choices) {
			end = len(ask.choices)
		}
		for i := start; i < end; i++ {
			c := ask.choices[i]
			line := truncateLine(c, width-4)
			if i == m.formSelectIdx {
				sb.WriteString(selectedStyle.Render("  ▶ " + line))
			} else {
				sb.WriteString(dimStyle.Render("    " + line))
			}
			if i < end-1 {
				sb.WriteString("\n")
			}
		}
	} else {
		sb.WriteString(infoStyle.Render("> ") + buildInputLine(m.formInput, m.formCursor, width-2))
	}
	return sb.String()
}

func renderCommitForm(m model, width, height int) string {
	commit := m.pendingCommit
	if commit == nil {
		return ""
	}
	_ = height
	var sb strings.Builder
	sb.WriteString(labelStyle.Render("Commit message:"))
	sb.WriteString("\n")

	msgStyle := dimStyle
	if !m.formConfirmFocus {
		msgStyle = outputStyle
	}
	sb.WriteString(msgStyle.Render(buildInputLine(m.formInput, m.formCursor, width)))
	sb.WriteString("\n\n")

	var confirmBtn, cancelBtn string
	if m.formConfirmFocus {
		confirmBtn = selectedStyle.Render("[ ✓ Confirm ]")
		cancelBtn = dimStyle.Render("[ ✗ Cancel ]")
	} else {
		confirmBtn = dimStyle.Render("[ ✓ Confirm ]")
		cancelBtn = dimStyle.Render("[ ✗ Cancel ]")
	}
	sb.WriteString(confirmBtn + "  " + cancelBtn)
	return sb.String()
}

// ─── Context-sensitive hints bar ─────────────────────────────────────────────

type hint struct{ key, desc string }

func renderHintsBar(m model) string {
	hints := buildHints(m)
	parts := make([]string, 0, len(hints))
	for _, h := range hints {
		k := hintKeyStyle.Render(" " + h.key + " ")
		d := lipgloss.NewStyle().
			Background(colorBgHints).
			Foreground(colorFgHints).
			Render(" " + h.desc)
		parts = append(parts, k+d)
	}
	// Join all hint segments; truncate the combined text to exactly m.width visible
	// characters to prevent the bar from wrapping to a second line.
	sep := dimStyle.Background(colorBgHints).Render("  ")
	combined := strings.Join(parts, sep)
	combined = truncateLine(combined, m.width)
	return lipgloss.NewStyle().
		Background(colorBgHints).
		Width(m.width).
		MaxWidth(m.width).
		Render(combined)
}

func buildHints(m model) []hint {
	var hints []hint
	add := func(key, desc string) { hints = append(hints, hint{key, desc}) }

	switch m.state {
	case stateWaitingInput:
		if m.pendingAsk != nil && len(m.pendingAsk.choices) > 0 {
			add("↑↓", "select")
		} else {
			add("type", "answer")
		}
		add("Enter", "confirm")
		add("Esc", "cancel")
		add("Ctrl+C", "quit")
		return hints

	case stateConfirmCommit:
		add("type", "edit message")
		add("Tab", "toggle button")
		add("Enter", "confirm commit")
		add("n/Esc", "cancel")
		add("Ctrl+C", "quit")
		return hints

	case stateDone:
		add("q/Enter", "quit")
		add("Ctrl+C", "quit")
		return hints
	}

	// stateIdle / stateRunning
	if m.showLeftPanel() || m.showRightPanel() {
		add("Tab/⇧Tab", "next/prev panel")
	}

	switch m.focus {
	case focusLeft:
		add("↑↓", "navigate files")
		if m.viewerActive {
			add("Esc", "close")
		} else {
			add("Enter", "view file")
		}
	case focusRight:
		add("↑↓", "navigate")
		if m.viewerActive {
			add("Esc", "close diff")
		} else {
			add("Enter", "view diff")
		}
	default: // focusCenter
		if m.viewerActive {
			add("↑↓ PgUp/Dn", "scroll")
			add("g/G", "top/bottom")
			add("Esc", "close viewer")
		} else if m.state == stateIdle && m.interactive {
			add("Enter", "send")
			add("↑↓", "scroll output")
			add("Ctrl+U", "clear line")
		} else if m.state == stateRunning {
			add("↑↓ PgUp/Dn", "scroll output")
		}
	}

	add("Ctrl+C", "quit")
	return hints
}

// ─── Input line renderer ─────────────────────────────────────────────────────

func buildInputLine(input string, cursorPos, width int) string {
	runes := []rune(input)
	if cursorPos > len(runes) {
		cursorPos = len(runes)
	}
	before := string(runes[:cursorPos])
	var cursor, after string
	if cursorPos < len(runes) {
		cursor = cursorStyle.Render(string(runes[cursorPos : cursorPos+1]))
		after = string(runes[cursorPos+1:])
	} else {
		cursor = cursorStyle.Render("█")
		after = ""
	}
	return truncateLine(before+cursor+after, width)
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

func panelInnerW(w int) int { return max(0, w-4) }

func truncateLine(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxWidth {
		return s
	}
	return string(runes[:maxWidth-1]) + "…"
}

func padToHeight(s string, h, width int) string {
	lines := strings.Split(s, "\n")
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", width))
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

func shortenPath(p string, maxLen int) string {
	if len(p) <= maxLen {
		return p
	}
	const ellipsis = "…"
	return ellipsis + p[len(p)-(maxLen-len(ellipsis)):]
}

//nolint:unused
func statusLabel(key, value string) string {
	return fmt.Sprintf("%s %s",
		labelStyle.Render(key),
		dimStyle.Render(value),
	)
}
