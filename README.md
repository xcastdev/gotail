# gotail

A terminal UI for browsing log files. Point it at a directory, pick a file, and watch it live — with on-demand scroll-back that loads older lines only when you need them.

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea).

## Features

- **CLI-driven** — pass a directory path as a positional arg or via `-p` flag; configure depth, line budget, and byte budget from the command line.
- **Auto-scan on startup** — the configured directory is scanned immediately on launch; no manual step required.
- **Recursive scan** — finds every `*.log` file under a directory (case-insensitive).
- **Depth-limited scan** — restrict recursion depth with `-d` / `--max-depth` (root = depth 0, unlimited by default).
- **Lazy loading** — file contents are not read until you select one.
- **Tail-first** — opens a file by reading only the last *N* lines (default 200).
- **Live updates** — polls for new data every second; auto-scrolls when following.
- **On-demand backfill** — scroll up past the loaded buffer and older lines are fetched automatically.
- **Dual memory budgets** — enforces both a line-count budget (default 4 000) and a byte-size budget (default 16 MiB) together; the stricter limit wins at runtime. Covers initial load, append (poll), and backfill paths.
- **Fullscreen mode** — press `z` in the log view to expand it to the full terminal, hiding the file list and inputs for maximum reading area. Press `Esc` or `z` to return.
- **Mouse wheel support** — scroll the file list (changes selection) or log viewer (scrolls content) with the mouse wheel. Wheel targets the pane in the cursor's column; scrolling up past the top of the viewer triggers backfill.
- **Rotation-aware** — detects truncation, deletion, and inode-change (rename-style log rotation) and reloads automatically.
- **Burst-safe** — a single poll read is capped at 512 KiB; large bursts catch up over successive cycles.

## Install

Requires **Go 1.23+**.

```bash
go build -o gotail .
```

## Usage

```bash
./gotail                                 # scan current directory
./gotail /path/to/dir                    # positional path
./gotail -p /path/to/dir                 # flag path (wins over positional)
./gotail -d 2 /path/to/dir              # depth-limited scan
./gotail -p /path -d 2 -l 4000 -b 16MiB # full flag set
```

The TUI opens in alt-screen mode. The directory is scanned automatically on startup.

### CLI flags

| Flag | Long | Default | Description |
|---|---|---|---|
| (positional) | | cwd | Directory to scan for `*.log` files |
| `-p` | `--path` | | Directory to scan (wins over positional arg) |
| `-d` | `--max-depth` | `-1` (unlimited) | Max directory depth (`-1` = unlimited, `0` = root only, `1` = one level of subdirs, etc.; other negative values are rejected) |
| `-l` | `--line-budget` | `4000` | Max lines held in memory |
| `-b` | `--byte-budget` | `16MiB` | Max bytes held in memory (supports IEC: KiB/MiB/GiB and SI: KB/MB/GB suffixes) |

**Path precedence:** if both `-p` and a positional argument are provided, the `-p` flag wins.

### Workflow

1. **Launch** — the configured directory is scanned automatically.
2. The left pane populates with every `*.log` found.
3. **Navigate** the file list with `j`/`k`, arrow keys, or mouse wheel.
4. **Press Enter** on a file to load its tail into the right pane.
5. **Watch** — new lines appear in real time while you stay at the bottom.
6. **Scroll up** (keyboard or mouse wheel) to read history; older lines load automatically when you reach the top of the buffer.
7. **Press `G`** or `End` to jump back to the bottom and re-enable follow mode.

### Keybindings

| Key | Context | Action |
|---|---|---|
| `Tab` / `Shift+Tab` | global | Cycle focus: dir input, tail input, file list, log view |
| `Esc` | list / view | Go back one pane |
| `Enter` | dir / tail input | Scan the directory |
| `Enter` | file list | Load the selected file |
| `j` / `Down` | file list | Next file |
| `k` / `Up` | file list | Previous file |
| `j` / `Down` | log view | Scroll down one line |
| `k` / `Up` | log view | Scroll up one line (backfills at top) |
| `f` / `Space` / `PgDn` | log view | Page down |
| `b` / `PgUp` | log view | Page up (backfills at top) |
| `g` / `Home` | log view | Jump to top (backfills if more data exists) |
| `G` / `End` | log view | Jump to bottom, enable follow |
| `F` | log view | Toggle follow mode on/off |
| `z` | log view | Toggle fullscreen (hides file list, header, inputs for maximum log area; `Esc` exits) |
| `q` | list / view | Quit |
| `Ctrl+C` | anywhere | Quit |
| Mouse wheel up | file list column | Previous file |
| Mouse wheel down | file list column | Next file |
| Mouse wheel up | log view column | Scroll up (backfills at top) |
| Mouse wheel down | log view column | Scroll down |

