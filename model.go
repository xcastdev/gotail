package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ---------------------------------------------------------------------------
// Tunables
// ---------------------------------------------------------------------------

const (
	defaultTailLines = 200
	backfillBatch    = 200
	maxMemoryLines   = 4000
	pollInterval     = time.Second
)

// ---------------------------------------------------------------------------
// Focus targets
// ---------------------------------------------------------------------------

type focusTarget int

const (
	focusPath focusTarget = iota
	focusTail
	focusList
	focusView
	focusCount // sentinel – used for modular arithmetic
)

// ---------------------------------------------------------------------------
// Messages
// ---------------------------------------------------------------------------

type scanMsg struct {
	root  string
	files []string
	err   error
}

type loadMsg struct {
	path     string
	lines    []logLine
	start    int64
	end      int64
	fileInfo os.FileInfo // identity snapshot for rotation detection
	err      error
}

type backfillMsg struct {
	path     string
	lines    []logLine
	newStart int64
	err      error
}

type pollMsg struct {
	path      string
	lines     []logLine
	newEOF    int64
	truncated bool
	err       error
}

type tickMsg time.Time

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

func tickCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func scanLogsCmd(root string, maxDepth int) tea.Cmd {
	return func() tea.Msg {
		files, err := scanLogs(root, maxDepth)
		return scanMsg{root: root, files: files, err: err}
	}
}

func loadTailCmd(path string, n int, lineBudget int, byteBudget int64) tea.Cmd {
	if n > lineBudget {
		n = lineBudget
	}
	return func() tea.Msg {
		lines, start, end, err := readLastNLines(path, n)
		if err != nil {
			return loadMsg{path: path, err: err}
		}
		// Enforce byte budget on initial load: trim oldest lines until
		// both the line budget and byte budget are satisfied. This keeps
		// the newest lines visible and aligns initial-load semantics with
		// the append/backfill trim strategy.
		trimmed, dropped := trimOldestToBudget(lines, lineBudget, byteBudget)
		lines = trimmed
		start += dropped
		fi, err := os.Stat(path)
		if err != nil {
			return loadMsg{path: path, err: err}
		}
		return loadMsg{path: path, lines: lines, start: start, end: end, fileInfo: fi}
	}
}

func backfillCmd(path string, before int64, n int) tea.Cmd {
	return func() tea.Msg {
		lines, newStart, err := readPrevNLines(path, before, n)
		return backfillMsg{path: path, lines: lines, newStart: newStart, err: err}
	}
}

