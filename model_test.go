package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// testConfig returns a default startupConfig suitable for tests.
func testConfig() startupConfig {
	return startupConfig{
		rootDir:    ".",
		maxDepth:   -1,
		lineBudget: maxMemoryLines,
		byteBudget: 16 * 1024 * 1024,
	}
}

// ---------------------------------------------------------------------------
// Helper to create a model with a loaded viewer
// ---------------------------------------------------------------------------

func modelWithViewer(t *testing.T, lineCount int) (model, string) {
	t.Helper()
	dir := t.TempDir()
	logFile := filepath.Join(dir, "test.log")

	var b strings.Builder
	for i := 1; i <= lineCount; i++ {
		fmt.Fprintf(&b, "line-%04d\n", i)
	}
	os.WriteFile(logFile, []byte(b.String()), 0o644)

	m := newModel(testConfig())
	m.width = 120
	m.height = 40

	result, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = result.(model)

	loadResult := loadTailCmd(logFile, 50, m.lineBudget, m.byteBudget)()
	result, _ = m.Update(loadResult)
	m = result.(model)
	m.focus = focusView
	m.syncFocus()

	return m, logFile
}

// ---------------------------------------------------------------------------
// updateViewer — scroll keys
// ---------------------------------------------------------------------------

func TestUpdateViewerScrollDown(t *testing.T) {
	m, _ := modelWithViewer(t, 200)

	// Start at top, not following.
	m.viewer.viewTop = 0
	m.viewer.follow = false

	// Scroll down.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = result.(model)
	if m.viewer.viewTop != 1 {
		t.Fatalf("viewTop = %d, want 1", m.viewer.viewTop)
	}

	// Scroll down to bottom → re-enables follow.
	maxTop := iMax(0, len(m.viewer.lines)-m.viewHeight())
	m.viewer.viewTop = maxTop - 1
	m.viewer.follow = false
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = result.(model)
	if !m.viewer.follow {
		t.Fatal("follow should be true at bottom")
	}
}

func TestUpdateViewerPgDown(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.viewer.viewTop = 0
	m.viewer.follow = false

	// 'f' pages down.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = result.(model)
	if m.viewer.viewTop == 0 {
		t.Fatal("pgdown should have scrolled down")
	}

	// Space also pages down (test independently).
	m.viewer.viewTop = 0
	m.viewer.follow = false
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = result.(model)
	if m.viewer.viewTop == 0 {
		t.Fatal("space should page down")
	}

	// pgdown to bottom enables follow.
	maxTop := iMax(0, len(m.viewer.lines)-m.viewHeight())
	m.viewer.viewTop = maxTop - 1
	m.viewer.follow = false
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = result.(model)
	if !m.viewer.follow {
		t.Fatal("pgdown to bottom should enable follow")
	}
}

func TestUpdateViewerPgUp(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	step := iMax(1, m.viewHeight()-2)

	// Start mid-scroll.
	m.viewer.viewTop = step + 5
	m.viewer.follow = false

	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = result.(model)
	if m.viewer.viewTop != 5 {
		t.Fatalf("viewTop = %d, want 5", m.viewer.viewTop)
	}
	if m.viewer.follow {
		t.Fatal("should not follow after pgup")
	}

	// Pgup when near top but startOffset=0 → clamp to 0.
	m.viewer.viewTop = 2
	m.viewer.startOffset = 0
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = result.(model)
	if m.viewer.viewTop != 0 {
		t.Fatalf("viewTop = %d, want 0", m.viewer.viewTop)
	}
}

func TestUpdateViewerPgUpBackfill(t *testing.T) {
	m, _ := modelWithViewer(t, 200)

	// Simulate being at top with more data available before startOffset.
	m.viewer.viewTop = 2
	m.viewer.startOffset = 5000 // pretend there's data before
	m.viewer.follow = false

	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = result.(model)
	if cmd == nil {
		t.Fatal("expected backfill command")
	}
	if !m.backfillPending {
		t.Fatal("backfillPending should be true")
	}
	if m.backfillMode != "page" {
		t.Fatalf("backfillMode = %q, want page", m.backfillMode)
	}
}

