package main

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mattn/go-colorable"
	"github.com/mattn/go-isatty"
)

// ---- program name ----

var progName string

func init() {
	progName = strings.TrimSuffix(filepath.Base(os.Args[0]), filepath.Ext(os.Args[0]))
}

// ---- stdout / stderr writers ----

var stdout io.Writer = colorable.NewColorableStdout()
var stderr io.Writer = colorable.NewColorableStderr()

// ---- color ----

var useColor bool

const (
	colorReset   = "\033[0m"
	colorMatch   = "\033[1;31m" // bold red — matched text
	colorFile    = "\033[1;35m" // bold magenta — filename
	colorLineNum = "\033[1;32m" // bold green — line number
	colorSep     = "\033[36m"   // cyan — context separator
)

func resolveColor(flagColor, flagNoColor bool) {
	if flagNoColor {
		useColor = false
		return
	}
	if flagColor {
		useColor = true
		return
	}
	if _, set := os.LookupEnv("NO_COLOR"); set {
		useColor = false
		return
	}
	switch strings.ToLower(os.Getenv("WINEGREP_COLOR")) {
	case "always", "yes", "1", "true":
		useColor = true
		return
	case "never", "no", "0", "false":
		useColor = false
		return
	}
	useColor = isatty.IsTerminal(os.Stdout.Fd()) || isatty.IsCygwinTerminal(os.Stdout.Fd())
}

func col(code, s string) string {
	if !useColor {
		return s
	}
	return code + s + colorReset
}

// ---- options ----

type options struct {
	patterns    []string // -e / positional
	patternFile string   // -f
	ignoreCase  bool     // -i
	invert      bool     // -v
	lineNum     bool     // -n
	countOnly   bool     // -c
	filesMatch  bool     // -l
	filesNoMatch bool    // -L
	onlyMatch   bool     // -o
	wholeWord   bool     // -w
	wholeLine   bool     // -x
	forceFile   bool     // -H
	noFileName  bool     // -h
	recursive   bool     // -r / -R
	quiet       bool     // -q
	maxCount    int      // -m N  (0 = unlimited)
	afterCtx    int      // -A N
	beforeCtx   int      // -B N
	flagColor   bool
	flagNoColor bool
}

// ---- fatal / warn ----

func fatal(code int, format string, args ...any) {
	fmt.Fprintf(stderr, progName+": "+format+"\n", args...)
	os.Exit(code)
}

func warn(format string, args ...any) {
	fmt.Fprintf(stderr, progName+": "+format+"\n", args...)
}

// ---- flag parsing ----

func parseFlags(args []string) (*options, []string) {
	opts := &options{maxCount: 0}
	var rest []string

	intArg := func(flag string, i *int, all []string) int {
		*i++
		if *i >= len(all) {
			fatal(2, "-%s requires a numeric argument", flag)
		}
		n, err := strconv.Atoi(all[*i])
		if err != nil || n < 0 {
			fatal(2, "-%s: invalid number %q", flag, all[*i])
		}
		return n
	}

	i := 0
	for i < len(args) {
		arg := args[i]

		if arg == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}

		// Long flags
		switch arg {
		case "--color":
			opts.flagColor = true
			i++
			continue
		case "--no-color":
			opts.flagNoColor = true
			i++
			continue
		case "--help", "-h":
			if arg == "--help" {
				usage()
			}
		}

		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			// Handle flags that take an argument: -e, -f, -m, -A, -B, -C
			// They may be written as -ePATTERN or -e PATTERN
			runes := []rune(arg[1:])
			j := 0
			for j < len(runes) {
				ch := runes[j]
				switch ch {
				case 'e':
					j++
					if j < len(runes) {
						opts.patterns = append(opts.patterns, string(runes[j:]))
						j = len(runes)
					} else {
						opts.patterns = append(opts.patterns, intArgStr("e", &i, args))
					}
				case 'f':
					j++
					if j < len(runes) {
						opts.patternFile = string(runes[j:])
						j = len(runes)
					} else {
						i++
						if i >= len(args) {
							fatal(2, "-f requires a filename argument")
						}
						opts.patternFile = args[i]
					}
				case 'm':
					j++
					if j < len(runes) {
						n, err := strconv.Atoi(string(runes[j:]))
						if err != nil || n < 0 {
							fatal(2, "-m: invalid number")
						}
						opts.maxCount = n
						j = len(runes)
					} else {
						opts.maxCount = intArg("m", &i, args)
					}
				case 'A':
					j++
					if j < len(runes) {
						n, err := strconv.Atoi(string(runes[j:]))
						if err != nil || n < 0 {
							fatal(2, "-A: invalid number")
						}
						opts.afterCtx = n
						j = len(runes)
					} else {
						opts.afterCtx = intArg("A", &i, args)
					}
				case 'B':
					j++
					if j < len(runes) {
						n, err := strconv.Atoi(string(runes[j:]))
						if err != nil || n < 0 {
							fatal(2, "-B: invalid number")
						}
						opts.beforeCtx = n
						j = len(runes)
					} else {
						opts.beforeCtx = intArg("B", &i, args)
					}
				case 'C':
					j++
					var n int
					if j < len(runes) {
						var err error
						n, err = strconv.Atoi(string(runes[j:]))
						if err != nil || n < 0 {
							fatal(2, "-C: invalid number")
						}
						j = len(runes)
					} else {
						n = intArg("C", &i, args)
					}
					opts.afterCtx = n
					opts.beforeCtx = n
				case 'i':
					opts.ignoreCase = true
					j++
				case 'v':
					opts.invert = true
					j++
				case 'n':
					opts.lineNum = true
					j++
				case 'c':
					opts.countOnly = true
					j++
				case 'l':
					opts.filesMatch = true
					j++
				case 'L':
					opts.filesNoMatch = true
					j++
				case 'o':
					opts.onlyMatch = true
					j++
				case 'w':
					opts.wholeWord = true
					j++
				case 'x':
					opts.wholeLine = true
					j++
				case 'H':
					opts.forceFile = true
					j++
				case 'h':
					opts.noFileName = true
					j++
				case 'r', 'R':
					opts.recursive = true
					j++
				case 'q':
					opts.quiet = true
					j++
				default:
					fatal(2, "unknown option -%c", ch)
				}
			}
			i++
			continue
		}
		rest = append(rest, arg)
		i++
	}
	return opts, rest
}

