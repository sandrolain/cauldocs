package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Panel color palette.
var (
	colorPurple  = lipgloss.Color("99")
	colorGreen   = lipgloss.Color("42")
	colorRed     = lipgloss.Color("196")
	colorCyan    = lipgloss.Color("33")
	colorGold    = lipgloss.Color("220")
	colorGray    = lipgloss.Color("252")
	colorDimGray = lipgloss.Color("241")
	colorPink    = lipgloss.Color("205")
	colorBlue    = lipgloss.Color("39")
	colorBgHints = lipgloss.Color("235")
	colorFgHints = lipgloss.Color("244")
	colorFgKey   = lipgloss.Color("252")
)

// ─── Text styles ──────────────────────────────────────────────────────────────

var (
	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(colorPurple)
	successStyle = lipgloss.NewStyle().Foreground(colorGreen)
	errorStyle   = lipgloss.NewStyle().Foreground(colorRed)
	dimStyle     = lipgloss.NewStyle().Faint(true)
	infoStyle    = lipgloss.NewStyle().Foreground(colorCyan)
	hintStyle    = lipgloss.NewStyle().Faint(true).Italic(true)
	spinnerStyle = lipgloss.NewStyle().Foreground(colorPink)
	outputStyle  = lipgloss.NewStyle().Foreground(colorGray)
	labelStyle   = lipgloss.NewStyle().Bold(true).Foreground(colorGold)

	// debugMsgStyle is applied to the message body of diagnostic log lines.
	debugMsgStyle = lipgloss.NewStyle().Faint(true)

	// cursorStyle is applied to the interactive prompt cursor indicator.
	cursorStyle = lipgloss.NewStyle().Foreground(colorPink).Bold(true)

	// selectedStyle is applied to the currently selected item in lists.
	selectedStyle = lipgloss.NewStyle().Foreground(colorCyan).Bold(true)

	// hintKeyStyle is applied to key names in the hint bar (e.g. "[Tab]").
	hintKeyStyle = lipgloss.NewStyle().
			Background(colorBgHints).
			Foreground(colorFgKey).
			Bold(true)

	// diffAddStyle / diffDelStyle are applied to diff +/- lines.
	diffAddStyle  = lipgloss.NewStyle().Foreground(colorGreen)
	diffDelStyle  = lipgloss.NewStyle().Foreground(colorRed)
	diffHunkStyle = lipgloss.NewStyle().Foreground(colorCyan).Faint(true)
)

// ─── Panel styles ─────────────────────────────────────────────────────────────

// panelStyle returns a bordered style for a panel.
// focused = has keyboard focus (cyan border), active = agent is active (purple border).
func panelStyle(active, focused bool) lipgloss.Style {
	border := lipgloss.RoundedBorder()
	s := lipgloss.NewStyle().
		BorderStyle(border).
		Padding(0, 1)
	switch {
	case focused:
		return s.BorderForeground(colorCyan)
	case active:
		return s.BorderForeground(colorPurple)
	default:
		return s.BorderForeground(colorDimGray)
	}
}

// panelHeaderStyle returns a styled panel header string.
func panelHeader(title string, active bool) string {
	if active {
		return titleStyle.Render(" " + title + " ")
	}
	return dimStyle.Render(" " + title + " ")
}

// logLevelPrefix returns a styled prefix string for the given log level.
func logLevelPrefix(level string) string {
	colors := map[string]color.Color{
		"debug": colorDimGray,
		"info":  colorBlue,
		"warn":  colorGold,
		"error": colorRed,
	}
	c, ok := colors[level]
	if !ok {
		c = colorDimGray
	}
	return lipgloss.NewStyle().
		Foreground(c).
		Faint(level == "debug").
		Render("  [" + level + "] ")
}

// truncateLines returns at most maxLines from the end of lines.
func truncateLines(lines []string, maxLines int) []string {
	if len(lines) <= maxLines {
		return lines
	}
	return lines[len(lines)-maxLines:]
}

// scrollLines returns a window of lines starting at offset, clamped to maxLines.
func scrollLines(lines []string, offset, maxLines int) []string {
	if len(lines) == 0 || maxLines <= 0 {
		return nil
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(lines) {
		offset = len(lines) - 1
	}
	end := offset + maxLines
	if end > len(lines) {
		end = len(lines)
	}
	return lines[offset:end]
}
