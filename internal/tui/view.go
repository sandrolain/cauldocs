package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/glamour"
)

// RunView starts a standalone docs viewer TUI.
// The left panel shows the file tree (rooted at docsPath) and the right panel
// shows the glamour-rendered content of the selected file.
func RunView(ctx context.Context, docsPath string) error {
	m := newViewModel(ctx, docsPath)
	p := tea.NewProgram(m, tea.WithContext(ctx))
	_, err := p.Run()
	return err
}

// ─── Message types ────────────────────────────────────────────────────────────

// viewTreeMsg carries the scanned file entries for the docs tree.
type viewTreeMsg struct{ entries []string }

// viewContentMsg carries the rendered content lines of an opened file.
type viewContentMsg struct {
	displayPath string
	lines       []string
}

// ─── Focus ────────────────────────────────────────────────────────────────────

type viewFocus int

const (
	viewFocusLeft viewFocus = iota
	viewFocusRight
)

// ─── Model ────────────────────────────────────────────────────────────────────

type viewModel struct {
	ctx      context.Context
	docsPath string

	// Left panel: file tree.
	fileEntries []string
	cursor      int
	treeOffset  int

	// Right panel: rendered content.
	displayPath   string
	contentLines  []string
	contentOffset int

	focus  viewFocus
	width  int
	height int
}

func newViewModel(ctx context.Context, docsPath string) viewModel {
	return viewModel{
		ctx:      ctx,
		docsPath: docsPath,
		focus:    viewFocusLeft,
	}
}

// ─── tea.Model ────────────────────────────────────────────────────────────────

func (m viewModel) Init() tea.Cmd {
	return m.cmdScanTree()
}

func (m viewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case viewTreeMsg:
		m.fileEntries = msg.entries
		// Auto-open first non-directory entry.
		for i, e := range m.fileEntries {
			if !strings.HasSuffix(e, "/") {
				m.cursor = i
				return m, m.cmdOpenEntry(i)
			}
		}
		return m, nil

	case viewContentMsg:
		m.displayPath = msg.displayPath
		m.contentLines = msg.lines
		m.contentOffset = 0
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m viewModel) handleKey(msg tea.KeyMsg) (viewModel, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "tab":
		if m.focus == viewFocusLeft {
			m.focus = viewFocusRight
		} else {
			m.focus = viewFocusLeft
		}

	case "up", "k":
		if m.focus == viewFocusLeft {
			if m.cursor > 0 {
				m.cursor--
				m.treeOffset = viewAdjustOffset(m.cursor, m.treeOffset, m.treeH())
			}
		} else {
			if m.contentOffset > 0 {
				m.contentOffset--
			}
		}

	case "down", "j":
		if m.focus == viewFocusLeft {
			if m.cursor < len(m.fileEntries)-1 {
				m.cursor++
				m.treeOffset = viewAdjustOffset(m.cursor, m.treeOffset, m.treeH())
			}
		} else {
			top := maxScroll(m.contentLines, m.contentH())
			if m.contentOffset < top {
				m.contentOffset++
			}
		}

	case "pgup":
		if m.focus == viewFocusRight {
			m.contentOffset -= m.contentH()
			if m.contentOffset < 0 {
				m.contentOffset = 0
			}
		} else {
			m.cursor -= m.treeH()
			if m.cursor < 0 {
				m.cursor = 0
			}
			m.treeOffset = viewAdjustOffset(m.cursor, m.treeOffset, m.treeH())
		}

	case "pgdown":
		if m.focus == viewFocusRight {
			m.contentOffset += m.contentH()
			top := maxScroll(m.contentLines, m.contentH())
			if m.contentOffset > top {
				m.contentOffset = top
			}
		} else {
			m.cursor += m.treeH()
			if m.cursor >= len(m.fileEntries) {
				m.cursor = max(0, len(m.fileEntries)-1)
			}
			m.treeOffset = viewAdjustOffset(m.cursor, m.treeOffset, m.treeH())
		}

	case "g":
		if m.focus == viewFocusRight {
			m.contentOffset = 0
		} else {
			m.cursor = 0
			m.treeOffset = 0
		}

	case "G":
		if m.focus == viewFocusRight {
			m.contentOffset = maxScroll(m.contentLines, m.contentH())
		} else {
			m.cursor = max(0, len(m.fileEntries)-1)
			m.treeOffset = viewAdjustOffset(m.cursor, m.treeOffset, m.treeH())
		}

	case "enter":
		if m.focus == viewFocusLeft {
			return m, m.cmdOpenEntry(m.cursor)
		}
	}
	return m, nil
}

