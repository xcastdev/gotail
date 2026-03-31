package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// parseBuffer
// ---------------------------------------------------------------------------

func TestParseBuffer(t *testing.T) {
	tests := []struct {
		name             string
		data             string
		dropFirstPartial bool
		wantTexts        []string
		wantComplete     []bool
	}{
		{
			name:         "simple_lines",
			data:         "aaa\nbbb\nccc\n",
			wantTexts:    []string{"aaa", "bbb", "ccc"},
			wantComplete: []bool{true, true, true},
		},
		{
			name:         "trailing_partial",
			data:         "aaa\nbbb",
			wantTexts:    []string{"aaa", "bbb"},
			wantComplete: []bool{true, false},
		},
		{
			name:             "drop_first_partial",
			data:             "partial\naaa\nbbb\n",
			dropFirstPartial: true,
			wantTexts:        []string{"aaa", "bbb"},
			wantComplete:     []bool{true, true},
		},
		{
			name:             "drop_first_no_newline",
			data:             "all_one_partial",
			dropFirstPartial: true,
			wantTexts:        nil,
		},
		{
			name:      "empty",
			data:      "",
			wantTexts: nil,
		},
		{
			name:         "single_newline",
			data:         "\n",
			wantTexts:    []string{""},
			wantComplete: []bool{true},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got := parseBuffer([]byte(tt.data), tt.dropFirstPartial)

			if tt.wantTexts == nil {
				if len(got) != 0 {
					t.Fatalf("expected nil, got %d lines", len(got))
				}
				return
			}

			if len(got) != len(tt.wantTexts) {
				t.Fatalf("len = %d, want %d; lines: %+v", len(got), len(tt.wantTexts), got)
			}
			for i := range got {
				if got[i].Text != tt.wantTexts[i] {
					t.Errorf("[%d] text = %q, want %q", i, got[i].Text, tt.wantTexts[i])
				}
				if got[i].Complete != tt.wantComplete[i] {
					t.Errorf("[%d] complete = %v, want %v", i, got[i].Complete, tt.wantComplete[i])
				}
			}
		})
	}
}

func TestParseBufferByteLen(t *testing.T) {
	data := "ab\ncd\ne"
	got := parseBuffer([]byte(data), false)
	// "ab\n" = 3 bytes, "cd\n" = 3 bytes, "e" = 1 byte
	wantLens := []int{3, 3, 1}
	for i, want := range wantLens {
		if got[i].ByteLen != want {
			t.Errorf("[%d] ByteLen = %d, want %d", i, got[i].ByteLen, want)
		}
	}
}

// ---------------------------------------------------------------------------
// selectLastLines
// ---------------------------------------------------------------------------

func TestSelectLastLines(t *testing.T) {
	buf := []byte("partial\naaa\nbbb\nccc\nddd\n")

	t.Run("select_2_with_drop", func(t *testing.T) {
		lines, skip := selectLastLines(buf, true, 2)
		if len(lines) != 2 {
			t.Fatalf("len = %d, want 2", len(lines))
		}
		if lines[0].Text != "ccc" || lines[1].Text != "ddd" {
			t.Fatalf("texts = %q %q, want ccc ddd", lines[0].Text, lines[1].Text)
		}
		// skip should be past "partial\naaa\nbbb\n"
		if skip <= 0 {
			t.Fatalf("skip = %d, want > 0", skip)
		}
	})

	t.Run("select_all_no_drop", func(t *testing.T) {
		buf2 := []byte("aaa\nbbb\n")
		lines, skip := selectLastLines(buf2, false, 10)
		if len(lines) != 2 {
			t.Fatalf("len = %d, want 2", len(lines))
		}
		if skip != 0 {
			t.Fatalf("skip = %d, want 0", skip)
		}
	})
}

// ---------------------------------------------------------------------------
// scanLogs
// ---------------------------------------------------------------------------

func TestScanLogs(t *testing.T) {
	dir := t.TempDir()

	// Create files:
	//   dir/a.log
	//   dir/b.txt  (should be ignored)
	//   dir/sub/c.log
	//   dir/sub/d.LOG  (case-insensitive match)
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		filepath.Join(dir, "a.log"),
		filepath.Join(dir, "b.txt"),
		filepath.Join(sub, "c.log"),
		filepath.Join(sub, "d.LOG"),
	} {
		if err := os.WriteFile(name, []byte("data\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files, err := scanLogs(dir, -1)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("found %d files, want 3: %v", len(files), files)
	}
	// Should be sorted and include a.log, c.log, d.LOG.
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f))
		if ext != ".log" {
			t.Errorf("unexpected file: %s", f)
		}
	}
}