### Inputs

| Field | Purpose | Default |
|---|---|---|
| **dir** | Root directory to scan for `*.log` files | current working directory |
| **tail** | Number of lines to load initially when opening a file | `200` |

### Status bar

When a file is open the bottom status line shows:

```
watching app.log  |  200 lines  |  54%  |  byte 18200-24680 [FOLLOW]
```

- **lines** — how many lines are currently in memory
- **%** — scroll position within the loaded buffer
- **byte range** — the file offsets covered by the in-memory window
- **[FOLLOW]** — visible when auto-scroll is active

## Tunables

The line budget and byte budget are configurable via CLI flags (`--line-budget` / `--byte-budget`). Other constants live at the top of `model.go` and `fileops.go`:

| Constant / Flag | Default | Purpose |
|---|---|---|
| `--line-budget` | `4000` | Hard cap on in-memory lines (enforced on append, backfill, and initial load) |
| `--byte-budget` | `16 MiB` | Hard cap on in-memory bytes (enforced alongside line budget; stricter limit wins) |
| `--max-depth` | `-1` (unlimited) | Max directory recursion depth |
| `defaultTailLines` | `200` | Initial lines loaded when opening a file |
| `backfillBatch` | `200` | Lines fetched per scroll-up backfill request |
| `pollInterval` | `1s` | How often new data is checked |
| `readChunkSize` | `32 KiB` | Backward-read chunk size for tail/backfill |
| `maxPollRead` | `512 KiB` | Max bytes read in a single poll cycle |

## Architecture

```
main.go        Entry point
cli.go         CLI flag parsing, path precedence, byte-budget parsing
model.go       Bubble Tea model, messages, commands, Update, View, key handlers, rendering
viewer.go      viewer struct (scroll state, memory management), logLine type
fileops.go     File I/O: scan, tail-read, backfill-read, poll-read, buffer parsing
helpers.go     Utility functions (min/max, clipping, line fitting)
```

### How memory stays bounded

Both a **line budget** and a **byte budget** are enforced on every path. Whichever limit is hit first triggers trimming.

| Path | Strategy |
|---|---|
| **Initial load** | `loadTailCmd` caps *n* to `lineBudget`; total bytes checked against `byteBudget` |
| **Poll (append)** | `mergeAppended` trims oldest lines when following; allows 2x headroom when scrolled up, then force-trims. Both line and byte counts are evaluated. |
| **Backfill (prepend)** | `handleBackfill` trims newest (off-screen bottom) lines back to budget (line or byte, whichever is stricter) |
| **Burst reads** | `readAppendedLines` caps a single read to `maxPollRead` (512 KiB); the rest catches up on subsequent polls |

### How rotation is detected

Each poll compares the current file's identity against the snapshot taken at load time:

| Condition | Detection |
|---|---|
| File shrank | `size < lastOffset` |
| File deleted | `os.IsNotExist` |
| File replaced (new inode) | `!os.SameFile(origInfo, currentInfo)` |

On any of these the viewer reloads the tail of the new file automatically.

## Testing

```bash
go test ./...          # run all tests
go test -cover ./...   # with coverage (currently 93%+)
go test -v ./...       # verbose output
```

The test suite covers:

- **Unit tests** — buffer parsing, line selection, clipping, byte-size parsing, helpers
- **File I/O tests** — tail, backfill, poll, truncation, capped reads, inode-change detection, depth-limited scanning
- **Viewer tests** — scroll positioning, memory cap enforcement (line and byte budgets), partial-line merging, trim functions
- **Model tests** — every key handler, every message handler, error paths, focus cycling, mouse wheel targeting
- **Fullscreen tests** — toggle, escape/tab exit, rendering, viewport sizing, mouse targeting, status bar tags
- **Startup tests** — auto-scan dispatch on Init, max-depth propagation, path-input rescan with depth
- **Integration tests** — full workflow: scan, select, load, poll, backfill, truncation, esc/tab navigation; poll overlap guard; quit-not-swallowed in inputs
- **Contiguity tests** — repeated backfill reconstructs the full file with zero gaps or duplicates

## License

MIT