// intArgStr reads the next argument as a string (for -e)
func intArgStr(flag string, i *int, args []string) string {
	*i++
	if *i >= len(args) {
		fatal(2, "-%s requires an argument", flag)
	}
	return args[*i]
}

// ---- glob expansion ----

func expandGlobs(paths []string) []string {
	var out []string
	for _, p := range paths {
		if !strings.ContainsAny(p, "*?[") {
			out = append(out, p)
			continue
		}
		matches, err := filepath.Glob(p)
		if err != nil || len(matches) == 0 {
			out = append(out, p)
			continue
		}
		out = append(out, matches...)
	}
	return out
}

// ---- build regex ----

func buildRegex(opts *options) *regexp.Regexp {
	if len(opts.patterns) == 0 {
		fatal(2, "no pattern given")
	}

	// Join multiple patterns with |
	parts := make([]string, len(opts.patterns))
	for i, p := range opts.patterns {
		parts[i] = "(?:" + p + ")"
	}
	combined := strings.Join(parts, "|")

	if opts.wholeWord {
		combined = `\b(?:` + combined + `)\b`
	}
	if opts.wholeLine {
		combined = `^(?:` + combined + `)$`
	}

	prefix := "(?m)"
	if opts.ignoreCase {
		prefix = "(?mi)"
	}

	re, err := regexp.Compile(prefix + combined)
	if err != nil {
		fatal(2, "invalid regular expression: %v", err)
	}
	return re
}

// ---- line reading (no length limit, unlike bufio.Scanner) ----

// readLines reads r line-by-line with no maximum line length, unlike
// bufio.Scanner which errors with "token too long" past its buffer size.
// Trailing \n and, if present, a preceding \r are stripped (matching
// bufio.ScanLines behavior).
func readLines(r io.Reader) ([]string, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	var lines []string
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			if strings.HasSuffix(line, "\n") {
				line = line[:len(line)-1]
				if strings.HasSuffix(line, "\r") {
					line = line[:len(line)-1]
				}
			}
			lines = append(lines, line)
		}
		if err != nil {
			if err == io.EOF {
				return lines, nil
			}
			return lines, err
		}
	}
}

// ---- load patterns from file ----

func loadPatternFile(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		fatal(2, "cannot open pattern file %q: %v", path, err)
	}
	defer f.Close()
	lines, err := readLines(f)
	if err != nil {
		fatal(2, "cannot read pattern file %q: %v", path, err)
	}
	var patterns []string
	for _, line := range lines {
		if line != "" {
			patterns = append(patterns, line)
		}
	}
	return patterns
}

// ---- context ring buffer ----

type ringBuf struct {
	lines []string
	size  int
	start int
	count int
}

func newRing(size int) *ringBuf {
	if size <= 0 {
		return &ringBuf{}
	}
	return &ringBuf{lines: make([]string, size), size: size}
}

func (r *ringBuf) push(s string) {
	if r.size == 0 {
		return
	}
	r.lines[(r.start+r.count)%r.size] = s
	if r.count < r.size {
		r.count++
	} else {
		r.start = (r.start + 1) % r.size
	}
}

