package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	readChunkSize int64 = 32 * 1024  // 32 KiB per backward-read chunk
	maxPollRead   int64 = 512 * 1024 // cap a single poll read to 512 KiB
)

// ---------------------------------------------------------------------------
// Directory scanning
// ---------------------------------------------------------------------------

// scanLogs walks root and returns every *.log file path, sorted.
// Unreadable subdirectories are silently skipped so one permission error does
// not abort the whole scan.
//
// maxDepth controls how deep into the directory tree the scan goes:
//
//	< 0  — unlimited (full recursive walk)
//	  0  — only files directly inside root
//	  1  — root + one level of subdirectories
//	  …and so on.
//
// Depth is measured relative to root (root itself is depth 0).
func scanLogs(root string, maxDepth int) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", root)
	}

	var files []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil // skip unreadable entries
		}

		// Compute depth relative to root for non-root entries.
		if path != root && maxDepth >= 0 {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			depth := strings.Count(rel, string(filepath.Separator)) + 1
			if d.IsDir() {
				// The directory itself sits at this depth; its children
				// would be depth+1. Prune if even entering it would
				// exceed the limit.
				if depth > maxDepth {
					return fs.SkipDir
				}
				return nil
			}
			// For files, depth equals the number of path components.
			// A file is reachable only if its parent dir depth ≤ maxDepth,
			// which is depth-1 for the parent, but depth counts components
			// including the filename. Parent depth = depth - 1.
			if depth-1 > maxDepth {
				return nil
			}
		} else if d.IsDir() {
			return nil
		}

		if strings.EqualFold(filepath.Ext(d.Name()), ".log") {
			abs, absErr := filepath.Abs(path)
			if absErr == nil {
				path = abs
			}
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(files)
	return files, nil
}

// ---------------------------------------------------------------------------
// Tail-read (initial load)
// ---------------------------------------------------------------------------

// readLastNLines reads the last n complete lines from path by scanning
// backwards in readChunkSize increments. It returns:
//   - the parsed lines
//   - startOffset: byte position where the first returned line begins
//   - endOffset: file size at the time of reading (== EOF)
func readLastNLines(path string, n int) ([]logLine, int64, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, 0, 0, err
	}

	size := st.Size()
	if size == 0 {
		return nil, 0, 0, nil
	}

	// We need n+1 parsed lines because dropFirstPartial may discard one when
	// the buffer doesn't start at byte 0.
	buf, pos, err := readBackward(f, size, n+1)
	if err != nil {
		return nil, 0, 0, err
	}

	selected, skip := selectLastLines(buf, pos > 0, n)
	return selected, pos + int64(skip), size, nil
}

// ---------------------------------------------------------------------------
// Backfill-read (scroll up)
// ---------------------------------------------------------------------------