func pollCmd(path string, from int64, origInfo os.FileInfo) tea.Cmd {
	return func() tea.Msg {
		lines, eof, truncated, err := readAppendedLines(path, from, origInfo)
		return pollMsg{path: path, lines: lines, newEOF: eof, truncated: truncated, err: err}
	}
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

type model struct {
	width  int
	height int

	pathInput textinput.Model
	tailInput textinput.Model
	focus     focusTarget

	files      []string
	fileCursor int

	// viewer is a pointer so mutations in Update handlers are visible through
	// the returned model copy. Safe because Bubble Tea dispatches Update and
	// View serially on the same goroutine. If that ever changes, copy the
	// viewer in View() to decouple reads from writes.
	viewer *viewer

	maxDepth   int
	lineBudget int
	byteBudget int64

	status          string
	backfillMode    string
	backfillPending bool
	pollInFlight    bool // prevents overlapping polls
	fullscreen      bool // viewer takes full screen when true
}

func newModel(cfg startupConfig) model {
	pi := textinput.New()
	pi.Placeholder = "/var/log"
	pi.SetValue(cfg.rootDir)
	pi.Width = 48
	pi.Focus()

	ti := textinput.New()
	ti.Placeholder = "200"
	ti.SetValue(strconv.Itoa(defaultTailLines))
	ti.Width = 8

	return model{
		pathInput:  pi,
		tailInput:  ti,
		focus:      focusPath,
		maxDepth:   cfg.maxDepth,
		lineBudget: cfg.lineBudget,
		byteBudget: cfg.byteBudget,
		status:     "scanning " + cfg.rootDir + " ...",
	}
}

func (m model) Init() tea.Cmd {
	root := strings.TrimSpace(m.pathInput.Value())
	return tea.Batch(textinput.Blink, tickCmd(), scanLogsCmd(root, m.maxDepth))
}

func (m *model) syncFocus() {
	m.pathInput.Blur()
	m.tailInput.Blur()
	switch m.focus {
	case focusPath:
		m.pathInput.Focus()
	case focusTail:
		m.tailInput.Focus()
	}
}

func (m model) tailCount() int {
	n, err := strconv.Atoi(strings.TrimSpace(m.tailInput.Value()))
	if err != nil || n <= 0 {
		return defaultTailLines
	}
	return n
}

func (m model) selectedFile() string {
	if len(m.files) == 0 || m.fileCursor < 0 || m.fileCursor >= len(m.files) {
		return ""
	}
	return m.files[m.fileCursor]
}

func (m model) bodyHeight() int {
	if m.fullscreen {
		return iMax(8, m.height-2)
	}
	return iMax(8, m.height-7)
}

// viewHeight returns the number of log lines actually visible in the viewer
// pane. This must match the math in renderViewer: bodyH-2 (border) then -1
// (header) = bodyH-3.
func (m model) viewHeight() int { return iMax(3, m.bodyHeight()-3) }

// nextFocus advances the focus target by delta (±1), skipping focusView when
// no viewer is open to avoid a dead focus state.
func (m model) nextFocus(delta int) focusTarget {
	n := int(focusCount)
	cur := int(m.focus)
	for i := 0; i < n; i++ {
		cur = (cur + delta%n + n) % n
		if focusTarget(cur) == focusView && m.viewer == nil {
			continue
		}
		return focusTarget(cur)
	}
	return m.focus
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tickMsg:
		if m.viewer != nil && !m.pollInFlight {
			m.pollInFlight = true
			return m, tea.Batch(tickCmd(), pollCmd(m.viewer.path, m.viewer.endOffset, m.viewer.fileInfo))
		}
		return m, tickCmd()

	case scanMsg:
		return m.handleScan(msg)

	case loadMsg:
		return m.handleLoad(msg)

	case backfillMsg:
		return m.handleBackfill(msg)

	case pollMsg:
		return m.handlePoll(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}

	return m, nil
}

// --- message handlers ----------------------------------------------------

func (m model) handleScan(msg scanMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.status = "scan failed: " + msg.err.Error()
		return m, nil
	}
	m.files = msg.files
	m.fileCursor = 0
	m.viewer = nil
	m.pollInFlight = false
	if len(msg.files) == 0 {
		m.status = "no .log files found in " + msg.root
	} else {
		m.status = ""
		m.focus = focusList
		m.syncFocus()
	}
	return m, nil
}

func (m model) handleLoad(msg loadMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.status = "load failed: " + msg.err.Error()
		return m, nil
	}
	v := &viewer{
		path:        msg.path,
		lines:       msg.lines,
		startOffset: msg.start,
		endOffset:   msg.end,
		fileInfo:    msg.fileInfo,
		follow:      true,
	}
	v.scrollToBottom(m.viewHeight())
	m.viewer = v
	m.pollInFlight = false
	m.backfillPending = false
	m.focus = focusView
	m.syncFocus()
	m.status = "watching " + filepath.Base(msg.path)
	return m, nil
}

func (m model) handleBackfill(msg backfillMsg) (tea.Model, tea.Cmd) {
	m.backfillPending = false
	if m.viewer == nil || msg.path != m.viewer.path {
		return m, nil
	}
	if msg.err != nil {
		m.status = "backfill error: " + msg.err.Error()
		return m, nil
	}
	if len(msg.lines) == 0 {
		m.status = "beginning of file"
		return m, nil
	}

	// Prepend older lines.
	newLines := make([]logLine, 0, len(msg.lines)+len(m.viewer.lines))
	newLines = append(newLines, msg.lines...)
	newLines = append(newLines, m.viewer.lines...)
	m.viewer.lines = newLines
	m.viewer.startOffset = msg.newStart

	// Enforce memory cap: trim newest (bottom) lines that are off-screen.
	// This prevents unbounded growth from repeated backfill requests.
	//
	// Important: do NOT decrease endOffset here. endOffset is the high-water
	// mark of bytes we have already observed in the file. Rewinding it would
	// cause the next poll to re-read (and duplicate) data that was trimmed
	// only from memory, not from the file.
	trimmed, _ := trimNewestToBudget(m.viewer.lines, m.lineBudget, m.byteBudget)
	m.viewer.lines = trimmed

	// Position viewport so the user sees context around the join point.
	switch m.backfillMode {
	case "page":
		step := iMax(1, m.viewHeight()-2)
		m.viewer.viewTop = iMax(0, len(msg.lines)-step)
	default:
		m.viewer.viewTop = iMax(0, len(msg.lines)-1)
	}

	m.viewer.follow = false
	m.backfillMode = ""
	m.status = fmt.Sprintf("loaded %d older lines", len(msg.lines))
	return m, nil
}

