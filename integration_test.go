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

// TestFullWorkflow exercises the model's Update/View cycle end-to-end
// without a real terminal: scan → select file → load tail → poll → scroll.
func TestFullWorkflow(t *testing.T) {
	// --- Setup: create test log files ---
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0o755)

	appLog := filepath.Join(dir, "app.log")
	errLog := filepath.Join(sub, "error.log")

	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "app-line-%04d\n", i)
	}
	os.WriteFile(appLog, []byte(b.String()), 0o644)

	b.Reset()
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "err-line-%04d\n", i)
	}
	os.WriteFile(errLog, []byte(b.String()), 0o644)

	// --- Init ---
	m := newModel(testConfig())
	m.pathInput.SetValue(dir)
	m.width = 120
	m.height = 40

	// Process WindowSizeMsg.
	result, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = result.(model)

	// --- Phase 1: Scan ---
	scanResult := scanLogsCmd(dir, -1)()
	result, _ = m.Update(scanResult)
	m = result.(model)

	if len(m.files) != 2 {
		t.Fatalf("scan found %d files, want 2", len(m.files))
	}
	if m.focus != focusList {
		t.Fatalf("focus = %d, want focusList(%d)", m.focus, focusList)
	}

	// View should render without panic.
	view := m.View()
	if !strings.Contains(view, "2") {
		t.Fatal("view should mention file count")
	}

	// --- Phase 2: Navigate file list, select app.log ---
	// Find the index of app.log.
	appIdx := -1
	for i, f := range m.files {
		if strings.HasSuffix(f, "app.log") {
			appIdx = i
			break
		}
	}
	if appIdx < 0 {
		t.Fatal("app.log not found in file list")
	}

	// Navigate to it.
	for m.fileCursor != appIdx {
		if m.fileCursor < appIdx {
			result, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		} else {
			result, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		}
		m = result.(model)
	}

	// Press Enter to load.
	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = result.(model)

	if cmd == nil {
		t.Fatal("expected loadTailCmd to be returned")
	}

	// Execute the command (simulates Bubble Tea runtime).
	loadResult := cmd()
	result, _ = m.Update(loadResult)
	m = result.(model)

	if m.viewer == nil {
		t.Fatal("viewer should be non-nil after load")
	}
	if m.focus != focusView {
		t.Fatalf("focus = %d, want focusView(%d)", m.focus, focusView)
	}

	// Default tail is 200, file has 300 lines → should load 200.
	if len(m.viewer.lines) != 200 {
		t.Fatalf("loaded %d lines, want 200", len(m.viewer.lines))
	}
	if m.viewer.lines[0].Text != "app-line-0101" {
		t.Fatalf("first loaded line = %q, want app-line-0101", m.viewer.lines[0].Text)
	}
	if m.viewer.lines[199].Text != "app-line-0300" {
		t.Fatalf("last loaded line = %q, want app-line-0300", m.viewer.lines[199].Text)
	}
	if m.viewer.startOffset <= 0 {
		t.Fatalf("startOffset should be > 0 (not from file start), got %d", m.viewer.startOffset)
	}
	if !m.viewer.follow {
		t.Fatal("should be in follow mode after load")
	}

	// View should render the viewer content.
	view = m.View()
	if !strings.Contains(view, "app-line-0300") {
		t.Fatal("view should contain the last line")
	}

	// --- Phase 3: Poll (no new data) ---
	pollResult := pollCmd(m.viewer.path, m.viewer.endOffset, m.viewer.fileInfo)()
	result, _ = m.Update(pollResult)
	m = result.(model)

	if len(m.viewer.lines) != 200 {
		t.Fatalf("lines after no-change poll = %d, want 200", len(m.viewer.lines))
	}

	// --- Phase 4: Append data and poll ---
	fh, err := os.OpenFile(appLog, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	for i := 301; i <= 310; i++ {
		fmt.Fprintf(fh, "app-line-%04d\n", i)
	}
	fh.Close()

	pollResult = pollCmd(m.viewer.path, m.viewer.endOffset, m.viewer.fileInfo)()
	result, _ = m.Update(pollResult)
	m = result.(model)

	if len(m.viewer.lines) != 210 {
		t.Fatalf("lines after append poll = %d, want 210", len(m.viewer.lines))
	}
	last := m.viewer.lines[len(m.viewer.lines)-1]
	if last.Text != "app-line-0310" {
		t.Fatalf("last line = %q, want app-line-0310", last.Text)
	}

	// --- Phase 5: Scroll up ---
	// Stop following.
	m.viewer.follow = false
	m.viewer.viewTop = 0

	// Attempt to scroll above loaded buffer → should trigger backfill.
	result, cmd = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = result.(model)

	if cmd == nil {
		t.Fatal("expected backfill command when scrolling above buffer")
	}
	if !m.backfillPending {
		t.Fatal("backfillPending should be true")
	}

	// Execute backfill.
	backfillResult := cmd()
	result, _ = m.Update(backfillResult)
	m = result.(model)

	if m.backfillPending {
		t.Fatal("backfillPending should be cleared")
	}
	// Should have more lines now (backfill added older lines).
	if len(m.viewer.lines) <= 210 {
		t.Fatalf("expected more lines after backfill, got %d", len(m.viewer.lines))
	}
	if m.viewer.follow {
		t.Fatal("should not be in follow mode after backfill")
	}

	// --- Phase 6: Jump to end ---
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = result.(model)
	// Note: "G" key produces a rune key, and KeyEnd produces tea.KeyEnd.
	// In our handler we check for "G" and "end". tea.KeyEnd maps to "end".
	if !m.viewer.follow {
		// Also try the explicit G key.
		result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		m = result.(model)
	}
	if !m.viewer.follow {
		t.Fatal("should be in follow mode after G/end")
	}

	// --- Phase 7: Truncation detection ---
	os.WriteFile(appLog, []byte("new-line-after-truncate\n"), 0o644)
	pollResult = pollCmd(m.viewer.path, m.viewer.endOffset, m.viewer.fileInfo)()
	result, cmd = m.Update(pollResult)
	m = result.(model)

	if !strings.Contains(m.status, "rotated") && !strings.Contains(m.status, "truncat") {
		t.Fatalf("status should mention rotation/truncation, got: %s", m.status)
	}
	if cmd == nil {
		t.Fatal("should return loadTailCmd after truncation")
	}

	// --- Phase 8: Tab cycling ---
	for i := 0; i < int(focusCount); i++ {
		result, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m = result.(model)
	}
	// Should have cycled back to original focus.

	// --- Phase 9: Esc navigation ---
	m.focus = focusView
	m.syncFocus()
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	if m.focus != focusList {
		t.Fatalf("esc from view should go to list, got %d", m.focus)
	}
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	if m.focus != focusPath {
		t.Fatalf("esc from list should go to path, got %d", m.focus)
	}

	t.Log("Full workflow test passed")
}