func (m viewModel) View() tea.View {
	if m.width == 0 || m.height == 0 {
		v := tea.NewView("Loading…")
		v.AltScreen = true
		v.WindowTitle = "cauldocs view"
		return v
	}

	left := m.renderTree()
	right := m.renderContent()
	row := lipgloss.NewStyle().
		Width(m.width).
		MaxWidth(m.width).
		Height(m.panelH()).
		MaxHeight(m.panelH()).
		Render(lipgloss.JoinHorizontal(lipgloss.Top, left, right))

	v := tea.NewView(row + "\n" + m.renderHintsBar())
	v.AltScreen = true
	v.WindowTitle = "cauldocs view"
	return v
}

// ─── Rendering ────────────────────────────────────────────────────────────────

func (m viewModel) renderTree() string {
	w := m.leftW()
	innerW := panelInnerW(w)
	h := m.treeH()
	focused := m.focus == viewFocusLeft

	header := panelHeader("docs", focused)
	body := renderFileTree(m.fileEntries, m.cursor, m.treeOffset, h, innerW)
	body = padToHeight(body, h, innerW)
	content := header + "\n" + body

	return panelStyle(false, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(h + 1). // +1 for header line
		Render(content)
}

func (m viewModel) renderContent() string {
	w := m.rightW()
	innerW := panelInnerW(w)
	h := m.contentH()
	focused := m.focus == viewFocusRight

	title := m.displayPath
	if title == "" {
		title = "(no file selected)"
	}
	header := panelHeader(title, focused)

	var body string
	if len(m.contentLines) == 0 {
		body = dimStyle.Render("  (empty)")
	} else {
		visible := scrollLines(m.contentLines, m.contentOffset, h)
		var sb strings.Builder
		for i, l := range visible {
			sb.WriteString(truncateLine(l, innerW))
			if i < len(visible)-1 {
				sb.WriteString("\n")
			}
		}
		body = sb.String()
	}
	body = padToHeight(body, h, innerW)
	content := header + "\n" + body

	return panelStyle(false, focused).
		Width(innerW).
		MaxWidth(innerW).
		Height(h + 1). // +1 for header line
		Render(content)
}

func (m viewModel) renderHintsBar() string {
	parts := []string{
		viewHintPart("Tab", "switch panel"),
		viewHintPart("j/k", "navigate"),
		viewHintPart("Enter", "open file"),
		viewHintPart("g/G", "top/bottom"),
		viewHintPart("PgUp/Dn", "page scroll"),
		viewHintPart("q", "quit"),
	}
	sep := dimStyle.Background(colorBgHints).Render("  ")
	combined := strings.Join(parts, sep)
	combined = truncateLine(combined, m.width)
	return lipgloss.NewStyle().
		Background(colorBgHints).
		Width(m.width).
		MaxWidth(m.width).
		Render(combined)
}

func viewHintPart(key, desc string) string {
	k := hintKeyStyle.Render(" " + key + " ")
	d := lipgloss.NewStyle().
		Background(colorBgHints).
		Foreground(colorFgHints).
		Render(" " + desc)
	return k + d
}

// ─── Commands ────────────────────────────────────────────────────────────────

func (m viewModel) cmdScanTree() tea.Cmd {
	root := m.docsPath
	return func() tea.Msg {
		return viewTreeMsg{entries: scanDocTree(root)}
	}
}

func (m viewModel) cmdOpenEntry(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.fileEntries) {
		return nil
	}
	entry := m.fileEntries[idx]
	if strings.HasSuffix(entry, "/") {
		return nil // skip directories
	}
	docsPath := m.docsPath
	return func() tea.Msg {
		absPath := filepath.Join(docsPath, entry)
		data, err := os.ReadFile(absPath) //nolint:gosec
		if err != nil {
			return viewContentMsg{
				displayPath: entry,
				lines:       []string{"error reading file: " + err.Error()},
			}
		}
		content := string(data)
		if strings.HasSuffix(strings.ToLower(entry), ".md") {
			rendered, renderErr := glamour.Render(content, "dark")
			if renderErr == nil {
				content = rendered
			}
		}
		lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
		return viewContentMsg{displayPath: entry, lines: lines}
	}
}

// ─── Dimension helpers ────────────────────────────────────────────────────────

const viewLeftWidthPct = 30

func (m viewModel) panelH() int   { return max(1, m.height-1) }
func (m viewModel) leftW() int    { return m.width * viewLeftWidthPct / 100 }
func (m viewModel) rightW() int   { return max(0, m.width-m.leftW()) }
func (m viewModel) treeH() int    { return max(0, m.panelH()-3) } // borders(2) + header(1)
func (m viewModel) contentH() int { return max(0, m.panelH()-3) }

// viewAdjustOffset keeps the cursor visible within the scrollable viewport.
func viewAdjustOffset(cursor, offset, visible int) int {
	if cursor < offset {
		return cursor
	}
	if cursor >= offset+visible {
		return cursor - visible + 1
	}
	return offset
}