func (m model) handlePoll(msg pollMsg) (tea.Model, tea.Cmd) {
	m.pollInFlight = false
	if m.viewer == nil || msg.path != m.viewer.path {
		return m, nil
	}
	if msg.err != nil {
		m.status = "poll error: " + msg.err.Error()
		return m, nil
	}
	if msg.truncated {
		m.status = "file rotated/truncated — reloading"
		return m, loadTailCmd(m.viewer.path, m.tailCount(), m.lineBudget, m.byteBudget)
	}
	if len(msg.lines) > 0 || msg.newEOF != m.viewer.endOffset {
		m.viewer.mergeAppended(msg.lines, msg.newEOF, m.viewHeight(), m.lineBudget, m.byteBudget)
	}
	return m, nil
}

// --- mouse handlers ------------------------------------------------------

// paneAtX returns which pane (focusList or focusView) the given X coordinate
// falls in. Uses the same layout math as View().
//
// NOTE: This intentionally checks only the X coordinate, not Y. Wheel events
// over header, help, or status rows that happen to be in a pane's column range
// will still scroll the underlying pane. This is accepted behavior — those
// rows are only 3–4 lines, so the UX impact is negligible, and adding Y-range
// checks would add complexity with minimal benefit.
func (m model) paneAtX(x int) focusTarget {
	if m.fullscreen {
		return focusView
	}
	leftW := iMax(28, m.width/3)
	if x < leftW {
		return focusList
	}
	return focusView
}

func (m model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	// Only handle wheel events.
	if msg.Button != tea.MouseButtonWheelUp && msg.Button != tea.MouseButtonWheelDown {
		return m, nil
	}

	pane := m.paneAtX(msg.X)

	switch {
	case pane == focusList && msg.Button == tea.MouseButtonWheelUp:
		m = m.scrollListUp()
		return m, nil
	case pane == focusList && msg.Button == tea.MouseButtonWheelDown:
		m = m.scrollListDown()
		return m, nil
	case pane == focusView && msg.Button == tea.MouseButtonWheelUp:
		return m.scrollViewerUpLine()
	case pane == focusView && msg.Button == tea.MouseButtonWheelDown:
		m = m.scrollViewerDownLine()
		return m, nil
	}

	return m, nil
}

// --- key handlers --------------------------------------------------------

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// Global keys.
	switch key {
	case "ctrl+c":
		return m, tea.Quit
	case "q":
		if m.focus != focusPath && m.focus != focusTail {
			return m, tea.Quit
		}
	case "esc":
		if m.fullscreen {
			m.fullscreen = false
			return m, nil
		}
		switch m.focus {
		case focusView:
			m.focus = focusList
			m.syncFocus()
			return m, nil
		case focusList:
			m.focus = focusPath
			m.syncFocus()
			return m, nil
		}
		return m, nil
	case "tab":
		if m.fullscreen {
			m.fullscreen = false
		}
		m.focus = m.nextFocus(1)
		m.syncFocus()
		return m, nil
	case "shift+tab":
		if m.fullscreen {
			m.fullscreen = false
		}
		m.focus = m.nextFocus(-1)
		m.syncFocus()
		return m, nil
	}

	switch m.focus {
	case focusPath:
		return m.updatePathInput(msg)
	case focusTail:
		return m.updateTailInput(msg)
	case focusList:
		return m.updateFileList(msg)
	case focusView:
		return m.updateViewer(msg)
	}
	return m, nil
}

func (m model) updatePathInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "enter" {
		root := strings.TrimSpace(m.pathInput.Value())
		if root == "" {
			root = "."
		}
		m.status = "scanning " + root + " ..."
		return m, scanLogsCmd(root, m.maxDepth)
	}
	var cmd tea.Cmd
	m.pathInput, cmd = m.pathInput.Update(msg)
	return m, cmd
}

func (m model) updateTailInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "enter" {
		root := strings.TrimSpace(m.pathInput.Value())
		if root == "" {
			root = "."
		}
		m.status = "scanning " + root + " ..."
		return m, scanLogsCmd(root, m.maxDepth)
	}
	var cmd tea.Cmd
	m.tailInput, cmd = m.tailInput.Update(msg)
	return m, cmd
}

// --- scroll helpers (shared by keyboard + mouse) -------------------------

func (m model) scrollListUp() model {
	if m.fileCursor > 0 {
		m.fileCursor--
	}
	return m
}

func (m model) scrollListDown() model {
	if m.fileCursor < len(m.files)-1 {
		m.fileCursor++
	}
	return m
}