func TestUpdateViewerG(t *testing.T) {
	m, _ := modelWithViewer(t, 200)

	// g when startOffset > 0 → triggers backfill.
	m.viewer.viewTop = 10
	m.viewer.startOffset = 5000
	m.viewer.follow = false

	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	m = result.(model)
	if cmd == nil {
		t.Fatal("g with startOffset>0 should trigger backfill")
	}

	// g when startOffset=0 → just go to top.
	m.backfillPending = false
	m.viewer.startOffset = 0
	m.viewer.viewTop = 10
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	m = result.(model)
	if m.viewer.viewTop != 0 {
		t.Fatalf("viewTop = %d, want 0", m.viewer.viewTop)
	}
	if m.viewer.follow {
		t.Fatal("g to top should not follow")
	}
}

func TestUpdateViewerGEnd(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.viewer.viewTop = 0
	m.viewer.follow = false

	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	m = result.(model)
	if !m.viewer.follow {
		t.Fatal("G should enable follow")
	}
	maxTop := iMax(0, len(m.viewer.lines)-m.viewHeight())
	if m.viewer.viewTop != maxTop {
		t.Fatalf("viewTop = %d, want %d", m.viewer.viewTop, maxTop)
	}
}

func TestUpdateViewerF(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.viewer.follow = false
	m.viewer.viewTop = 0

	// F toggles follow on.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}})
	m = result.(model)
	if !m.viewer.follow {
		t.Fatal("F should toggle follow on")
	}
	if !strings.Contains(m.status, "ON") {
		t.Fatalf("status should say ON, got %q", m.status)
	}

	// F again toggles off.
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}})
	m = result.(model)
	if m.viewer.follow {
		t.Fatal("F should toggle follow off")
	}
	if !strings.Contains(m.status, "OFF") {
		t.Fatalf("status should say OFF, got %q", m.status)
	}
}

func TestUpdateViewerNilViewer(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusView
	m.syncFocus()

	// Keys in view mode with nil viewer should not crash.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = result.(model)
	if m.viewer != nil {
		t.Fatal("viewer should remain nil")
	}
}

// ---------------------------------------------------------------------------
// updateTailInput
// ---------------------------------------------------------------------------

func TestUpdateTailInput(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusTail
	m.syncFocus()

	// Type a digit.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	m = result.(model)
	if !strings.Contains(m.tailInput.Value(), "5") {
		t.Fatalf("tail input should contain 5, got %q", m.tailInput.Value())
	}

	// Enter triggers scan.
	dir := t.TempDir()
	m.pathInput.SetValue(dir)
	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = result.(model)
	if cmd == nil {
		t.Fatal("enter in tail input should trigger scan")
	}
}

// ---------------------------------------------------------------------------
// updatePathInput — non-enter path
// ---------------------------------------------------------------------------

func TestUpdatePathInputTyping(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusPath
	m.syncFocus()

	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = result.(model)
	if !strings.Contains(m.pathInput.Value(), "x") {
		t.Fatalf("path input should contain x, got %q", m.pathInput.Value())
	}
}

// ---------------------------------------------------------------------------
// updateFileList — edge cases
// ---------------------------------------------------------------------------

func TestUpdateFileListUpBound(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusList
	m.syncFocus()
	m.files = []string{"/a.log", "/b.log"}
	m.fileCursor = 0

	// Up at 0 stays at 0.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = result.(model)
	if m.fileCursor != 0 {
		t.Fatalf("cursor = %d, want 0", m.fileCursor)
	}

	// Enter with no files selected (empty list).
	m.files = nil
	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = result.(model)
	if cmd != nil {
		t.Fatal("enter on empty file list should not dispatch command")
	}
}

// ---------------------------------------------------------------------------
// handleBackfill — error and empty paths
// ---------------------------------------------------------------------------

func TestHandleBackfillError(t *testing.T) {
	m, _ := modelWithViewer(t, 100)
	m.backfillPending = true

	result, _ := m.Update(backfillMsg{
		path: m.viewer.path,
		err:  fmt.Errorf("disk on fire"),
	})
	m = result.(model)
	if !strings.Contains(m.status, "disk on fire") {
		t.Fatalf("status should contain error, got %q", m.status)
	}
	if m.backfillPending {
		t.Fatal("backfillPending should be cleared on error")
	}
}

func TestHandleBackfillEmpty(t *testing.T) {
	m, _ := modelWithViewer(t, 100)
	m.backfillPending = true

	result, _ := m.Update(backfillMsg{
		path:  m.viewer.path,
		lines: nil,
	})
	m = result.(model)
	if !strings.Contains(m.status, "beginning") {
		t.Fatalf("status should say beginning, got %q", m.status)
	}
}