func (r *ringBuf) drain() []string {
	out := make([]string, r.count)
	for i := 0; i < r.count; i++ {
		out[i] = r.lines[(r.start+i)%r.size]
	}
	r.count = 0
	r.start = 0
	return out
}

// ---- match result ----

// grepResult is returned per-file from grepReader.
type grepResult struct {
	matched bool // at least one match
	count   int  // total matching lines
}

// ---- types ----

type lineRange struct{ start, end int } // inclusive

// ---- core grep ----

func grepReader(r io.Reader, filename string, re *regexp.Regexp, opts *options, multiFile bool) grepResult {
	showFile := (multiFile || opts.forceFile) && !opts.noFileName

	var (
		lineNum int
		before  = newRing(opts.beforeCtx)
		printed = map[int]bool{} // line numbers already printed (context dedup)
	)
	_ = before

	printLine := func(lnum int, line, sep string) {
		if printed[lnum] {
			return
		}
		printed[lnum] = true

		var sb strings.Builder
		if showFile {
			sb.WriteString(col(colorFile, filename))
			sb.WriteString(col(colorSep, sep))
		}
		if opts.lineNum {
			sb.WriteString(col(colorLineNum, strconv.Itoa(lnum)))
			sb.WriteString(col(colorSep, sep))
		}
		sb.WriteString(line)
		fmt.Fprintln(stdout, sb.String())
	}

	// beforeLines stores (lineNum, text) pairs
	type numberedLine struct {
		n    int
		text string
	}

	var lines []numberedLine

	// Read all lines into memory for context-aware two-pass processing
	rawLines, err := readLines(r)
	if err != nil {
		warn("%s: %v", filename, err)
	}
	for _, text := range rawLines {
		lineNum++
		lines = append(lines, numberedLine{lineNum, text})
	}

	// Simple two-pass: collect match line numbers, then print with context
	type matchedLine struct {
		n    int
		text string
		locs [][]int // re match locations within text
	}
	var matches []matchedLine

	for _, l := range lines {
		locs := re.FindAllStringIndex(l.text, -1)
		matched := len(locs) > 0
		if opts.invert {
			matched = !matched
			locs = nil
		}
		if matched {
			matches = append(matches, matchedLine{l.n, l.text, locs})
		}
	}

	result := grepResult{matched: len(matches) > 0, count: len(matches)}

	if opts.quiet {
		return result
	}

	if opts.countOnly {
		c := len(matches)
		if opts.maxCount > 0 && c > opts.maxCount {
			c = opts.maxCount
		}
		if showFile {
			fmt.Fprintf(stdout, "%s:%d\n", col(colorFile, filename), c)
		} else {
			fmt.Fprintf(stdout, "%d\n", c)
		}
		return result
	}

	if opts.filesMatch {
		if len(matches) > 0 {
			fmt.Fprintln(stdout, col(colorFile, filename))
		}
		return result
	}

	if opts.filesNoMatch {
		if len(matches) == 0 {
			fmt.Fprintln(stdout, col(colorFile, filename))
		}
		return result
	}

	// Build a set of line numbers to print (matches + context)
	var ranges []lineRange
	for _, m := range matches {
		s := m.n - opts.beforeCtx
		if s < 1 {
			s = 1
		}
		e := m.n + opts.afterCtx
		if e > len(lines) {
			e = len(lines)
		}
		ranges = append(ranges, lineRange{s, e})
	}
	// Merge overlapping ranges
	merged := mergeRanges(ranges)

	// Index matches by line number
	matchIndex := map[int]matchedLine{}
	for _, m := range matches {
		matchIndex[m.n] = m
	}

	printedCount := 0
	prevEnd := -1

	hasCtx := opts.beforeCtx > 0 || opts.afterCtx > 0

	for _, rng := range merged {
		if prevEnd >= 0 && hasCtx {
			fmt.Fprintln(stdout, col(colorSep, "--"))
		}
		for n := rng.start; n <= rng.end; n++ {
			line := lines[n-1].text
			m, isMatch := matchIndex[n]
			sep := ":"
			if !isMatch {
				sep = "-"
			}
			if isMatch && opts.onlyMatch {
				for _, loc := range m.locs {
					part := line[loc[0]:loc[1]]
					printLine(n, col(colorMatch, part), sep)
				}
			} else if isMatch {
				highlighted := highlightMatches(line, m.locs)
				printLine(n, highlighted, sep)
				printedCount++
				if opts.maxCount > 0 && printedCount >= opts.maxCount {
					return result
				}
			} else {
				printLine(n, line, sep)
			}
		}
		prevEnd = rng.end
	}

	return result
}