func (m model) scrollViewerUpLine() (model, tea.Cmd) {
	if m.viewer == nil {
		return m, nil
	}
	if m.viewer.viewTop > 0 {
		m.viewer.viewTop--
		m.viewer.follow = false
	} else if m.viewer.startOffset > 0 && !m.backfillPending {
		m.backfillPending = true
		m.backfillMode = "line"
		m.status = "loading older lines..."
		return m, backfillCmd(m.viewer.path, m.viewer.startOffset, backfillBatch)
	}
	return m, nil
}

func (m model) scrollViewerDownLine() model {
	if m.viewer == nil {
		return m
	}
	vh := m.viewHeight()
	maxTop := iMax(0, len(m.viewer.lines)-vh)
	if m.viewer.viewTop < maxTop {
		m.viewer.viewTop++
	}
	if m.viewer.viewTop >= maxTop {
		m.viewer.follow = true
	}
	return m
}

func (m model) updateFileList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m = m.scrollListUp()
	case "down", "j":
		m = m.scrollListDown()
	case "enter":
		if path := m.selectedFile(); path != "" {
			m.status = "loading " + filepath.Base(path) + " ..."
			m.pollInFlight = false
			return m, loadTailCmd(path, m.tailCount(), m.lineBudget, m.byteBudget)
		}
	}
	return m, nil
}

func (m model) updateViewer(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.viewer == nil {
		return m, nil
	}

	vh := m.viewHeight()
	step := iMax(1, vh-2)
	maxTop := iMax(0, len(m.viewer.lines)-vh)

	switch msg.String() {
	case "up", "k":
		return m.scrollViewerUpLine()

	case "pgup", "b":
		if m.viewer.viewTop >= step {
			m.viewer.viewTop -= step
			m.viewer.follow = false
		} else if m.viewer.startOffset > 0 && !m.backfillPending {
			m.backfillPending = true
			m.backfillMode = "page"
			m.status = "loading older lines..."
			return m, backfillCmd(m.viewer.path, m.viewer.startOffset, backfillBatch)
		} else {
			m.viewer.viewTop = 0
			m.viewer.follow = false
		}

	case "down", "j":
		m = m.scrollViewerDownLine()
		return m, nil

	case "pgdown", "f", " ":
		m.viewer.viewTop = iMin(maxTop, m.viewer.viewTop+step)
		if m.viewer.viewTop >= maxTop {
			m.viewer.follow = true
		}

	case "g", "home":
		if m.viewer.startOffset > 0 && !m.backfillPending {
			m.backfillPending = true
			m.backfillMode = "line"
			m.status = "loading from file start..."
			return m, backfillCmd(m.viewer.path, m.viewer.startOffset, backfillBatch)
		}
		m.viewer.viewTop = 0
		m.viewer.follow = false

	case "G", "end":
		m.viewer.scrollToBottom(vh)

	case "F":
		m.viewer.follow = !m.viewer.follow
		if m.viewer.follow {
			m.viewer.scrollToBottom(vh)
			m.status = "follow ON"
		} else {
			m.status = "follow OFF"
		}

	case "z":
		m.fullscreen = !m.fullscreen
	}

	return m, nil
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

var (
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
	statusStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	keybindStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	focusLabelStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("15"))
	borderStyle       = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Padding(0, 1)
	activeBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("86")).
				Padding(0, 1)
)

// statusLine builds the bottom status bar text, including viewer stats
// and mode indicators (FOLLOW, FULLSCREEN) when applicable.
func (m model) statusLine() string {
	if m.viewer == nil {
		return m.status
	}
	pct := 0
	total := len(m.viewer.lines)
	if total > 0 {
		maxTop := iMax(1, total-m.viewHeight())
		pct = iMin(100, (m.viewer.viewTop*100)/maxTop)
	}
	tag := ""
	if m.viewer.follow {
		tag += " [FOLLOW]"
	}
	if m.fullscreen {
		tag += " [FULLSCREEN]"
	}
	return fmt.Sprintf(
		"%s  |  %d lines  |  %d%%  |  byte %d\u2013%d%s",
		m.status, total, pct,
		m.viewer.startOffset, m.viewer.endOffset, tag,
	)
}