func TestHandleBackfillWrongFile(t *testing.T) {
	m, _ := modelWithViewer(t, 100)
	m.backfillPending = true
	oldLines := len(m.viewer.lines)

	result, _ := m.Update(backfillMsg{
		path:  "/some/other/file.log",
		lines: makeLines(50, 10),
	})
	m = result.(model)
	if len(m.viewer.lines) != oldLines {
		t.Fatal("backfill for wrong file should be ignored")
	}
}

func TestHandleBackfillPageMode(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.backfillPending = true
	m.backfillMode = "page"

	backfillLines := makeLines(50, 10)
	result, _ := m.Update(backfillMsg{
		path:     m.viewer.path,
		lines:    backfillLines,
		newStart: 0,
	})
	m = result.(model)

	// In page mode, viewTop should be set relative to backfill count and step.
	step := iMax(1, m.viewHeight()-2)
	want := iMax(0, 50-step)
	if m.viewer.viewTop != want {
		t.Fatalf("viewTop = %d, want %d (page mode)", m.viewer.viewTop, want)
	}
}

// ---------------------------------------------------------------------------
// handleBackfill — memory cap
// ---------------------------------------------------------------------------

func TestHandleBackfillMemoryCap(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.backfillPending = true

	// Simulate the viewer already having lineBudget - 10 lines.
	m.viewer.lines = makeLines(m.lineBudget-10, 10)
	m.viewer.startOffset = 1000
	m.viewer.endOffset = int64((m.lineBudget - 10) * 10)

	// Backfill 200 lines → total would be lineBudget + 190.
	backfillLines := makeLines(200, 10)
	result, _ := m.Update(backfillMsg{
		path:     m.viewer.path,
		lines:    backfillLines,
		newStart: 0,
	})
	m = result.(model)

	if len(m.viewer.lines) > m.lineBudget {
		t.Fatalf("lines = %d, should be <= %d after backfill trim", len(m.viewer.lines), m.lineBudget)
	}

	// endOffset must NOT decrease after backfill trim. It represents the
	// high-water mark of bytes already observed in the file. Rewinding it
	// would cause the next poll to re-read already-seen data as duplicates.
	expectedEnd := int64((m.lineBudget - 10) * 10) // original endOffset
	if m.viewer.endOffset != expectedEnd {
		t.Fatalf("endOffset = %d, want %d (must not change after backfill trim)", m.viewer.endOffset, expectedEnd)
	}
}

// ---------------------------------------------------------------------------
// handleScan — error path
// ---------------------------------------------------------------------------

func TestHandleScanError(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24

	result, _ := m.Update(scanMsg{err: fmt.Errorf("permission denied")})
	m = result.(model)
	if !strings.Contains(m.status, "permission denied") {
		t.Fatalf("status = %q, want error message", m.status)
	}
}

// ---------------------------------------------------------------------------
// handleLoad — error path
// ---------------------------------------------------------------------------

func TestHandleLoadError(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24

	result, _ := m.Update(loadMsg{err: fmt.Errorf("file gone")})
	m = result.(model)
	if !strings.Contains(m.status, "file gone") {
		t.Fatalf("status = %q, want error message", m.status)
	}
}

// ---------------------------------------------------------------------------
// handlePoll — error path
// ---------------------------------------------------------------------------

func TestHandlePollError(t *testing.T) {
	m, _ := modelWithViewer(t, 100)
	m.pollInFlight = true

	result, _ := m.Update(pollMsg{
		path: m.viewer.path,
		err:  fmt.Errorf("I/O timeout"),
	})
	m = result.(model)
	if !strings.Contains(m.status, "I/O timeout") {
		t.Fatalf("status = %q, want error", m.status)
	}
	if m.pollInFlight {
		t.Fatal("pollInFlight should be cleared on error")
	}
}

func TestHandlePollWrongFile(t *testing.T) {
	m, _ := modelWithViewer(t, 100)
	m.pollInFlight = true
	oldEnd := m.viewer.endOffset

	result, _ := m.Update(pollMsg{
		path:   "/other.log",
		newEOF: 99999,
	})
	m = result.(model)
	if m.viewer.endOffset != oldEnd {
		t.Fatal("poll for wrong file should be ignored")
	}
}

// ---------------------------------------------------------------------------
// handleKey — shift+tab, esc from focusPath (no-op)
// ---------------------------------------------------------------------------