// readPrevNLines reads up to n lines immediately before the byte offset
// "before" in the file. Returns the parsed lines and the new start offset.
func readPrevNLines(path string, before int64, n int) ([]logLine, int64, error) {
	if before <= 0 {
		return nil, 0, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	buf, pos, err := readBackward(f, before, n)
	if err != nil {
		return nil, 0, err
	}

	selected, skip := selectLastLines(buf, pos > 0, n)
	return selected, pos + int64(skip), nil
}

// readBackward reads chunks of readChunkSize backwards from endPos until at
// least minLines usable lines have been collected (or the start of file is
// reached). It collects chunks in order and joins once to avoid O(k²) copies.
func readBackward(f *os.File, endPos int64, minLines int) ([]byte, int64, error) {
	pos := endPos
	var chunks [][]byte
	totalLen := 0

	for {
		start := pos - readChunkSize
		if start < 0 {
			start = 0
		}

		chunk := make([]byte, pos-start)
		if _, err := f.ReadAt(chunk, start); err != nil && err != io.EOF {
			return nil, 0, err
		}

		chunks = append(chunks, chunk)
		totalLen += len(chunk)
		pos = start

		// Assemble a temporary buffer to count lines. We only need the
		// count, so this is still a linear scan but avoids repeated large
		// copies in the hot loop.
		buf := joinChunksReverse(chunks, totalLen)
		parsed := parseBuffer(buf, pos > 0)
		if len(parsed) >= minLines || pos == 0 {
			return buf, pos, nil
		}
	}
}

// joinChunksReverse assembles chunks that were collected newest-first into a
// single contiguous buffer in file order (oldest-first).
func joinChunksReverse(chunks [][]byte, totalLen int) []byte {
	buf := make([]byte, 0, totalLen)
	for i := len(chunks) - 1; i >= 0; i-- {
		buf = append(buf, chunks[i]...)
	}
	return buf
}

// ---------------------------------------------------------------------------
// Poll-read (live updates)
// ---------------------------------------------------------------------------

// readAppendedLines reads new data appended after byte offset "from".
// It caps a single read to maxPollRead so a burst of log output doesn't
// spike memory; the caller will catch up on the next poll cycle.
//
// origInfo, if non-nil, is the os.FileInfo snapshot taken when the file was
// first loaded. If the current file has a different identity (device+inode)
// the file was replaced (log rotation) and truncated is returned as true.
//
// Returns:
//   - parsed lines (may include a trailing partial)
//   - new EOF offset to use for the next poll
//   - truncated: true if the file shrank or was replaced (rotation / truncation)
func readAppendedLines(path string, from int64, origInfo os.FileInfo) ([]logLine, int64, bool, error) {
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, from, true, nil // file removed → treat as rotation
		}
		return nil, from, false, err
	}

	// Detect file replacement (different inode / device).
	if origInfo != nil && !os.SameFile(origInfo, st) {
		return nil, st.Size(), true, nil
	}

	size := st.Size()
	if size < from {
		// File shrank → rotation or truncation.
		return nil, size, true, nil
	}
	if size == from {
		return nil, size, false, nil // nothing new
	}

	toRead := size - from
	if toRead > maxPollRead {
		toRead = maxPollRead
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, from, false, err
	}
	defer f.Close()

	data := make([]byte, toRead)
	n, err := f.ReadAt(data, from)
	if err != nil && err != io.EOF {
		return nil, from, false, err
	}
	data = data[:n]

	newOffset := from + int64(n)
	return parseBuffer(data, false), newOffset, false, nil
}

// ---------------------------------------------------------------------------
// Buffer parsing
// ---------------------------------------------------------------------------

// parseBuffer splits raw bytes into logLine values. If dropFirstPartial is
// true the bytes before the first \n are discarded (they belong to a line
// whose start we haven't read).
func parseBuffer(data []byte, dropFirstPartial bool) []logLine {
	if len(data) == 0 {
		return nil
	}

	start := 0
	if dropFirstPartial {
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			return nil // entire buffer is one partial line
		}
		start = idx + 1
	}
	data = data[start:]
	if len(data) == 0 {
		return nil
	}

	var out []logLine
	segStart := 0

	for i, b := range data {
		if b == '\n' {
			out = append(out, logLine{
				Text:     string(data[segStart:i]),
				ByteLen:  i - segStart + 1, // includes the \n
				Complete: true,
			})
			segStart = i + 1
		}
	}

	// Trailing data without a final \n → partial line.
	if segStart < len(data) {
		out = append(out, logLine{
			Text:     string(data[segStart:]),
			ByteLen:  len(data) - segStart,
			Complete: false,
		})
	}

	return out
}

// selectLastLines re-parses buf (handling dropFirstPartial) and returns the
// last n lines plus the number of bytes to skip from the front of buf to
// reach the first selected line.
func selectLastLines(buf []byte, dropFirstPartial bool, n int) ([]logLine, int) {
	discard := 0
	if dropFirstPartial {
		idx := bytes.IndexByte(buf, '\n')
		if idx < 0 {
			return nil, len(buf)
		}
		discard = idx + 1
	}

	parsed := parseBuffer(buf[discard:], false)
	if n > 0 && len(parsed) > n {
		drop := len(parsed) - n
		return parsed[drop:], discard + sumBytes(parsed[:drop])
	}
	return parsed, discard
}