func (m model) View() string {
	if m.width == 0 || m.height == 0 {
		return "loading..."
	}

	// --- Fullscreen: viewer takes the entire terminal ---
	if m.fullscreen && m.viewer != nil {
		bodyH := m.bodyHeight()
		fullW := m.width

		body := activeBorderStyle.Width(fullW - 2).Height(bodyH).
			Render(m.renderViewer(fullW-4, bodyH-2))

		return strings.Join([]string{
			body,
			statusStyle.Render(m.statusLine()),
		}, "\n")
	}

	// --- Normal layout ---
	header := titleStyle.Render("gotail \u2014 lazy log viewer")

	dirLine := fmt.Sprintf(" dir: %s", m.pathInput.View())
	tailLine := fmt.Sprintf("tail: %s", m.tailInput.View())

	bodyH := m.bodyHeight()
	leftW := iMax(28, m.width/3)
	rightW := iMax(40, m.width-leftW-4) // account for borders

	leftBorder := borderStyle
	rightBorder := borderStyle
	if m.focus == focusList {
		leftBorder = activeBorderStyle
	}
	if m.focus == focusView {
		rightBorder = activeBorderStyle
	}

	left := leftBorder.Width(leftW - 2).Height(bodyH).
		Render(m.renderFileList(leftW-4, bodyH-2))
	right := rightBorder.Width(rightW - 2).Height(bodyH).
		Render(m.renderViewer(rightW-4, bodyH-2))

	body := lipgloss.JoinHorizontal(lipgloss.Top, left, right)

	// Focus label
	focusLabel := ""
	switch m.focus {
	case focusPath:
		focusLabel = "[dir]"
	case focusTail:
		focusLabel = "[tail]"
	case focusList:
		focusLabel = "[list]"
	case focusView:
		focusLabel = "[view]"
	}

	// Help line: keys pink, descriptions white, centered
	kb := keybindStyle.Render
	fl := focusLabelStyle.Render
	help := kb("tab/shift-tab") + " " + fl(focusLabel) +
		" " + kb("esc") + " " + fl("back") +
		" " + kb("enter") + " " + fl("act") +
		" " + kb("\u2191\u2193") + " " + fl("scroll") +
		" " + kb("pgup/pgdn") +
		" " + kb("G") + " " + fl("end") +
		" " + kb("F") + " " + fl("follow") +
		" " + kb("z") + " " + fl("zoom") +
		" " + kb("q") + " " + fl("quit")
	help = lipgloss.PlaceHorizontal(m.width, lipgloss.Center, help)

	return strings.Join([]string{
		header,
		"",
		dirLine,
		tailLine,
		body,
		statusStyle.Render(m.statusLine()),
		help,
	}, "\n")
}

// --- render helpers ------------------------------------------------------

func (m model) renderFileList(width, height int) string {
	title := "log files"
	if len(m.files) > 0 {
		title = fmt.Sprintf("log files (%d)", len(m.files))
	}
	lines := []string{title}

	if len(m.files) == 0 {
		lines = append(lines, "", "(scan a directory first)")
		return fitLines(lines, width, height)
	}

	visibleRows := iMax(1, height-1) // -1 for the title
	start := iMax(0, m.fileCursor-(visibleRows/2))
	end := iMin(len(m.files), start+visibleRows)
	if end-start < visibleRows {
		start = iMax(0, end-visibleRows)
	}

	root := strings.TrimSpace(m.pathInput.Value())
	absRoot, _ := filepath.Abs(root)
	for i := start; i < end; i++ {
		display := filepath.Base(m.files[i])
		if rel, err := filepath.Rel(absRoot, m.files[i]); err == nil && !strings.HasPrefix(rel, "..") {
			display = rel
		}
		prefix := "  "
		if i == m.fileCursor {
			prefix = "\u25b8 "
		}
		lines = append(lines, clip(prefix+display, width))
	}

	return fitLines(lines, width, height)
}

func (m model) renderViewer(width, height int) string {
	if m.viewer == nil {
		return fitLines([]string{
			"log view",
			"",
			"select a file and press Enter",
		}, width, height)
	}

	base := filepath.Base(m.viewer.path)
	hdr := fmt.Sprintf("%s  [%d lines]", base, len(m.viewer.lines))
	lines := []string{clip(hdr, width)}

	if len(m.viewer.lines) == 0 {
		lines = append(lines, "", "(empty file)")
		return fitLines(lines, width, height)
	}

	viewH := iMax(1, height-1) // -1 for header
	top := iMin(m.viewer.viewTop, iMax(0, len(m.viewer.lines)-viewH))
	bottom := iMin(len(m.viewer.lines), top+viewH)

	for _, ln := range m.viewer.lines[top:bottom] {
		lines = append(lines, clip(cleanLine(ln.Text), width))
	}

	return fitLines(lines, width, height)
}
