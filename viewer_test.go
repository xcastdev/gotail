package main

import "testing"

func makeLines(n int, byteLen int) []logLine {
	lines := make([]logLine, n)
	for i := range lines {
		lines[i] = logLine{Text: "x", ByteLen: byteLen, Complete: true}
	}
	return lines
}

func TestViewerAtBottom(t *testing.T) {
	// 10 lines, viewHeight=10 → maxTop = max(0,10-10) = 0 → viewTop=0 IS bottom.
	v := &viewer{lines: makeLines(10, 5)}
	v.viewTop = 0
	if !v.atBottom(10) {
		t.Fatal("with 10 lines and vh=10, viewTop=0 should be at bottom")
	}

	// 20 lines, viewHeight=10 → maxTop = 10. viewTop=5 is NOT bottom.
	v.lines = makeLines(20, 5)
	v.viewTop = 5
	if v.atBottom(10) {
		t.Fatal("should not be at bottom with viewTop=5, lines=20, vh=10")
	}

	// viewTop=10 IS bottom.
	v.viewTop = 10
	if !v.atBottom(10) {
		t.Fatal("should be at bottom with viewTop=10, lines=20, vh=10")
	}

	// viewHeight <= 0 always counts as bottom.
	if !v.atBottom(0) {
		t.Fatal("viewHeight=0 should always be at bottom")
	}
}

func TestViewerScrollToBottom(t *testing.T) {
	v := &viewer{lines: makeLines(50, 5), viewTop: 0, follow: false}
	v.scrollToBottom(20)
	if v.viewTop != 30 {
		t.Fatalf("viewTop = %d, want 30", v.viewTop)
	}
	if !v.follow {
		t.Fatal("follow should be true")
	}
}

func TestViewerLastLinePartial(t *testing.T) {
	v := &viewer{}
	if v.lastLinePartial() {
		t.Fatal("empty viewer should not have partial")
	}

	v.lines = []logLine{{Complete: true}}
	if v.lastLinePartial() {
		t.Fatal("complete line should not be partial")
	}

	v.lines = []logLine{{Complete: false}}
	if !v.lastLinePartial() {
		t.Fatal("incomplete line should be partial")
	}
}

func TestMergeAppendedPartialContinuation(t *testing.T) {
	v := &viewer{
		lines:     []logLine{{Text: "hello ", ByteLen: 6, Complete: false}},
		endOffset: 6,
		follow:    true,
	}

	appended := []logLine{
		{Text: "world", ByteLen: 6, Complete: true}, // "world\n"
		{Text: "next", ByteLen: 5, Complete: true},
	}

	v.mergeAppended(appended, 17, 10, maxMemoryLines, 16*1024*1024)

	if len(v.lines) != 2 {
		t.Fatalf("len = %d, want 2", len(v.lines))
	}
	if v.lines[0].Text != "hello world" {
		t.Fatalf("merged text = %q, want %q", v.lines[0].Text, "hello world")
	}
	if !v.lines[0].Complete {
		t.Fatal("merged line should be complete")
	}
	if v.lines[0].ByteLen != 12 {
		t.Fatalf("merged ByteLen = %d, want 12", v.lines[0].ByteLen)
	}
}

func TestMergeAppendedMemoryCapFollow(t *testing.T) {
	// When following, enforce maxMemoryLines strictly.
	v := &viewer{
		lines:       makeLines(maxMemoryLines-5, 10),
		startOffset: 0,
		endOffset:   int64((maxMemoryLines - 5) * 10),
		follow:      true,
	}
	v.scrollToBottom(20)

	appended := makeLines(100, 10)
	newEOF := v.endOffset + int64(100*10)
	v.mergeAppended(appended, newEOF, 20, maxMemoryLines, 16*1024*1024)

	if len(v.lines) > maxMemoryLines {
		t.Fatalf("lines = %d, should be <= %d", len(v.lines), maxMemoryLines)
	}
	if v.startOffset == 0 {
		t.Fatal("startOffset should have advanced after trim")
	}
}

