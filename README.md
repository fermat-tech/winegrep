# winegrep

A Unix-like `egrep` command for Windows, written in Go.

Search files using extended regular expressions with line numbers, context lines, recursive directory search, color-highlighted matches, and multi-pattern support — all the `egrep` behaviour you already know, working natively on Windows.

Rename the binary to anything you like (`eg`, `search`, etc.) — all usage and error messages derive from the executable name automatically.

Lines of any length are supported — no `token too long` failures on minified JSON/JS or other long single-line files (fixed in v1.0.1).

Supports the full set of GNU `egrep`/`grep` options, including all their long-option aliases (`--silent`, `--ignore-case`, etc.) — see [Options](#options) below for the handful of flags that are accepted for compatibility but are no-ops on Windows, and for the two matching-mode caveats (`-G`/`-P`).

## Installation

### go install (recommended)

Requires [Go](https://golang.org) 1.21+.

```powershell
go install github.com/fermat-tech/winegrep@latest
```

The binary lands in `%USERPROFILE%\go\bin`, which should already be on your `PATH`.

### Build from source

```powershell
git clone https://github.com/fermat-tech/winegrep.git
cd winegrep
go build -o winegrep.exe .
```

### Download

Grab the latest binary from [Releases](https://github.com/fermat-tech/winegrep/releases).

## Usage

```
winegrep [OPTIONS] PATTERN [FILE...]
winegrep [OPTIONS] -e PATTERN [-e PATTERN...] [FILE...]
winegrep [OPTIONS] -f PATTERNFILE [FILE...]
```

Reads from stdin if no FILE is given. Glob patterns are expanded automatically (Windows shells don't expand them).

## Options

Every flag below also has its GNU long-option form (shown in the second column) unless noted otherwise.

### Pattern syntax

| Flag | Long form | Description |
|------|-----------|-------------|
| `-E` | `--extended-regexp` | Extended regex (default; always on) |
| `-G` | `--basic-regexp` | POSIX basic regex (BRE) syntax — translated to the extended engine under the hood |
| `-P` | `--perl-regexp` | Accepted; uses the same RE2 engine as the default mode, **not** true PCRE — no backreferences or lookaround |
| `-F` | `--fixed-strings` | Match patterns as literal strings, not regex |

### Matching

| Flag | Long form | Description |
|------|-----------|-------------|
| `-i` | `--ignore-case` | Ignore case |
| `-y` | — | Obsolete alias for `-i` |
| `-v` | `--invert-match` | Invert match — print non-matching lines |
| `-w` | `--word-regexp` | Match whole words only |
| `-x` | `--line-regexp` | Match whole lines only |
| `-e PATTERN` | `--regexp=PATTERN` | Explicit pattern (may be given multiple times) |
| `-f FILE` | `--file=FILE` | Read patterns from FILE, one per line |

### Output

| Flag | Long form | Description |
|------|-----------|-------------|
| `-n` | `--line-number` | Prefix each line with its line number |
| `-c` | `--count` | Print only a count of matching lines per file |
| `-l` | `--files-with-matches` | Print only names of files with matches |
| `-L` | `--files-without-match` | Print only names of files without matches |
| `-o` | `--only-matching` | Print only the matched part of each line |
| `-H` | `--with-filename` | Always print filename header |
| `-h` | `--no-filename` | Never print filename header |
| `-b` | `--byte-offset` | Print the byte offset of each match (0-based) |
| `-T` | `--initial-tab` | Insert a tab before line content for column alignment |
| `-m N` | `--max-count=N` | Stop after N matching lines |
| `-q` | `--quiet`, `--silent` | Quiet — no output, use exit code only |
| `-s` | `--no-messages` | Suppress error messages (e.g. missing files) |
| `-z` | `--null-data` | Input and output records are NUL-separated instead of newline-separated |
| `-Z` | `--null` | Print a NUL byte after filenames in `-l`/`-L`/`-c` output (pairs with `xargs -0`) |
| — | `--label=LABEL` | Name to use for stdin input instead of `(standard input)` |
| — | `--group-separator=SEP` | Context group separator (default `--`) |
| — | `--no-group-separator` | Don't print a context group separator |

### Context

| Flag | Long form | Description |
|------|-----------|-------------|
| `-A N` | `--after-context=N` | Print N lines after each match |
| `-B N` | `--before-context=N` | Print N lines before each match |
| `-C [N]` | `--context[=N]` | Print N lines before and after each match (N defaults to 2 with the long form) |

### Traversal

| Flag | Long form | Description |
|------|-----------|-------------|
| `-r`, `-R` | `--recursive`, `--dereference-recursive` | Recursively search directories |
| `-d ACTION` | `--directories=ACTION` | When a named path is a directory and `-r` isn't given: `read` (default — attempt to read it, like real `egrep`), `skip`, or `recurse` |
| `-D ACTION` | `--devices=ACTION` | Accepted for compatibility; no-op — Windows has no POSIX device files |
| — | `--include=GLOB` | With `-r`, only search files matching GLOB (repeatable) |
| — | `--exclude=GLOB` | With `-r`, skip files matching GLOB (repeatable) |
| — | `--exclude-dir=DIR` | With `-r`, skip directories matching DIR (repeatable) |
| — | `--exclude-from=FILE` | Read `--exclude` globs from FILE, one per line |

Without `-d`/`--directories`, naming a directory directly (not via `-r`) prints a friendly `"X" is a directory (use -r to recurse)` message instead of an OS-level read error — that's a deliberate, Windows-friendlier default over GNU's literal `read` behavior; pass `-d read` explicitly if you want the literal behavior.

### Binary files

| Flag | Long form | Description |
|------|-----------|-------------|
| `-a` | `--text` | Treat binary files as text |
| `-I` | — | Skip binary files entirely (shorthand for `--binary-files=without-match`) |
| — | `--binary-files=TYPE` | `binary` (default — print a "Binary file X matches" summary instead of raw content), `text`, or `without-match` |

Binary detection is the standard NUL-byte heuristic (checked in the first 8000 bytes), same as `grep`/`git`. Skipped entirely under `-z`, since NUL is the intentional record separator there.

### Color

| Method | Description |
|--------|-------------|
| `--color`, `--colour[=always\|never\|auto]` | Force color output on, or set the mode explicitly |
| `--no-color`, `--no-colour` | Force color output off |
| `WINEGREP_COLOR=always\|never\|auto` | Persistent color preference |
| `NO_COLOR=1` | Disable color ([no-color.org](https://no-color.org)) |
| Auto (default) | On when stdout is a terminal, off when piped |

Color works on all Windows terminals including the old Command Prompt (cmd.exe).

### Other

| Flag | Long form | Description |
|------|-----------|-------------|
| `-u` | — | Accepted for compatibility; no-op (byte offsets are already raw byte counts) |
| — | `--line-buffered` | Accepted for compatibility; no-op (output is already unbuffered per line) |
| `-V` | `--version` | Print version and exit |
| `--help` | | Show usage |

## Exit codes

| Code | Meaning |
|------|---------|
| `0` | At least one match found |
| `1` | No matches found |
| `2` | Error (bad pattern, missing file, etc.) |

## Examples

```powershell
# Basic search
winegrep "error|warning" app.log

# Case-insensitive with line numbers
winegrep -in "TODO" *.go

# Show 2 lines of context around each match
winegrep -C2 "panic" *.go

# Count matches per file
winegrep -c "func" *.go

# List files containing matches
winegrep -rl "deprecated" src/

# Multiple patterns
winegrep -e "^import" -e "^package" main.go

# Whole-word match
winegrep -w "err" main.go

# Only print the matched text
winegrep -o "v[0-9]+\.[0-9]+\.[0-9]+" CHANGELOG.md

# Search stdin
git log --oneline | winegrep "fix|bug"

# Quiet mode — use exit code in scripts
winegrep -q "FAIL" results.txt && echo "failures found"

# Recursive search restricted to *.go files, skipping vendor/
winegrep -r --include="*.go" --exclude-dir=vendor "TODO" .

# Fixed-string search (no regex interpretation)
winegrep -F "v1.2.3" CHANGELOG.md

# Match offset and line number together
winegrep -nb "panic" *.go
```

## License

MIT
