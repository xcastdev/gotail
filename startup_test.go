package main

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// ---------------------------------------------------------------------------
// Init() dispatches startup scan
// ---------------------------------------------------------------------------

func TestInitDispatchesStartupScan(t *testing.T) {
	// Create a temp directory with a .log file so the scan has something to find.
	dir := t.TempDir()
	logFile := filepath.Join(dir, "app.log")
	os.WriteFile(logFile, []byte("test\n"), 0o644)

	cfg := startupConfig{
		rootDir:    dir,
		maxDepth:   2,
		lineBudget: 4000,
		byteBudget: 16 * 1024 * 1024,
	}

	m := newModel(cfg)
	batchCmd := m.Init()

	// Init() returns a tea.Batch of multiple commands. Execute the batch to
	// get all sub-commands, then execute each to find the scanMsg.
	if batchCmd == nil {
		t.Fatal("Init() returned nil command")
	}

	// Execute the batch command to get sub-messages.
	batchMsg := batchCmd()

	// tea.Batch returns a tea.BatchMsg (which is []tea.Cmd).
	cmds, ok := batchMsg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg, got %T", batchMsg)
	}

	// Execute each sub-command and find the scanMsg.
	var found bool
	for _, cmd := range cmds {
		if cmd == nil {
			continue
		}
		msg := cmd()
		if msg == nil {
			continue
		}
		if sm, ok := msg.(scanMsg); ok {
			found = true
			// Verify the scan used the configured root directory.
			if sm.root != dir {
				t.Fatalf("scan root = %q, want %q", sm.root, dir)
			}
			// Verify the scan found our log file (maxDepth=2 should allow it).
			if len(sm.files) == 0 {
				t.Fatal("expected scan to find at least one .log file")
			}
			// Verify the found file is our test file.
			foundFile := false
			abs, _ := filepath.Abs(logFile)
			for _, f := range sm.files {
				if f == abs {
					foundFile = true
					break
				}
			}
			if !foundFile {
				t.Fatalf("scan did not find %q in %v", abs, sm.files)
			}
			break
		}
	}
	if !found {
		t.Fatal("Init() batch did not contain a scan command that produces scanMsg")
	}
}

func TestInitDispatchesStartupScanRespectsMaxDepth(t *testing.T) {
	// Create a nested directory structure:
	// dir/
	//   shallow.log        (depth 0)
	//   sub1/
	//     deep.log         (depth 1)
	//     sub2/
	//       verydeep.log   (depth 2)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "shallow.log"), []byte("test\n"), 0o644)
	sub1 := filepath.Join(dir, "sub1")
	os.MkdirAll(sub1, 0o755)
	os.WriteFile(filepath.Join(sub1, "deep.log"), []byte("test\n"), 0o644)
	sub2 := filepath.Join(sub1, "sub2")
	os.MkdirAll(sub2, 0o755)
	os.WriteFile(filepath.Join(sub2, "verydeep.log"), []byte("test\n"), 0o644)

	// maxDepth=0 should only find shallow.log
	cfg := startupConfig{
		rootDir:    dir,
		maxDepth:   0,
		lineBudget: 4000,
		byteBudget: 16 * 1024 * 1024,
	}

	m := newModel(cfg)
	batchCmd := m.Init()
	batchMsg := batchCmd()
	cmds, ok := batchMsg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg, got %T", batchMsg)
	}

	for _, cmd := range cmds {
		if cmd == nil {
			continue
		}
		msg := cmd()
		if sm, ok := msg.(scanMsg); ok {
			if len(sm.files) != 1 {
				t.Fatalf("maxDepth=0: expected 1 file, got %d: %v", len(sm.files), sm.files)
			}
			break
		}
	}
}

// ---------------------------------------------------------------------------
// Path input Enter uses model's maxDepth
// ---------------------------------------------------------------------------

func TestUpdatePathInputEnterUsesModelDepth(t *testing.T) {
	// Create a nested directory structure.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "root.log"), []byte("test\n"), 0o644)
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, "nested.log"), []byte("test\n"), 0o644)

	// Model with maxDepth=0 (root only).
	cfg := startupConfig{
		rootDir:    dir,
		maxDepth:   0,
		lineBudget: 4000,
		byteBudget: 16 * 1024 * 1024,
	}
	m := newModel(cfg)
	m.width = 80
	m.height = 24
	m.focus = focusPath
	m.syncFocus()
	m.pathInput.SetValue(dir)

	// Press Enter to trigger rescan.
	result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = result.(model)
	if cmd == nil {
		t.Fatal("Enter in path input should return a scan command")
	}

	// Execute the scan command and verify maxDepth is respected.
	msg := cmd()
	sm, ok := msg.(scanMsg)
	if !ok {
		t.Fatalf("expected scanMsg, got %T", msg)
	}

	// With maxDepth=0, only root.log should be found (not nested.log).
	if len(sm.files) != 1 {
		t.Fatalf("maxDepth=0 rescan: expected 1 file, got %d: %v", len(sm.files), sm.files)
	}

	// Verify the root was correct.
	if sm.root != dir {
		t.Fatalf("scan root = %q, want %q", sm.root, dir)
	}

	// Now test with maxDepth=-1 (unlimited).
	m.maxDepth = -1
	m.pathInput.SetValue(dir)
	m.focus = focusPath
	m.syncFocus()

	result2, cmd2 := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = result2
	if cmd2 == nil {
		t.Fatal("Enter should return a scan command")
	}

	msg2 := cmd2()
	sm2, ok := msg2.(scanMsg)
	if !ok {
		t.Fatalf("expected scanMsg, got %T", msg2)
	}

	// With maxDepth=-1, both files should be found.
	if len(sm2.files) != 2 {
		t.Fatalf("maxDepth=-1 rescan: expected 2 files, got %d: %v", len(sm2.files), sm2.files)
	}
}