func TestMergeAppendedMemoryCapScrolledUp(t *testing.T) {
	// When scrolled up, allow up to 2x before trimming.
	v := &viewer{
		lines:       makeLines(maxMemoryLines+100, 10),
		startOffset: 0,
		endOffset:   int64((maxMemoryLines + 100) * 10),
		viewTop:     0, // scrolled to top
		follow:      false,
	}

	// This is under 2x, so no trim should happen.
	appended := makeLines(10, 10)
	newEOF := v.endOffset + int64(10*10)
	v.mergeAppended(appended, newEOF, 20, maxMemoryLines, 16*1024*1024)

	if len(v.lines) <= maxMemoryLines {
		t.Fatalf("lines should exceed maxMemoryLines (got %d)", len(v.lines))
	}

	// Now push past 2x to force trim.
	v.lines = makeLines(maxMemoryLines*2+100, 10)
	v.startOffset = 0
	v.endOffset = int64(len(v.lines) * 10)
	v.viewTop = 0
	v.follow = false

	appended2 := makeLines(10, 10)
	newEOF2 := v.endOffset + int64(10*10)
	v.mergeAppended(appended2, newEOF2, 20, maxMemoryLines, 16*1024*1024)

	if len(v.lines) > maxMemoryLines*2 {
		// After trim, should be back to maxMemoryLines.
		if len(v.lines) != maxMemoryLines {
			t.Fatalf("after forced trim: lines = %d, want %d", len(v.lines), maxMemoryLines)
		}
	}
}

func TestMergeAppendedViewTopAdjustment(t *testing.T) {
	v := &viewer{
		lines:       makeLines(maxMemoryLines, 10),
		startOffset: 0,
		endOffset:   int64(maxMemoryLines * 10),
		viewTop:     100,
		follow:      true,
	}

	appended := makeLines(200, 10)
	newEOF := v.endOffset + int64(200*10)
	v.mergeAppended(appended, newEOF, 20, maxMemoryLines, 16*1024*1024)

	// viewTop should be adjusted and non-negative.
	if v.viewTop < 0 {
		t.Fatalf("viewTop = %d, should be >= 0", v.viewTop)
	}
}

// ---------------------------------------------------------------------------
// retainedBytes
// ---------------------------------------------------------------------------

func TestRetainedBytesEmpty(t *testing.T) {
	if got := retainedBytes(nil); got != 0 {
		t.Fatalf("retainedBytes(nil) = %d, want 0", got)
	}
	if got := retainedBytes([]logLine{}); got != 0 {
		t.Fatalf("retainedBytes([]) = %d, want 0", got)
	}
}

func TestRetainedBytesKnown(t *testing.T) {
	lines := makeLines(10, 100)
	if got := retainedBytes(lines); got != 1000 {
		t.Fatalf("retainedBytes = %d, want 1000", got)
	}

	// Mixed sizes.
	mixed := []logLine{
		{Text: "a", ByteLen: 50, Complete: true},
		{Text: "b", ByteLen: 150, Complete: true},
		{Text: "c", ByteLen: 1, Complete: true},
	}
	if got := retainedBytes(mixed); got != 201 {
		t.Fatalf("retainedBytes(mixed) = %d, want 201", got)
	}
}

// ---------------------------------------------------------------------------
// trimOldestToBudget
// ---------------------------------------------------------------------------

func TestTrimOldestUnderBothBudgets(t *testing.T) {
	lines := makeLines(5, 100) // 5 lines, 500 bytes
	trimmed, dropped := trimOldestToBudget(lines, 10, 99999)
	if len(trimmed) != 5 {
		t.Fatalf("len = %d, want 5", len(trimmed))
	}
	if dropped != 0 {
		t.Fatalf("dropped = %d, want 0", dropped)
	}
}

func TestTrimOldestOverLineBudgetOnly(t *testing.T) {
	// 10 lines of 100 bytes each = 1000 bytes total.
	// lineBudget=5, byteBudget=99999 → line budget wins, keep last 5.
	lines := makeLines(10, 100)
	trimmed, dropped := trimOldestToBudget(lines, 5, 99999)
	if len(trimmed) != 5 {
		t.Fatalf("len = %d, want 5", len(trimmed))
	}
	if dropped != 500 {
		t.Fatalf("dropped = %d, want 500", dropped)
	}
}