// highlightMatches wraps matched regions in color.
func highlightMatches(line string, locs [][]int) string {
	if !useColor || len(locs) == 0 {
		return line
	}
	var b strings.Builder
	pos := 0
	for _, loc := range locs {
		b.WriteString(line[pos:loc[0]])
		b.WriteString(colorMatch)
		b.WriteString(line[loc[0]:loc[1]])
		b.WriteString(colorReset)
		pos = loc[1]
	}
	b.WriteString(line[pos:])
	return b.String()
}

func mergeRanges(ranges []lineRange) []lineRange {
	if len(ranges) == 0 {
		return nil
	}
	merged := []lineRange{ranges[0]}
	for _, r := range ranges[1:] {
		last := &merged[len(merged)-1]
		if r.start <= last.end+1 {
			if r.end > last.end {
				last.end = r.end
			}
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

// ---- file / directory walking ----

func grepPath(path string, re *regexp.Regexp, opts *options, multiFile bool) (matched bool) {
	info, err := os.Stat(path)
	if err != nil {
		warn("cannot access %q: %v", path, err)
		return false
	}

	if info.IsDir() {
		if !opts.recursive {
			warn("%q is a directory (use -r to recurse)", path)
			return false
		}
		return grepDir(path, re, opts)
	}

	f, err := os.Open(path)
	if err != nil {
		warn("cannot open %q: %v", path, err)
		return false
	}
	defer f.Close()

	res := grepReader(f, path, re, opts, multiFile)
	return res.matched
}

func grepDir(dir string, re *regexp.Regexp, opts *options) bool {
	matched := false
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			warn("%s: %v", path, err)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if grepPath(path, re, opts, true) {
			matched = true
		}
		return nil
	})
	if err != nil {
		warn("%v", err)
	}
	return matched
}

// ---- usage ----

func usage() {
	fmt.Fprintf(stderr, `Usage: %s [OPTIONS] PATTERN [FILE...]
       %s [OPTIONS] -e PATTERN [-e PATTERN...] [FILE...]
       %s [OPTIONS] -f PATTERNFILE [FILE...]

Search for PATTERN in each FILE (extended regular expressions).
Reads from stdin if no FILE is given.

Matching:
  -i              Ignore case
  -v              Invert match (print non-matching lines)
  -w              Match whole words only
  -x              Match whole lines only
  -e PATTERN      Use PATTERN (may be specified multiple times)
  -f FILE         Read patterns from FILE (one per line)

Output:
  -n              Prefix each line with its line number
  -c              Print only a count of matching lines per file
  -l              Print only names of files with matches
  -L              Print only names of files without matches
  -o              Print only the matched part of each line
  -H              Always print filename header
  -h              Never print filename header
  -m N            Stop after N matching lines
  -q              Quiet — no output, exit code only

Context:
  -A N            Print N lines after each match
  -B N            Print N lines before each match
  -C N            Print N lines before and after each match

Traversal:
  -r, -R          Recursively search directories

Color:
  --color         Force color output on
  --no-color      Force color output off
  WINEGREP_COLOR  Set to always, never, or auto
  NO_COLOR        Any value disables color (https://no-color.org)

Exit codes:
  0  At least one match found
  1  No matches found
  2  Error

Examples:
  %s "foo|bar" *.txt
  %s -i -n "error" app.log
  %s -r -l "TODO" src/
  %s -A2 -B2 "panic" *.go
  %s -e "foo" -e "bar" file.txt
`, progName, progName, progName, progName, progName, progName, progName, progName)
	os.Exit(2)
}

// ---- main ----

func main() {
	opts, rest := parseFlags(os.Args[1:])
	resolveColor(opts.flagColor, opts.flagNoColor)

	// Load patterns from file
	if opts.patternFile != "" {
		opts.patterns = append(opts.patterns, loadPatternFile(opts.patternFile)...)
	}

	// First non-flag arg is the pattern if none given via -e/-f
	if len(opts.patterns) == 0 {
		if len(rest) == 0 {
			usage()
		}
		opts.patterns = append(opts.patterns, rest[0])
		rest = rest[1:]
	}

	re := buildRegex(opts)

	// Expand globs (Windows shells don't)
	files := expandGlobs(rest)

	multiFile := len(files) > 1 || opts.recursive

	matched := false

	if len(files) == 0 {
		// Read from stdin
		res := grepReader(os.Stdin, "(standard input)", re, opts, false)
		matched = res.matched
	} else {
		for _, f := range files {
			if grepPath(f, re, opts, multiFile) {
				matched = true
			}
		}
	}

	if matched {
		os.Exit(0)
	}
	os.Exit(1)
}