func TestShiftTab(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusList
	m.syncFocus()

	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = result.(model)
	if m.focus != focusTail {
		t.Fatalf("shift-tab from list should go to tail, got %d", m.focus)
	}
}

func TestTabSkipsViewWhenNoViewer(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusList
	m.syncFocus()

	// Tab from list should skip focusView (no viewer) → wrap to focusPath.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = result.(model)
	if m.focus == focusView {
		t.Fatal("tab should skip focusView when viewer is nil")
	}
	if m.focus != focusPath {
		t.Fatalf("focus = %d, want focusPath(%d)", m.focus, focusPath)
	}
}

func TestEscFromPathNoOp(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusPath
	m.syncFocus()

	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	if m.focus != focusPath {
		t.Fatalf("esc from path should be no-op, got focus=%d", m.focus)
	}
}

// ---------------------------------------------------------------------------
// View rendering edge cases
// ---------------------------------------------------------------------------

func TestViewZeroSize(t *testing.T) {
	m := newModel(testConfig())
	// width/height both 0.
	view := m.View()
	if view != "loading..." {
		t.Fatalf("zero-size view = %q, want loading...", view)
	}
}

func TestViewNoFiles(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	view := m.View()
	if !strings.Contains(view, "scan a directory") {
		t.Fatalf("should show scan prompt, got %q", view)
	}
}

func TestViewWithEmptyViewer(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.viewer = &viewer{path: "/test.log", lines: nil, endOffset: 0}

	view := m.View()
	if !strings.Contains(view, "empty") {
		t.Fatalf("empty viewer should show empty message")
	}
}

func TestRenderFileListScrolling(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.pathInput.SetValue("/logs")

	for i := 0; i < 50; i++ {
		m.files = append(m.files, fmt.Sprintf("/logs/app%02d.log", i))
	}
	m.fileCursor = 40

	// Should not panic and should contain the cursor marker.
	view := m.renderFileList(30, 15)
	if !strings.Contains(view, "\u25b8") {
		t.Fatal("should contain cursor marker")
	}
}

// ---------------------------------------------------------------------------
// tailCount edge cases
// ---------------------------------------------------------------------------

func TestTailCountInvalid(t *testing.T) {
	m := newModel(testConfig())
	m.tailInput.SetValue("abc")
	if m.tailCount() != defaultTailLines {
		t.Fatalf("invalid input should return default, got %d", m.tailCount())
	}

	m.tailInput.SetValue("-5")
	if m.tailCount() != defaultTailLines {
		t.Fatalf("negative should return default, got %d", m.tailCount())
	}

	m.tailInput.SetValue("  42  ")
	if m.tailCount() != 42 {
		t.Fatalf("42 with spaces should parse, got %d", m.tailCount())
	}
}

// ---------------------------------------------------------------------------
// loadTailCmd caps to maxMemoryLines
// ---------------------------------------------------------------------------

func TestLoadTailCmdCapped(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "big.log")
	var b strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "line-%d\n", i)
	}
	os.WriteFile(f, []byte(b.String()), 0o644)

	// Request more than maxMemoryLines — should cap.
	cmd := loadTailCmd(f, maxMemoryLines+1000, maxMemoryLines, 16*1024*1024)
	msg := cmd()
	lm, ok := msg.(loadMsg)
	if !ok {
		t.Fatal("expected loadMsg")
	}
	if lm.err != nil {
		t.Fatal(lm.err)
	}
	// File only has 100 lines, so we get 100 regardless of cap.
	if len(lm.lines) != 100 {
		t.Fatalf("lines = %d, want 100", len(lm.lines))
	}
}

// ---------------------------------------------------------------------------
// Tick with nil viewer
// ---------------------------------------------------------------------------

func TestTickNilViewer(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24

	result, cmd := m.Update(tickMsg(time.Now()))
	m = result.(model)
	if cmd == nil {
		t.Fatal("tick should always return a command (next tick)")
	}
	if m.pollInFlight {
		t.Fatal("pollInFlight should stay false with nil viewer")
	}
}

// ---------------------------------------------------------------------------
// selectedFile out of bounds
// ---------------------------------------------------------------------------

func TestSelectedFileOutOfBounds(t *testing.T) {
	m := newModel(testConfig())
	m.files = []string{"/a.log"}
	m.fileCursor = 5
	if m.selectedFile() != "" {
		t.Fatal("out of bounds cursor should return empty")
	}
	m.fileCursor = -1
	if m.selectedFile() != "" {
		t.Fatal("negative cursor should return empty")
	}
}

