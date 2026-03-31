package main

import (
	"flag"
	"fmt"
	"os"
)

type startupConfig struct {
	rootDir    string
	maxDepth   int // -1 = unlimited
	lineBudget int
	byteBudget int64
}

// parseArgs parses CLI arguments into a startupConfig.
// It uses a custom FlagSet so it operates on the provided args slice
// rather than os.Args.
func parseArgs(args []string) (startupConfig, error) {
	fs := flag.NewFlagSet("gotail", flag.ContinueOnError)

	// Silence default usage/error output; we return errors ourselves.
	fs.SetOutput(os.Stderr)

	var pathFlag string
	var depthFlag int
	var lineFlag int
	var byteFlag string

	fs.StringVar(&pathFlag, "path", "", "root directory to scan")
	fs.StringVar(&pathFlag, "p", "", "root directory to scan (shorthand)")
	fs.IntVar(&depthFlag, "max-depth", -1, "maximum directory depth (-1 = unlimited)")
	fs.IntVar(&depthFlag, "d", -1, "maximum directory depth (shorthand)")
	fs.IntVar(&lineFlag, "line-budget", 4000, "maximum lines kept in memory")
	fs.IntVar(&lineFlag, "l", 4000, "maximum lines kept in memory (shorthand)")
	fs.StringVar(&byteFlag, "byte-budget", "16MiB", "maximum bytes kept in memory")
	fs.StringVar(&byteFlag, "b", "16MiB", "maximum bytes kept in memory (shorthand)")

	if err := fs.Parse(args); err != nil {
		return startupConfig{}, err
	}

	// --- Resolve root directory ---
	rootDir := pathFlag
	if rootDir == "" {
		// Use first positional arg if present.
		if fs.NArg() > 0 {
			rootDir = fs.Arg(0)
		} else {
			// Fall back to current working directory.
			cwd, err := os.Getwd()
			if err != nil {
				return startupConfig{}, fmt.Errorf("cannot determine working directory: %w", err)
			}
			rootDir = cwd
		}
	}

	// --- Parse byte budget ---
	byteBudget, err := parseByteSize(byteFlag)
	if err != nil {
		return startupConfig{}, fmt.Errorf("invalid byte budget %q: %w", byteFlag, err)
	}

	// --- Validate ---
	if lineFlag <= 0 {
		return startupConfig{}, fmt.Errorf("line budget must be > 0, got %d", lineFlag)
	}
	if depthFlag < -1 {
		return startupConfig{}, fmt.Errorf("max depth must be -1 (unlimited) or >= 0, got %d", depthFlag)
	}

	fi, err := os.Stat(rootDir)
	if err != nil {
		return startupConfig{}, fmt.Errorf("path %q: %w", rootDir, err)
	}
	if !fi.IsDir() {
		return startupConfig{}, fmt.Errorf("path %q is not a directory", rootDir)
	}

	return startupConfig{
		rootDir:    rootDir,
		maxDepth:   depthFlag,
		lineBudget: lineFlag,
		byteBudget: byteBudget,
	}, nil
}