func TestTrimOldestOverByteBudgetOnly(t *testing.T) {
	// 10 lines of 200 bytes = 2000 bytes total.
	// lineBudget=100 (generous), byteBudget=600 → byte budget wins.
	// Must drop until <=600 bytes: keep 3 lines (600 bytes), drop 7 (1400).
	lines := makeLines(10, 200)
	trimmed, dropped := trimOldestToBudget(lines, 100, 600)
	if len(trimmed) != 3 {
		t.Fatalf("len = %d, want 3", len(trimmed))
	}
	if dropped != 1400 {
		t.Fatalf("dropped = %d, want 1400", dropped)
	}
}

func TestTrimOldestOverBoth(t *testing.T) {
	// 20 lines of 100 bytes = 2000 bytes.
	// lineBudget=8, byteBudget=500 → byte budget is stricter (500/100 = 5 lines).
	lines := makeLines(20, 100)
	trimmed, dropped := trimOldestToBudget(lines, 8, 500)
	if len(trimmed) != 5 {
		t.Fatalf("len = %d, want 5", len(trimmed))
	}
	if dropped != 1500 {
		t.Fatalf("dropped = %d, want 1500", dropped)
	}
}

func TestTrimOldestAllTrimmed(t *testing.T) {
	// byteBudget=0 forces everything out.
	lines := makeLines(5, 100)
	trimmed, dropped := trimOldestToBudget(lines, 0, 0)
	if len(trimmed) != 0 {
		t.Fatalf("len = %d, want 0", len(trimmed))
	}
	if dropped != 500 {
		t.Fatalf("dropped = %d, want 500", dropped)
	}
}

func TestTrimOldestPreservesNewest(t *testing.T) {
	// Give each line a unique Text so we can verify ordering.
	lines := []logLine{
		{Text: "line0", ByteLen: 100, Complete: true},
		{Text: "line1", ByteLen: 100, Complete: true},
		{Text: "line2", ByteLen: 100, Complete: true},
		{Text: "line3", ByteLen: 100, Complete: true},
		{Text: "line4", ByteLen: 100, Complete: true},
	}
	trimmed, dropped := trimOldestToBudget(lines, 3, 99999)
	if len(trimmed) != 3 {
		t.Fatalf("len = %d, want 3", len(trimmed))
	}
	if dropped != 200 {
		t.Fatalf("dropped = %d, want 200", dropped)
	}
	// The newest 3 lines (line2, line3, line4) should remain.
	expected := []string{"line2", "line3", "line4"}
	for i, want := range expected {
		if trimmed[i].Text != want {
			t.Fatalf("trimmed[%d].Text = %q, want %q", i, trimmed[i].Text, want)
		}
	}
}

// ---------------------------------------------------------------------------
// trimNewestToBudget
// ---------------------------------------------------------------------------

func TestTrimNewestUnderBothBudgets(t *testing.T) {
	lines := makeLines(5, 100)
	trimmed, dropped := trimNewestToBudget(lines, 10, 99999)
	if len(trimmed) != 5 {
		t.Fatalf("len = %d, want 5", len(trimmed))
	}
	if dropped != 0 {
		t.Fatalf("dropped = %d, want 0", dropped)
	}
}

func TestTrimNewestOverLineBudgetOnly(t *testing.T) {
	lines := makeLines(10, 100)
	trimmed, dropped := trimNewestToBudget(lines, 5, 99999)
	if len(trimmed) != 5 {
		t.Fatalf("len = %d, want 5", len(trimmed))
	}
	if dropped != 500 {
		t.Fatalf("dropped = %d, want 500", dropped)
	}
}

func TestTrimNewestOverByteBudgetOnly(t *testing.T) {
	// 10 lines of 200 bytes = 2000 bytes.
	// lineBudget=100, byteBudget=600 → keep 3 lines (600 bytes), drop 7 (1400).
	lines := makeLines(10, 200)
	trimmed, dropped := trimNewestToBudget(lines, 100, 600)
	if len(trimmed) != 3 {
		t.Fatalf("len = %d, want 3", len(trimmed))
	}
	if dropped != 1400 {
		t.Fatalf("dropped = %d, want 1400", dropped)
	}
}