// ---------------------------------------------------------------------------
// Mouse wheel support
// ---------------------------------------------------------------------------

func TestMouseWheelFileListDown(t *testing.T) {
	m := newModel(testConfig())
	m.width = 120
	m.height = 40
	m.focus = focusList
	m.syncFocus()
	m.files = []string{"/a.log", "/b.log", "/c.log"}
	m.fileCursor = 0

	// Wheel down over file list (X=10, within leftW=40).
	result, _ := m.Update(tea.MouseMsg{
		X:      10,
		Y:      10,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.fileCursor != 1 {
		t.Fatalf("fileCursor = %d, want 1", m.fileCursor)
	}
}

func TestMouseWheelFileListUp(t *testing.T) {
	m := newModel(testConfig())
	m.width = 120
	m.height = 40
	m.focus = focusList
	m.syncFocus()
	m.files = []string{"/a.log", "/b.log", "/c.log"}
	m.fileCursor = 2

	// Wheel up over file list.
	result, _ := m.Update(tea.MouseMsg{
		X:      10,
		Y:      10,
		Button: tea.MouseButtonWheelUp,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.fileCursor != 1 {
		t.Fatalf("fileCursor = %d, want 1", m.fileCursor)
	}
}

func TestMouseWheelFileListUpAtZero(t *testing.T) {
	m := newModel(testConfig())
	m.width = 120
	m.height = 40
	m.files = []string{"/a.log"}
	m.fileCursor = 0

	// Wheel up when already at top stays at 0.
	result, _ := m.Update(tea.MouseMsg{
		X:      10,
		Y:      10,
		Button: tea.MouseButtonWheelUp,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.fileCursor != 0 {
		t.Fatalf("fileCursor = %d, want 0", m.fileCursor)
	}
}

func TestMouseWheelViewerDown(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.viewer.viewTop = 0
	m.viewer.follow = false

	// X=50 is in the right pane (leftW = max(28, 120/3) = 40).
	result, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.viewer.viewTop != 1 {
		t.Fatalf("viewTop = %d, want 1", m.viewer.viewTop)
	}
}

func TestMouseWheelViewerUp(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.viewer.viewTop = 5
	m.viewer.follow = false

	result, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelUp,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.viewer.viewTop != 4 {
		t.Fatalf("viewTop = %d, want 4", m.viewer.viewTop)
	}
}

func TestMouseWheelViewerUpBackfill(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.viewer.viewTop = 0
	m.viewer.startOffset = 5000 // data available before
	m.viewer.follow = false

	result, cmd := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelUp,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if cmd == nil {
		t.Fatal("expected backfill command when scrolling up at top")
	}
	if !m.backfillPending {
		t.Fatal("backfillPending should be true")
	}
	if m.backfillMode != "line" {
		t.Fatalf("backfillMode = %q, want line", m.backfillMode)
	}
}

func TestMouseWheelViewerDownReenablesFollow(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	maxTop := iMax(0, len(m.viewer.lines)-m.viewHeight())
	m.viewer.viewTop = maxTop - 1
	m.viewer.follow = false

	result, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if !m.viewer.follow {
		t.Fatal("follow should be true when scrolled to bottom")
	}
}

func TestMouseWheelNoViewerNoCrash(t *testing.T) {
	m := newModel(testConfig())
	m.width = 120
	m.height = 40

	// Wheel over viewer pane with nil viewer should not crash.
	result, _ := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.viewer != nil {
		t.Fatal("viewer should remain nil")
	}

	// Also test wheel up with nil viewer.
	result, _ = m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonWheelUp,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.viewer != nil {
		t.Fatal("viewer should remain nil")
	}
}

func TestMouseNonWheelIgnored(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	oldTop := m.viewer.viewTop
	oldCursor := m.fileCursor

	// Left click should be ignored.
	result, cmd := m.Update(tea.MouseMsg{
		X:      50,
		Y:      10,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if cmd != nil {
		t.Fatal("non-wheel mouse event should not produce a command")
	}
	if m.viewer.viewTop != oldTop {
		t.Fatal("non-wheel event should not change viewTop")
	}
	if m.fileCursor != oldCursor {
		t.Fatal("non-wheel event should not change fileCursor")
	}
}

func TestMouseWheelTargetsPaneUnderCursor(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.files = []string{"/a.log", "/b.log", "/c.log"}
	m.fileCursor = 0
	m.focus = focusView // keyboard focus is on viewer
	m.viewer.viewTop = 5
	m.viewer.follow = false

	// Wheel down over the file list pane (X=10) while keyboard focus is on viewer.
	result, _ := m.Update(tea.MouseMsg{
		X:      10,
		Y:      10,
		Button: tea.MouseButtonWheelDown,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.fileCursor != 1 {
		t.Fatalf("fileCursor = %d, want 1 (mouse targets pane under cursor)", m.fileCursor)
	}
	if m.viewer.viewTop != 5 {
		t.Fatalf("viewTop = %d, want 5 (viewer should not scroll)", m.viewer.viewTop)
	}
}

func TestPaneAtX(t *testing.T) {
	m := newModel(testConfig())
	m.width = 120

	// leftW = max(28, 120/3) = 40
	if got := m.paneAtX(0); got != focusList {
		t.Fatalf("paneAtX(0) = %d, want focusList", got)
	}
	if got := m.paneAtX(39); got != focusList {
		t.Fatalf("paneAtX(39) = %d, want focusList", got)
	}
	if got := m.paneAtX(40); got != focusView {
		t.Fatalf("paneAtX(40) = %d, want focusView", got)
	}
	if got := m.paneAtX(100); got != focusView {
		t.Fatalf("paneAtX(100) = %d, want focusView", got)
	}

	// Narrow terminal: leftW = max(28, 60/3) = 28
	m.width = 60
	if got := m.paneAtX(27); got != focusList {
		t.Fatalf("paneAtX(27) narrow = %d, want focusList", got)
	}
	if got := m.paneAtX(28); got != focusView {
		t.Fatalf("paneAtX(28) narrow = %d, want focusView", got)
	}
}

// ---------------------------------------------------------------------------
// loadTailCmd — byte budget enforcement on initial load
// ---------------------------------------------------------------------------

func TestLoadTailCmdByteBudgetTrim(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "big.log")

	// Write 20 lines of 100 bytes each (including newline) = 2000 bytes total.
	var b strings.Builder
	lineContent := strings.Repeat("A", 99) // 99 chars + newline = 100 bytes
	for i := 0; i < 20; i++ {
		b.WriteString(lineContent)
		b.WriteByte('\n')
	}
	os.WriteFile(f, []byte(b.String()), 0o644)

	// Set a generous line budget (100) but a tight byte budget (500 bytes).
	// 500 bytes can hold 5 lines of 100 bytes each.
	cmd := loadTailCmd(f, 20, 100, 500)
	msg := cmd()
	lm, ok := msg.(loadMsg)
	if !ok {
		t.Fatal("expected loadMsg")
	}
	if lm.err != nil {
		t.Fatal(lm.err)
	}

	// Should have been trimmed from 20 lines to 5 lines (500 / 100 = 5).
	if len(lm.lines) != 5 {
		t.Fatalf("lines = %d, want 5 (byte budget should trim)", len(lm.lines))
	}

	// The start offset should have been advanced by dropped bytes (15 * 100 = 1500).
	if lm.start != 1500 {
		t.Fatalf("start = %d, want 1500", lm.start)
	}

	// The end offset should still be at EOF (2000).
	if lm.end != 2000 {
		t.Fatalf("end = %d, want 2000", lm.end)
	}

	// Verify retained bytes are within budget.
	retained := retainedBytes(lm.lines)
	if retained > 500 {
		t.Fatalf("retained bytes = %d, want <= 500", retained)
	}
}

// ---------------------------------------------------------------------------
// Backfill trim should not cause poll to re-read already-seen data
// ---------------------------------------------------------------------------

func TestBackfillTrimDoesNotCausePollReRead(t *testing.T) {
	// Scenario: A file has 100 lines. We load the last 50. The user scrolls
	// up triggering backfill which prepends 50 older lines. The total (100
	// lines) exceeds our tight lineBudget of 60, so trimNewestToBudget fires
	// and removes the newest 40 lines from memory, decreasing endOffset.
	//
	// The bug: endOffset is rewound from actual EOF to a position in the
	// middle of the file. On the next poll, readAppendedLines sees
	// size > endOffset and re-reads data that was already displayed, producing
	// duplicate lines.

	dir := t.TempDir()
	logFile := filepath.Join(dir, "test.log")

	// Create a file with 100 lines, each 20 bytes ("line-XXXX-padding\n").
	var b strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "line-%04d-padding!!\n", i) // 20 bytes each
	}
	content := b.String()
	if err := os.WriteFile(logFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	fileSize := int64(len(content)) // 2000 bytes

	// Use a tight line budget (60) and generous byte budget.
	cfg := startupConfig{
		rootDir:    dir,
		maxDepth:   -1,
		lineBudget: 60,
		byteBudget: 16 * 1024 * 1024,
	}
	m := newModel(cfg)
	m.width = 120
	m.height = 40

	result, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = result.(model)

	// Load last 50 lines.
	loadResult := loadTailCmd(logFile, 50, m.lineBudget, m.byteBudget)()
	result, _ = m.Update(loadResult)
	m = result.(model)

	if m.viewer == nil {
		t.Fatal("viewer should be set after load")
	}

	// Verify initial state: endOffset should be at EOF.
	if m.viewer.endOffset != fileSize {
		t.Fatalf("initial endOffset = %d, want %d (EOF)", m.viewer.endOffset, fileSize)
	}
	endOffsetBeforeBackfill := m.viewer.endOffset

	// The viewer has 50 lines (line-0051 through line-0100), startOffset at
	// byte 1000 (50 lines * 20 bytes).
	initialLineCount := len(m.viewer.lines)
	t.Logf("initial: lines=%d, startOffset=%d, endOffset=%d",
		initialLineCount, m.viewer.startOffset, m.viewer.endOffset)

	// Simulate backfill: pretend we read 50 older lines before startOffset.
	backfillLines := make([]logLine, 50)
	for i := 0; i < 50; i++ {
		backfillLines[i] = logLine{
			Text:     fmt.Sprintf("line-%04d-padding!!", i+1),
			ByteLen:  20,
			Complete: true,
		}
	}

	m.backfillPending = true
	result, _ = m.Update(backfillMsg{
		path:     m.viewer.path,
		lines:    backfillLines,
		newStart: 0,
	})
	m = result.(model)

	// After backfill: 50 + 50 = 100 lines, but lineBudget is 60, so
	// trimNewestToBudget should fire and drop 40 newest lines.
	t.Logf("after backfill: lines=%d, startOffset=%d, endOffset=%d",
		len(m.viewer.lines), m.viewer.startOffset, m.viewer.endOffset)

	if len(m.viewer.lines) > m.lineBudget {
		t.Fatalf("lines = %d, should be <= lineBudget (%d)", len(m.viewer.lines), m.lineBudget)
	}

	// THE CRITICAL CHECK: endOffset after backfill trim.
	// If the bug exists, endOffset has been rewound (e.g., from 2000 to 1200).
	// The correct behavior: endOffset should remain at EOF (2000), because
	// the file hasn't changed and we've already "seen" all those bytes.
	endOffsetAfterBackfill := m.viewer.endOffset

	// Now simulate a poll from endOffset against the unchanged file.
	fi, err := os.Stat(logFile)
	if err != nil {
		t.Fatal(err)
	}
	pollLines, newEOF, truncated, err := readAppendedLines(logFile, endOffsetAfterBackfill, fi)
	if err != nil {
		t.Fatal(err)
	}
	if truncated {
		t.Fatal("unexpected truncation")
	}

	// Report the findings.
	t.Logf("endOffset before backfill: %d", endOffsetBeforeBackfill)
	t.Logf("endOffset after backfill:  %d", endOffsetAfterBackfill)
	t.Logf("file size:                 %d", fileSize)
	t.Logf("poll returned %d lines, newEOF=%d", len(pollLines), newEOF)

	if endOffsetAfterBackfill < endOffsetBeforeBackfill {
		t.Errorf("BUG: endOffset was rewound from %d to %d by backfill trim",
			endOffsetBeforeBackfill, endOffsetAfterBackfill)
	}

	if len(pollLines) > 0 {
		t.Errorf("BUG: poll re-read %d lines from an unchanged file (bytes %d-%d); "+
			"these are duplicates of already-seen content",
			len(pollLines), endOffsetAfterBackfill, newEOF)
		for i, ln := range pollLines {
			if i >= 5 {
				t.Logf("  ... and %d more", len(pollLines)-5)
				break
			}
			t.Logf("  re-read[%d]: %q", i, ln.Text)
		}
	}
}
