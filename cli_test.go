package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseArgs(t *testing.T) {
	// Need a real temp dir for path validation.
	dir := t.TempDir()

	// We also need to know cwd for the "no args" case.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("cannot get cwd: %v", err)
	}

	tests := []struct {
		name      string
		args      []string
		wantRoot  string // "" means check it matches cwd
		wantDepth int
		wantLines int
		wantBytes int64
		wantErr   bool
	}{
		// Defaults (no args) → cwd
		{"no_args", nil, "", -1, 4000, 16 * 1024 * 1024, false},
		// Positional path
		{"positional_path", []string{dir}, dir, -1, 4000, 16 * 1024 * 1024, false},
		// Flag path
		{"flag_path", []string{"-p", dir}, dir, -1, 4000, 16 * 1024 * 1024, false},
		// Flag wins over positional
		{"flag_wins", []string{"-p", dir, "/some/other"}, dir, -1, 4000, 16 * 1024 * 1024, false},
		// Depth flag
		{"depth", []string{"-d", "2", dir}, dir, 2, 4000, 16 * 1024 * 1024, false},
		// Long depth flag
		{"depth_long", []string{"--max-depth", "3", dir}, dir, 3, 4000, 16 * 1024 * 1024, false},
		// Explicit unlimited depth (short flag)
		{"depth_unlimited_short", []string{"-d", "-1", dir}, dir, -1, 4000, 16 * 1024 * 1024, false},
		// Explicit unlimited depth (long flag)
		{"depth_unlimited_long", []string{"--max-depth", "-1", dir}, dir, -1, 4000, 16 * 1024 * 1024, false},
		// Invalid negative depth (short flag)
		{"bad_depth_short", []string{"-d", "-2", dir}, "", 0, 0, 0, true},
		// Invalid negative depth (long flag)
		{"bad_depth_long", []string{"--max-depth", "-99", dir}, "", 0, 0, 0, true},
		// Line budget
		{"line_budget", []string{"-l", "8000", dir}, dir, -1, 8000, 16 * 1024 * 1024, false},
		// Long line budget
		{"line_budget_long", []string{"--line-budget", "5000", dir}, dir, -1, 5000, 16 * 1024 * 1024, false},
		// Byte budget
		{"byte_budget", []string{"-b", "32MiB", dir}, dir, -1, 4000, 32 * 1024 * 1024, false},
		// Long byte budget
		{"byte_budget_long", []string{"--byte-budget", "8MiB", dir}, dir, -1, 4000, 8 * 1024 * 1024, false},
		// All flags
		{"all_flags", []string{"-p", dir, "-d", "1", "-l", "2000", "-b", "8MiB"}, dir, 1, 2000, 8 * 1024 * 1024, false},
		// All long flags
		{"all_flags_long", []string{"--path", dir, "--max-depth", "5", "--line-budget", "3000", "--byte-budget", "4MiB"}, dir, 5, 3000, 4 * 1024 * 1024, false},
		// Invalid line budget
		{"bad_line_budget", []string{"-l", "0"}, "", 0, 0, 0, true},
		// Negative line budget
		{"negative_line_budget", []string{"-l", "-5"}, "", 0, 0, 0, true},
		// Invalid byte budget
		{"bad_byte_budget", []string{"-b", "garbage"}, "", 0, 0, 0, true},
		// Non-existent path
		{"bad_path", []string{"/no/such/path/ever"}, "", 0, 0, 0, true},
		// Path is a file, not a directory
		{"path_is_file", nil, "", 0, 0, 0, true}, // placeholder, set up below
	}

	// Set up the "path_is_file" test case: create a temp file and use it as the path arg.
	tmpFile := filepath.Join(dir, "notadir.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o644); err != nil {
		t.Fatalf("cannot create temp file: %v", err)
	}
	for i, tc := range tests {
		if tc.name == "path_is_file" {
			tests[i].args = []string{tmpFile}
			break
		}
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := parseArgs(tc.args)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got cfg=%+v", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			// Determine expected root.
			wantRoot := tc.wantRoot
			if wantRoot == "" {
				wantRoot = cwd
			}

			if cfg.rootDir != wantRoot {
				t.Errorf("rootDir = %q, want %q", cfg.rootDir, wantRoot)
			}
			if cfg.maxDepth != tc.wantDepth {
				t.Errorf("maxDepth = %d, want %d", cfg.maxDepth, tc.wantDepth)
			}
			if cfg.lineBudget != tc.wantLines {
				t.Errorf("lineBudget = %d, want %d", cfg.lineBudget, tc.wantLines)
			}
			if cfg.byteBudget != tc.wantBytes {
				t.Errorf("byteBudget = %d, want %d", cfg.byteBudget, tc.wantBytes)
			}
		})
	}
}
