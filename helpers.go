package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

func iMin(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func iMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// sumBytes returns the total byte length of a slice of lines.
func sumBytes(lines []logLine) int {
	total := 0
	for _, ln := range lines {
		total += ln.ByteLen
	}
	return total
}

// cleanLine normalises a line for display: expands tabs, strips \r.
func cleanLine(s string) string {
	s = strings.ReplaceAll(s, "\t", "    ")
	s = strings.TrimSuffix(s, "\r")
	return s
}

// clip truncates a string to width runes, appending an ellipsis if needed.
func clip(s string, width int) string {
	if width <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	if width <= 1 {
		return string(r[:width])
	}
	return string(r[:width-1]) + "\u2026"
}

// fitLines pads or trims a slice of strings to exactly height lines, each
// clipped to width. Used to render fixed-size panes.
func fitLines(lines []string, width, height int) string {
	if height <= 0 {
		return ""
	}
	out := make([]string, 0, height)
	for i := 0; i < len(lines) && i < height; i++ {
		out = append(out, clip(lines[i], width))
	}
	for len(out) < height {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

// parseByteSize parses a human-readable byte size string into an int64.
// Supported formats:
//   - Raw integer bytes: "16777216"
//   - IEC suffixes: "16KiB", "16MiB", "1GiB" (powers of 1024)
//   - SI suffixes: "16KB", "16MB", "1GB" (powers of 1000)
//   - Decimal numbers with suffix: "1.5GiB"
//   - Optional whitespace between number and suffix: "16 MiB"
//
// Suffixes are case-insensitive. Zero, negative, and malformed inputs are rejected.
func parseByteSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty size string")
	}

	// Find the boundary between the numeric part and the suffix.
	// Walk from the start: digits, optional dot, more digits, then the rest is suffix.
	numEnd := 0
	for numEnd < len(s) && (s[numEnd] == '-' || s[numEnd] == '+' || s[numEnd] == '.' || (s[numEnd] >= '0' && s[numEnd] <= '9')) {
		numEnd++
	}

	numStr := s[:numEnd]
	suffix := strings.TrimSpace(s[numEnd:])

	if numStr == "" {
		return 0, fmt.Errorf("invalid size string: %q", s)
	}

	// Suffix multiplier map (lowercase keys).
	multipliers := map[string]float64{
		"kib": 1024,
		"mib": 1024 * 1024,
		"gib": 1024 * 1024 * 1024,
		"kb":  1000,
		"mb":  1000 * 1000,
		"gb":  1000 * 1000 * 1000,
	}

	if suffix == "" {
		// No suffix: must be an exact integer (no decimals allowed for raw bytes).
		for _, r := range numStr {
			if !unicode.IsDigit(r) && r != '-' && r != '+' {
				return 0, fmt.Errorf("raw byte count must be an integer: %q", s)
			}
		}
		n, err := strconv.ParseInt(numStr, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid size string: %q: %w", s, err)
		}
		if n <= 0 {
			return 0, fmt.Errorf("size must be positive: %q", s)
		}
		return n, nil
	}

	mul, ok := multipliers[strings.ToLower(suffix)]
	if !ok {
		return 0, fmt.Errorf("unknown size suffix %q in %q", suffix, s)
	}

	num, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid numeric part %q in %q: %w", numStr, s, err)
	}

	result := num * mul
	n := int64(math.Round(result))

	if n <= 0 {
		return 0, fmt.Errorf("size must be positive: %q", s)
	}

	return n, nil
}