func TestScanLogsNotDir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file.txt")
	os.WriteFile(f, []byte("x"), 0o644)
	_, err := scanLogs(f, -1)
	if err == nil {
		t.Fatal("expected error for non-directory")
	}
}

func TestScanLogsNoExist(t *testing.T) {
	_, err := scanLogs("/no/such/path/ever", -1)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestScanLogsDepthLimited(t *testing.T) {
	dir := t.TempDir()

	// Build:
	//   dir/a.log           (depth 0 file — parent is root)
	//   dir/sub/b.log       (depth 1)
	//   dir/sub/deep/c.log  (depth 2)
	sub := filepath.Join(dir, "sub")
	deep := filepath.Join(sub, "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		filepath.Join(dir, "a.log"),
		filepath.Join(sub, "b.log"),
		filepath.Join(deep, "c.log"),
	} {
		if err := os.WriteFile(name, []byte("data\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name     string
		maxDepth int
		wantN    int
		wantBase []string // basenames expected (sorted)
	}{
		{"depth0", 0, 1, []string{"a.log"}},
		{"depth1", 1, 2, []string{"a.log", "b.log"}},
		{"depth2", 2, 3, []string{"a.log", "b.log", "c.log"}},
		{"unlimited", -1, 3, []string{"a.log", "b.log", "c.log"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := scanLogs(dir, tt.maxDepth)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != tt.wantN {
				t.Fatalf("got %d files, want %d: %v", len(files), tt.wantN, files)
			}
			for i, f := range files {
				base := filepath.Base(f)
				if base != tt.wantBase[i] {
					t.Errorf("[%d] base = %q, want %q", i, base, tt.wantBase[i])
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// readLastNLines
// ---------------------------------------------------------------------------

func TestReadLastNLines(t *testing.T) {
	f := filepath.Join(t.TempDir(), "test.log")

	// Write 500 lines.
	var b strings.Builder
	for i := 1; i <= 500; i++ {
		fmt.Fprintf(&b, "line-%04d\n", i)
	}
	if err := os.WriteFile(f, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("tail_10", func(t *testing.T) {
		lines, start, end, err := readLastNLines(f, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(lines) != 10 {
			t.Fatalf("len = %d, want 10", len(lines))
		}
		if lines[0].Text != "line-0491" {
			t.Fatalf("first = %q, want line-0491", lines[0].Text)
		}
		if lines[9].Text != "line-0500" {
			t.Fatalf("last = %q, want line-0500", lines[9].Text)
		}
		if start <= 0 {
			t.Fatalf("start = %d, want > 0", start)
		}
		st, _ := os.Stat(f)
		if end != st.Size() {
			t.Fatalf("end = %d, want %d", end, st.Size())
		}
	})

	t.Run("tail_more_than_file", func(t *testing.T) {
		lines, start, _, err := readLastNLines(f, 9999)
		if err != nil {
			t.Fatal(err)
		}
		if len(lines) != 500 {
			t.Fatalf("len = %d, want 500", len(lines))
		}
		if start != 0 {
			t.Fatalf("start = %d, want 0", start)
		}
	})

	t.Run("empty_file", func(t *testing.T) {
		empty := filepath.Join(t.TempDir(), "empty.log")
		os.WriteFile(empty, nil, 0o644)
		lines, _, _, err := readLastNLines(empty, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(lines) != 0 {
			t.Fatalf("len = %d, want 0", len(lines))
		}
	})
}

// ---------------------------------------------------------------------------
// readPrevNLines (backfill)
// ---------------------------------------------------------------------------

func TestReadPrevNLines(t *testing.T) {
	f := filepath.Join(t.TempDir(), "test.log")

	var b strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "line-%03d\n", i)
	}
	os.WriteFile(f, []byte(b.String()), 0o644)

	// First, get the last 10 lines to know startOffset.
	_, startOffset, _, err := readLastNLines(f, 10)
	if err != nil {
		t.Fatal(err)
	}

	// Now backfill 10 lines before that.
	prev, newStart, err := readPrevNLines(f, startOffset, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(prev) != 10 {
		t.Fatalf("len = %d, want 10", len(prev))
	}
	// Should be lines 81-90.
	if prev[0].Text != "line-081" {
		t.Fatalf("first backfill = %q, want line-081", prev[0].Text)
	}
	if prev[9].Text != "line-090" {
		t.Fatalf("last backfill = %q, want line-090", prev[9].Text)
	}
	if newStart >= startOffset {
		t.Fatalf("newStart %d should be < startOffset %d", newStart, startOffset)
	}

	t.Run("before_zero", func(t *testing.T) {
		lines, _, err := readPrevNLines(f, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(lines) != 0 {
			t.Fatalf("expected 0, got %d", len(lines))
		}
	})
}

// ---------------------------------------------------------------------------
// readAppendedLines (poll)
// ---------------------------------------------------------------------------

func TestReadAppendedLines(t *testing.T) {
	f := filepath.Join(t.TempDir(), "test.log")

	os.WriteFile(f, []byte("line1\nline2\n"), 0o644)
	st, _ := os.Stat(f)
	initialSize := st.Size()

	t.Run("no_change", func(t *testing.T) {
		lines, eof, trunc, err := readAppendedLines(f, initialSize, nil)
		if err != nil {
			t.Fatal(err)
		}
		if trunc {
			t.Fatal("unexpected truncation")
		}
		if len(lines) != 0 {
			t.Fatalf("len = %d, want 0", len(lines))
		}
		if eof != initialSize {
			t.Fatalf("eof = %d, want %d", eof, initialSize)
		}
	})

	t.Run("append", func(t *testing.T) {
		fh, _ := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
		fh.WriteString("line3\nline4\n")
		fh.Close()

		lines, eof, trunc, err := readAppendedLines(f, initialSize, nil)
		if err != nil {
			t.Fatal(err)
		}
		if trunc {
			t.Fatal("unexpected truncation")
		}
		if len(lines) != 2 {
			t.Fatalf("len = %d, want 2", len(lines))
		}
		if lines[0].Text != "line3" || lines[1].Text != "line4" {
			t.Fatalf("texts = %q %q", lines[0].Text, lines[1].Text)
		}
		st2, _ := os.Stat(f)
		if eof != st2.Size() {
			t.Fatalf("eof = %d, want %d", eof, st2.Size())
		}
	})

	t.Run("truncation", func(t *testing.T) {
		// Simulate truncation by reading from beyond file size.
		_, _, trunc, err := readAppendedLines(f, 999999, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !trunc {
			t.Fatal("expected truncation")
		}
	})

	t.Run("file_removed", func(t *testing.T) {
		gone := filepath.Join(t.TempDir(), "gone.log")
		_, _, trunc, err := readAppendedLines(gone, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !trunc {
			t.Fatal("expected truncation for missing file")
		}
	})
}

// ---------------------------------------------------------------------------
// readAppendedLines — file replacement (inode change)
// ---------------------------------------------------------------------------

func TestReadAppendedLinesFileReplaced(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.log")

	// Write original file and capture its identity.
	os.WriteFile(f, []byte("original\n"), 0o644)
	origInfo, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate log rotation: rename the old file away, then create a new
	// file at the same path. The new file gets a different inode because
	// the old inode is still alive (held by the renamed file).
	rotated := filepath.Join(dir, "test.log.1")
	if err := os.Rename(f, rotated); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte("replacement-line-longer-than-original\n"), 0o644)

	// Poll with the original FileInfo. Even though the file is *larger*
	// than before, the inode change should trigger truncated=true.
	_, _, trunc, err := readAppendedLines(f, 0, origInfo)
	if err != nil {
		t.Fatal(err)
	}
	if !trunc {
		t.Fatal("expected truncation when file inode changed (log rotation)")
	}
}

func TestReadAppendedLinesSameFile(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.log")

	os.WriteFile(f, []byte("line1\n"), 0o644)
	origInfo, _ := os.Stat(f)

	// Append to the same file (same inode).
	fh, _ := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
	fh.WriteString("line2\n")
	fh.Close()

	lines, _, trunc, err := readAppendedLines(f, 6, origInfo) // 6 = len("line1\n")
	if err != nil {
		t.Fatal(err)
	}
	if trunc {
		t.Fatal("same-file append should not be truncated")
	}
	if len(lines) != 1 || lines[0].Text != "line2" {
		t.Fatalf("got %+v, want [line2]", lines)
	}
}

// ---------------------------------------------------------------------------
// Backfill contiguity — the most important correctness property.
// Repeatedly backfilling should reconstruct the entire file without gaps
// or duplicates.
// ---------------------------------------------------------------------------

func TestBackfillContiguity(t *testing.T) {
	f := filepath.Join(t.TempDir(), "big.log")

	// Write 500 lines.
	var b strings.Builder
	for i := 1; i <= 500; i++ {
		fmt.Fprintf(&b, "line-%04d\n", i)
	}
	os.WriteFile(f, []byte(b.String()), 0o644)

	// Tail the last 20 lines.
	tail, startOff, endOff, err := readLastNLines(f, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail) != 20 {
		t.Fatalf("tail len = %d, want 20", len(tail))
	}

	// Repeatedly backfill in chunks of 30 until we reach the start of file.
	all := make([]logLine, 0, 500)
	all = append(all, tail...)
	cursor := startOff

	for cursor > 0 {
		prev, newStart, err := readPrevNLines(f, cursor, 30)
		if err != nil {
			t.Fatal(err)
		}
		if len(prev) == 0 {
			break
		}
		// Prepend.
		all = append(prev, all...)
		cursor = newStart
	}

	_ = endOff

	// Verify we have all 500 lines in order.
	if len(all) != 500 {
		t.Fatalf("total lines = %d, want 500", len(all))
	}
	for i, ln := range all {
		want := fmt.Sprintf("line-%04d", i+1)
		if ln.Text != want {
			t.Fatalf("[%d] text = %q, want %q", i, ln.Text, want)
		}
		if !ln.Complete {
			t.Fatalf("[%d] should be complete", i)
		}
	}

	// Verify byte offsets form a contiguous range from 0 to file size.
	totalBytes := sumBytes(all)
	st, _ := os.Stat(f)
	if int64(totalBytes) != st.Size() {
		t.Fatalf("total bytes = %d, file size = %d", totalBytes, st.Size())
	}
	if cursor != 0 {
		t.Fatalf("cursor should be 0 (start of file), got %d", cursor)
	}
}

// TestBackfillThenPollContiguity verifies that backfill lines + tail lines +
// polled lines are contiguous (no gaps at the join points).
func TestBackfillThenPollContiguity(t *testing.T) {
	f := filepath.Join(t.TempDir(), "test.log")

	var b strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "line-%04d\n", i)
	}
	os.WriteFile(f, []byte(b.String()), 0o644)

	// Tail the last 10.
	tail, startOff, endOff, err := readLastNLines(f, 10)
	if err != nil {
		t.Fatal(err)
	}

	// Backfill 10 more.
	prev, newStart, err := readPrevNLines(f, startOff, 10)
	if err != nil {
		t.Fatal(err)
	}

	// Append 5 new lines to the file.
	fh, _ := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
	for i := 101; i <= 105; i++ {
		fmt.Fprintf(fh, "line-%04d\n", i)
	}
	fh.Close()

	// Poll from where tail left off.
	polled, newEOF, trunc, err := readAppendedLines(f, endOff, nil)
	if err != nil {
		t.Fatal(err)
	}
	if trunc {
		t.Fatal("unexpected truncation")
	}

	// Combine all: prev + tail + polled.
	all := make([]logLine, 0)
	all = append(all, prev...)
	all = append(all, tail...)
	all = append(all, polled...)

	// Should be lines 81-105 (25 lines).
	if len(all) != 25 {
		t.Fatalf("total = %d, want 25", len(all))
	}
	for i, ln := range all {
		want := fmt.Sprintf("line-%04d", 81+i)
		if ln.Text != want {
			t.Fatalf("[%d] text = %q, want %q", i, ln.Text, want)
		}
	}

	// Byte coverage check.
	totalBytes := sumBytes(all)
	st, _ := os.Stat(f)
	expectedBytes := st.Size() - newStart
	if int64(totalBytes) != expectedBytes {
		t.Fatalf("bytes = %d, want %d (file %d - start %d)",
			totalBytes, expectedBytes, st.Size(), newStart)
	}
	if newEOF != st.Size() {
		t.Fatalf("newEOF = %d, want %d", newEOF, st.Size())
	}
}

func TestReadAppendedLinesCapped(t *testing.T) {
	// Verify that a very large append doesn't get read in one shot.
	f := filepath.Join(t.TempDir(), "big.log")
	// Write 1MB+ of data.
	data := strings.Repeat("x]", 600*1024) + "\n"
	os.WriteFile(f, []byte(data), 0o644)

	lines, eof, _, err := readAppendedLines(f, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(f)
	// eof should be capped to maxPollRead, not full file size.
	if st.Size() > maxPollRead && eof >= st.Size() {
		t.Fatalf("eof %d should be < file size %d (capped read)", eof, st.Size())
	}
	_ = lines // just verify no crash
}
