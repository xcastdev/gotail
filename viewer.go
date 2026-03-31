package main

import "os"

// logLine is a single parsed line from a log file. ByteLen includes the
// trailing newline (if Complete is true) so byte-offset arithmetic stays
// accurate without re-scanning the text.
type logLine struct {
	Text     string
	ByteLen  int
	Complete bool // true when terminated by \n
}

// viewer holds the state for a single open log file. It tracks the byte
// window [startOffset, endOffset) that is currently materialised in memory
// and provides a scroll position (viewTop) for the UI viewport.
type viewer struct {
	path        string
	lines       []logLine
	startOffset int64       // file byte offset where lines[0] begins
	endOffset   int64       // file byte offset just past the last byte we've read
	fileInfo    os.FileInfo // identity snapshot taken at load; used to detect replacement
	viewTop     int         // index into lines[] shown at the top of the viewport
	follow      bool        // when true, auto-scroll to bottom on new data
}

// atBottom reports whether the viewport is scrolled to the bottom.
func (v *viewer) atBottom(viewHeight int) bool {
	if viewHeight <= 0 {
		return true
	}
	maxTop := iMax(0, len(v.lines)-viewHeight)
	return v.viewTop >= maxTop
}

// scrollToBottom moves the viewport to show the most recent lines and
// enables follow mode.
func (v *viewer) scrollToBottom(viewHeight int) {
	v.viewTop = iMax(0, len(v.lines)-viewHeight)
	v.follow = true
}

// lastLinePartial returns true when the last stored line was not terminated
// by a newline (i.e. data was cut mid-line during a read).
func (v *viewer) lastLinePartial() bool {
	if len(v.lines) == 0 {
		return false
	}
	return !v.lines[len(v.lines)-1].Complete
}

// mergeAppended incorporates newly polled lines, handles partial-line
// continuation, and enforces the memory budget.
//
// Memory strategy:
//   - When following (at bottom): enforce lineBudget/byteBudget immediately.
//   - When scrolled up: allow up to 2× both budgets before forcing a trim
//     back to the nominal budget. This avoids jarring viewport jumps while
//     the user is reading, but still prevents unbounded growth.
func (v *viewer) mergeAppended(appended []logLine, newEOF int64, viewHeight int, lineBudget int, byteBudget int64) {
	wasAtBottom := v.atBottom(viewHeight) || v.follow

	// Continue a partial last line with the first appended fragment.
	if v.lastLinePartial() && len(appended) > 0 {
		last := len(v.lines) - 1
		v.lines[last].Text += appended[0].Text
		v.lines[last].ByteLen += appended[0].ByteLen
		v.lines[last].Complete = appended[0].Complete
		appended = appended[1:]
	}

	v.lines = append(v.lines, appended...)
	v.endOffset = newEOF

	// Enforce memory budget.
	limit := lineBudget
	byteLim := byteBudget
	if !wasAtBottom {
		limit = lineBudget * 2
		byteLim = byteBudget * 2
	}
	if len(v.lines) > limit || retainedBytes(v.lines) > byteLim {
		trimmed, dropped := trimOldestToBudget(v.lines, lineBudget, byteBudget)
		excess := len(v.lines) - len(trimmed)
		v.startOffset += dropped
		v.lines = append([]logLine(nil), trimmed...)
		v.viewTop = iMax(0, v.viewTop-excess)
	}

	if wasAtBottom {
		v.scrollToBottom(viewHeight)
	}
}

// retainedBytes returns the total byte size of all lines as int64.
func retainedBytes(lines []logLine) int64 {
	var total int64
	for _, ln := range lines {
		total += int64(ln.ByteLen)
	}
	return total
}

// trimOldestToBudget removes lines from the front (oldest) until the slice
// fits within both lineBudget and byteBudget. It returns the trimmed slice
// and the total bytes dropped.
func trimOldestToBudget(lines []logLine, lineBudget int, byteBudget int64) ([]logLine, int64) {
	if len(lines) <= lineBudget && retainedBytes(lines) <= byteBudget {
		return lines, 0
	}

	var dropped int64
	for len(lines) > lineBudget || retainedBytes(lines) > byteBudget {
		if len(lines) == 0 {
			break
		}
		dropped += int64(lines[0].ByteLen)
		lines = lines[1:]
	}
	return lines, dropped
}

// trimNewestToBudget removes lines from the back (newest) until the slice
// fits within both lineBudget and byteBudget. It returns the trimmed slice
// and the total bytes dropped.
func trimNewestToBudget(lines []logLine, lineBudget int, byteBudget int64) ([]logLine, int64) {
	if len(lines) <= lineBudget && retainedBytes(lines) <= byteBudget {
		return lines, 0
	}

	var dropped int64
	for len(lines) > lineBudget || retainedBytes(lines) > byteBudget {
		if len(lines) == 0 {
			break
		}
		last := len(lines) - 1
		dropped += int64(lines[last].ByteLen)
		lines = lines[:last]
	}
	return lines, dropped
}