func TestTrimNewestOverBoth(t *testing.T) {
	// 20 lines of 100 bytes = 2000 bytes.
	// lineBudget=8, byteBudget=500 → byte budget stricter (5 lines).
	lines := makeLines(20, 100)
	trimmed, dropped := trimNewestToBudget(lines, 8, 500)
	if len(trimmed) != 5 {
		t.Fatalf("len = %d, want 5", len(trimmed))
	}
	if dropped != 1500 {
		t.Fatalf("dropped = %d, want 1500", dropped)
	}
}

func TestTrimNewestPreservesOldest(t *testing.T) {
	lines := []logLine{
		{Text: "line0", ByteLen: 100, Complete: true},
		{Text: "line1", ByteLen: 100, Complete: true},
		{Text: "line2", ByteLen: 100, Complete: true},
		{Text: "line3", ByteLen: 100, Complete: true},
		{Text: "line4", ByteLen: 100, Complete: true},
	}
	trimmed, dropped := trimNewestToBudget(lines, 3, 99999)
	if len(trimmed) != 3 {
		t.Fatalf("len = %d, want 3", len(trimmed))
	}
	if dropped != 200 {
		t.Fatalf("dropped = %d, want 200", dropped)
	}
	// The oldest 3 lines (line0, line1, line2) should remain.
	expected := []string{"line0", "line1", "line2"}
	for i, want := range expected {
		if trimmed[i].Text != want {
			t.Fatalf("trimmed[%d].Text = %q, want %q", i, trimmed[i].Text, want)
		}
	}
}

// ---------------------------------------------------------------------------
// mergeAppended — byte budget 2x headroom when scrolled up
// ---------------------------------------------------------------------------

func TestMergeAppendedByteBudgetScrolledUpHeadroom(t *testing.T) {
	// Use a generous line budget so that only the byte budget is the binding
	// constraint. Each line is 200 bytes; byte budget is 2000 (holds 10 lines).
	const byteBudget int64 = 2000
	const linePerByte = 200
	const lineBudget = 10000 // very generous, won't trigger
	const viewHeight = 5

	// Start with 10 lines (exactly at byte budget).
	// With viewHeight=5, maxTop = max(0, 10-5) = 5.
	// Set viewTop=0 so the viewer is scrolled up (0 < 5 → not at bottom).
	v := &viewer{
		lines:       makeLines(10, linePerByte),
		startOffset: 0,
		endOffset:   int64(10 * linePerByte),
		viewTop:     0, // scrolled to top, NOT at bottom
		follow:      false,
	}

	// Append 5 lines → total 15 lines = 3000 bytes. This is under 2*byteBudget
	// (4000), so no trim should happen.
	appended1 := makeLines(5, linePerByte)
	newEOF1 := v.endOffset + int64(5*linePerByte)
	v.mergeAppended(appended1, newEOF1, viewHeight, lineBudget, byteBudget)

	if len(v.lines) != 15 {
		t.Fatalf("after first append: lines = %d, want 15 (under 2x headroom)", len(v.lines))
	}
	if retainedBytes(v.lines) != 3000 {
		t.Fatalf("after first append: bytes = %d, want 3000", retainedBytes(v.lines))
	}

	// Append 6 more lines → total 21 lines = 4200 bytes. This exceeds
	// 2*byteBudget (4000), so a trim back to byteBudget (2000, i.e. 10 lines)
	// should fire.
	appended2 := makeLines(6, linePerByte)
	newEOF2 := v.endOffset + int64(6*linePerByte)
	v.mergeAppended(appended2, newEOF2, viewHeight, lineBudget, byteBudget)

	retained := retainedBytes(v.lines)
	if retained > byteBudget {
		t.Fatalf("after trim: retained bytes = %d, want <= %d", retained, byteBudget)
	}
	if len(v.lines) > 10 {
		t.Fatalf("after trim: lines = %d, want <= 10", len(v.lines))
	}

	// startOffset should have advanced (oldest lines were dropped).
	if v.startOffset == 0 {
		t.Fatal("startOffset should have advanced after byte-budget trim")
	}
}