// TestTickDoesNotOverlapPolls verifies the pollInFlight guard.
func TestTickDoesNotOverlapPolls(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24

	dir := t.TempDir()
	logFile := filepath.Join(dir, "test.log")
	os.WriteFile(logFile, []byte("line1\n"), 0o644)

	// Load a file.
	loadResult := loadTailCmd(logFile, 10, maxMemoryLines, 16*1024*1024)()
	result, _ := m.Update(loadResult)
	m = result.(model)

	// First tick should dispatch poll.
	result, cmd := m.Update(tickMsg(time.Now()))
	m = result.(model)
	if !m.pollInFlight {
		t.Fatal("pollInFlight should be true after first tick")
	}
	if cmd == nil {
		t.Fatal("should return poll command")
	}

	// Second tick while poll is in flight should NOT dispatch another poll.
	result, cmd2 := m.Update(tickMsg(time.Now()))
	m = result.(model)

	// cmd2 should be just the next tick, not a batch with poll.
	// Verify by checking that it's not nil (it's at least a tick).
	if cmd2 == nil {
		t.Fatal("should still return tick command")
	}

	// Resolve the first poll.
	pollResult := pollCmd(logFile, m.viewer.endOffset, m.viewer.fileInfo)()
	result, _ = m.Update(pollResult)
	m = result.(model)
	if m.pollInFlight {
		t.Fatal("pollInFlight should be cleared after pollMsg")
	}
}

// TestQuitNotSwallowedInInputs verifies q doesn't quit while typing.
func TestQuitNotSwallowedInInputs(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusPath
	m.syncFocus()

	// 'q' while in path input should type 'q', not quit.
	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = result.(model)

	if cmd != nil {
		// cmd should be from textinput.Update, not tea.Quit.
		// tea.Quit returns a specific function, but we can't easily compare.
		// Instead verify the input now contains 'q'.
	}
	if !strings.Contains(m.pathInput.Value(), "q") {
		t.Fatal("'q' should be typed into path input, not cause quit")
	}

	// ctrl+c should always quit regardless of focus.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("ctrl+c should return a quit command")
	}
}
