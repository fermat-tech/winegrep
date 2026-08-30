package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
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

// version is set to the released tag (e.g. "v1.0.1"). Bump it with each release.
const version = "v1.1.1"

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
	dereference bool     // -R / --dereference-recursive: follow symlinked dirs while recursing
	quiet       bool     // -q
	maxCount    int      // -m N  (0 = unlimited)
	afterCtx    int      // -A N
	beforeCtx   int      // -B N
	flagColor   bool
	flagNoColor bool

	noMessages  bool   // -s / --no-messages
	fixedStrings bool  // -F / --fixed-strings
	basicRegexp bool   // -G / --basic-regexp (POSIX BRE)
	byteOffset  bool   // -b / --byte-offset
	initialTab  bool   // -T / --initial-tab
	nullData    bool   // -z / --null-data (NUL-separated input/output records)
	nullAfterName bool // -Z / --null (NUL after filename in -l/-L/-c output)
	binaryFiles string // --binary-files=TYPE: "binary" (default), "text" (-a), "without-match" (-I)
	label       string // --label=LABEL (name used for stdin)
	directoriesAct string // -d / --directories=ACTION: "read" (default), "skip", "recurse"
	includeGlobs []string // --include=GLOB (repeatable)
	excludeGlobs []string // --exclude=GLOB / --exclude-from=FILE (repeatable)
	excludeDirs  []string // --exclude-dir=DIR (repeatable)
	groupSep    string // --group-separator=SEP (default "--")
	noGroupSep  bool   // --no-group-separator
	showVersion bool   // -V / --version

	directoriesActSet bool // true once -d/--directories is explicitly given
}

// ---- fatal / warn ----

func fatal(code int, format string, args ...any) {
	fmt.Fprintf(stderr, progName+": "+format+"\n", args...)
	os.Exit(code)
}

// noMessages mirrors options.noMessages (-s / --no-messages); set once in
// main() before any warn() calls can happen.
var noMessages bool

func warn(format string, args ...any) {
	if noMessages {
		return
	}
	fmt.Fprintf(stderr, progName+": "+format+"\n", args...)
}

// ---- flag parsing ----

func parseFlags(args []string) (*options, []string) {
	opts := &options{
		maxCount:       0,
		binaryFiles:    "binary",
		groupSep:       "--",
		directoriesAct: "read",
	}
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

		if strings.HasPrefix(arg, "--") {
			name := arg[2:]
			value := ""
			hasValue := false
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				value = name[eq+1:]
				name = name[:eq]
				hasValue = true
			}

			need := func(flag string) string {
				if hasValue {
					return value
				}
				i++
				if i >= len(args) {
					fatal(2, "option '--%s' requires an argument", flag)
				}
				return args[i]
			}
			needInt := func(flag string) int {
				s := need(flag)
				n, err := strconv.Atoi(s)
				if err != nil || n < 0 {
					fatal(2, "option '--%s': invalid number %q", flag, s)
				}
				return n
			}

			switch name {
			case "help":
				usage()
			case "version":
				opts.showVersion = true
			case "color", "colour":
				if hasValue {
					switch strings.ToLower(value) {
					case "always", "yes", "force":
						opts.flagColor = true
					case "never", "no", "none":
						opts.flagNoColor = true
					case "auto", "tty":
						// leave automatic detection in place
					default:
						fatal(2, "unknown --color value %q", value)
					}
				} else {
					opts.flagColor = true
				}
			case "no-color", "no-colour":
				opts.flagNoColor = true
			case "regexp":
				opts.patterns = append(opts.patterns, need("regexp"))
			case "file":
				opts.patternFile = need("file")
			case "ignore-case":
				opts.ignoreCase = true
			case "no-ignore-case":
				opts.ignoreCase = false
			case "invert-match":
				opts.invert = true
			case "word-regexp":
				opts.wholeWord = true
			case "line-regexp":
				opts.wholeLine = true
			case "line-number":
				opts.lineNum = true
			case "count":
				opts.countOnly = true
			case "files-with-matches":
				opts.filesMatch = true
			case "files-without-match":
				opts.filesNoMatch = true
			case "only-matching":
				opts.onlyMatch = true
			case "with-filename":
				opts.forceFile = true
			case "no-filename":
				opts.noFileName = true
			case "max-count":
				opts.maxCount = needInt("max-count")
			case "after-context":
				opts.afterCtx = needInt("after-context")
			case "before-context":
				opts.beforeCtx = needInt("before-context")
			case "context":
				n := 2
				if hasValue {
					var err error
					n, err = strconv.Atoi(value)
					if err != nil || n < 0 {
						fatal(2, "option '--context': invalid number %q", value)
					}
				}
				opts.afterCtx = n
				opts.beforeCtx = n
			case "recursive":
				opts.recursive = true
			case "dereference-recursive":
				opts.recursive = true
				opts.dereference = true
			case "quiet", "silent":
				opts.quiet = true
			case "no-messages":
				opts.noMessages = true
			case "fixed-strings":
				opts.fixedStrings = true
			case "basic-regexp":
				opts.basicRegexp = true
			case "extended-regexp":
				// already the default matching mode
			case "perl-regexp":
				// accepted; uses the same RE2 engine as default (no
				// backreferences or lookaround — see README)
			case "byte-offset":
				opts.byteOffset = true
			case "initial-tab":
				opts.initialTab = true
			case "null-data":
				opts.nullData = true
			case "null":
				opts.nullAfterName = true
			case "text":
				opts.binaryFiles = "text"
			case "binary-files":
				v := need("binary-files")
				switch v {
				case "binary", "text", "without-match":
					opts.binaryFiles = v
				default:
					fatal(2, "unknown --binary-files value %q", v)
				}
			case "label":
				opts.label = need("label")
			case "directories":
				v := need("directories")
				switch v {
				case "read", "skip", "recurse":
					opts.directoriesAct = v
					opts.directoriesActSet = true
				default:
					fatal(2, "unknown --directories value %q (expected read, skip, or recurse)", v)
				}
			case "devices":
				need("devices") // accepted for compatibility; Windows has no POSIX device files
			case "include":
				opts.includeGlobs = append(opts.includeGlobs, need("include"))
			case "exclude":
				opts.excludeGlobs = append(opts.excludeGlobs, need("exclude"))
			case "exclude-dir":
				opts.excludeDirs = append(opts.excludeDirs, need("exclude-dir"))
			case "exclude-from":
				opts.excludeGlobs = append(opts.excludeGlobs, loadPatternFile(need("exclude-from"))...)
			case "group-separator":
				opts.groupSep = need("group-separator")
			case "no-group-separator":
				opts.noGroupSep = true
			case "unix-byte-offsets":
				// accepted for compatibility; offsets are already raw byte counts
			case "line-buffered":
				// accepted for compatibility; output is already unbuffered per line
			default:
				fatal(2, "unknown option '--%s'", name)
			}
			i++
			continue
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
				case 'r':
					opts.recursive = true
					j++
				case 'R':
					opts.recursive = true
					opts.dereference = true
					j++
				case 'q':
					opts.quiet = true
					j++
				case 's':
					opts.noMessages = true
					j++
				case 'F':
					opts.fixedStrings = true
					j++
				case 'G':
					opts.basicRegexp = true
					j++
				case 'E':
					j++ // extended regexp: already the default mode
				case 'P':
					j++ // perl regexp: accepted, same RE2 engine as default
				case 'b':
					opts.byteOffset = true
					j++
				case 'T':
					opts.initialTab = true
					j++
				case 'z':
					opts.nullData = true
					j++
				case 'Z':
					opts.nullAfterName = true
					j++
				case 'a':
					opts.binaryFiles = "text"
					j++
				case 'I':
					opts.binaryFiles = "without-match"
					j++
				case 'y':
					opts.ignoreCase = true // obsolete alias for -i
					j++
				case 'u':
					j++ // unix-byte-offsets: no-op, offsets are already raw byte counts
				case 'V':
					opts.showVersion = true
					j++
				case 'd':
					j++
					var v string
					if j < len(runes) {
						v = string(runes[j:])
						j = len(runes)
					} else {
						v = intArgStr("d", &i, args)
					}
					switch v {
					case "read", "skip", "recurse":
						opts.directoriesAct = v
						opts.directoriesActSet = true
					default:
						fatal(2, "-d: unknown ACTION %q (expected read, skip, or recurse)", v)
					}
				case 'D':
					j++
					if j < len(runes) {
						j = len(runes)
					} else {
						intArgStr("D", &i, args) // accepted for compatibility, value discarded
					}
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
		switch {
		case opts.fixedStrings:
			p = regexp.QuoteMeta(p)
		case opts.basicRegexp:
			p = basicToExtended(p)
		}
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

// basicToExtended translates a POSIX basic regular expression (BRE, as used
// by -G/--basic-regexp) into the extended syntax (ERE) this tool otherwise
// compiles. In BRE, ( ) { } | + ? are literal characters and gain their
// special meaning only when backslash-escaped; ERE (and Go's regexp syntax)
// is the reverse. Bracket expressions ([...]) are copied through untouched.
// Backreferences (\1..\9) aren't translated since Go's RE2 engine can't
// execute them either way.
func basicToExtended(p string) string {
	var b strings.Builder
	runes := []rune(p)
	n := len(runes)
	for i := 0; i < n; {
		c := runes[i]
		switch c {
		case '\\':
			if i+1 < n {
				next := runes[i+1]
				switch next {
				case '(', ')', '{', '}', '|', '+', '?':
					b.WriteRune(next) // BRE special -> ERE special
				default:
					b.WriteRune(c)
					b.WriteRune(next)
				}
				i += 2
				continue
			}
			b.WriteRune(c)
			i++
		case '(', ')', '{', '}', '|', '+', '?':
			b.WriteRune('\\')
			b.WriteRune(c) // literal in BRE -> escape for ERE
			i++
		case '[':
			start := i
			j := i + 1
			if j < n && runes[j] == '^' {
				j++
			}
			if j < n && runes[j] == ']' {
				j++
			}
			for j < n && runes[j] != ']' {
				j++
			}
			if j < n {
				j++ // include closing ]
			}
			b.WriteString(string(runes[start:j]))
			i = j
		default:
			b.WriteRune(c)
			i++
		}
	}
	return b.String()
}

// ---- line reading (no length limit, unlike bufio.Scanner) ----

// rawLine is one record read by readLinesFrom, with the byte offset (within
// the stream) where its content begins — used for -b/--byte-offset.
type rawLine struct {
	text   string
	offset int64
}

// readLinesFrom reads br record-by-record, split on delim, with no maximum
// record length — unlike bufio.Scanner, which errors with "token too long"
// past its buffer size. A trailing delim is stripped, and when delim is '\n'
// a preceding \r is also stripped (matching bufio.ScanLines behavior).
func readLinesFrom(br *bufio.Reader, delim byte) ([]rawLine, error) {
	var lines []rawLine
	var offset int64
	for {
		raw, err := br.ReadString(delim)
		if len(raw) > 0 {
			text := raw
			if strings.HasSuffix(text, string(delim)) {
				text = text[:len(text)-1]
				if delim == '\n' && strings.HasSuffix(text, "\r") {
					text = text[:len(text)-1]
				}
			}
			lines = append(lines, rawLine{text: text, offset: offset})
			offset += int64(len(raw))
		}
		if err != nil {
			if err == io.EOF {
				return lines, nil
			}
			return lines, err
		}
	}
}

// readLines reads r as newline-separated text with no maximum line length.
func readLines(r io.Reader) ([]string, error) {
	raw, err := readLinesFrom(bufio.NewReaderSize(r, 64*1024), '\n')
	out := make([]string, len(raw))
	for i, l := range raw {
		out[i] = l.text
	}
	return out, err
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

// recordSep returns the byte written after each output record: NUL when
// -z/--null-data is set (matching its input record separator), else "\n".
func recordSep(opts *options) string {
	if opts.nullData {
		return "\x00"
	}
	return "\n"
}

func grepReader(r io.Reader, filename string, re *regexp.Regexp, opts *options, multiFile bool) grepResult {
	showFile := (multiFile || opts.forceFile) && !opts.noFileName
	end := recordSep(opts)

	br := bufio.NewReaderSize(r, 64*1024)

	// Skip binary sniffing under -z: NUL is the intentional record
	// separator there, not a sign of binary content.
	if opts.binaryFiles != "text" && !opts.nullData {
		peek, _ := br.Peek(8000)
		if bytes.IndexByte(peek, 0) >= 0 {
			switch opts.binaryFiles {
			case "without-match":
				return grepResult{}
			default: // "binary"
				data, _ := io.ReadAll(br)
				if re.Match(data) {
					if !opts.quiet {
						fmt.Fprintf(stdout, "Binary file %s matches\n", filename)
					}
					return grepResult{matched: true, count: 1}
				}
				return grepResult{}
			}
		}
	}

	delim := byte('\n')
	if opts.nullData {
		delim = 0
	}

	printLine := func(lnum int, line, sep string, offset int64) {
		var sb strings.Builder
		if showFile {
			sb.WriteString(col(colorFile, filename))
			sb.WriteString(col(colorSep, sep))
		}
		if opts.lineNum {
			sb.WriteString(col(colorLineNum, strconv.Itoa(lnum)))
			sb.WriteString(col(colorSep, sep))
		}
		if opts.byteOffset {
			sb.WriteString(col(colorLineNum, strconv.FormatInt(offset, 10)))
			sb.WriteString(col(colorSep, sep))
		}
		if opts.initialTab {
			sb.WriteString("\t")
		}
		sb.WriteString(line)
		fmt.Fprint(stdout, sb.String(), end)
	}

	// beforeLines stores (lineNum, text, offset) pairs
	type numberedLine struct {
		n      int
		text   string
		offset int64
	}

	var lines []numberedLine
	var lineNum int

	// Read all records into memory for context-aware two-pass processing
	rawLines, err := readLinesFrom(br, delim)
	if err != nil {
		warn("%s: %v", filename, err)
	}
	for _, l := range rawLines {
		lineNum++
		lines = append(lines, numberedLine{lineNum, l.text, l.offset})
	}

	// Simple two-pass: collect match line numbers, then print with context
	type matchedLine struct {
		n      int
		text   string
		offset int64
		locs   [][]int // re match locations within text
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
			matches = append(matches, matchedLine{l.n, l.text, l.offset, locs})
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
			if opts.nullAfterName {
				fmt.Fprint(stdout, col(colorFile, filename), "\x00")
			} else {
				fmt.Fprintf(stdout, "%s:", col(colorFile, filename))
			}
			fmt.Fprint(stdout, c, end)
		} else {
			fmt.Fprint(stdout, c, end)
		}
		return result
	}

	if opts.filesMatch {
		if len(matches) > 0 {
			printFilename(filename, opts)
		}
		return result
	}

	if opts.filesNoMatch {
		if len(matches) == 0 {
			printFilename(filename, opts)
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
		if prevEnd >= 0 && hasCtx && !opts.noGroupSep {
			fmt.Fprint(stdout, col(colorSep, opts.groupSep), end)
		}
		for n := rng.start; n <= rng.end; n++ {
			l := lines[n-1]
			line := l.text
			m, isMatch := matchIndex[n]
			sep := ":"
			if !isMatch {
				sep = "-"
			}
			if isMatch && opts.onlyMatch {
				for _, loc := range m.locs {
					part := line[loc[0]:loc[1]]
					printLine(n, col(colorMatch, part), sep, l.offset+int64(loc[0]))
				}
			} else if isMatch {
				highlighted := highlightMatches(line, m.locs)
				printLine(n, highlighted, sep, l.offset)
				printedCount++
				if opts.maxCount > 0 && printedCount >= opts.maxCount {
					return result
				}
			} else {
				printLine(n, line, sep, l.offset)
			}
		}
		prevEnd = rng.end
	}

	return result
}

// printFilename prints filename for -l/-L output, honoring -Z/--null.
func printFilename(filename string, opts *options) {
	if opts.nullAfterName {
		fmt.Fprint(stdout, col(colorFile, filename), "\x00")
		return
	}
	fmt.Fprint(stdout, col(colorFile, filename), recordSep(opts))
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
			if !opts.directoriesActSet {
				warn("%q is a directory (use -r to recurse)", path)
				return false
			}
			switch opts.directoriesAct {
			case "skip":
				return false
			case "recurse":
				return grepDir(path, re, opts)
			}
			// "read": fall through and attempt to read it like a regular file
		} else {
			return grepDir(path, re, opts)
		}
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

// grepDir walks dir recursively for -r/-R. Two things about it are load-
// bearing rather than stylistic:
//
//  1. It uses an explicit heap-allocated stack instead of recursive calls
//     (unlike filepath.WalkDir, which recurses through the Go call stack one
//     frame per directory level). npm/pnpm workspaces commonly create
//     Windows directory junctions (e.g. node_modules/@scope/pkg -> ../../pkg)
//     that point back into the tree already being walked; following one with
//     a call-stack-recursive walker is unbounded recursion, which previously
//     crashed with "runtime: goroutine stack exceeds ... fatal error: stack
//     overflow" instead of a clean error.
//
//  2. Cycle detection compares directories by real filesystem identity via
//     os.Stat + os.SameFile, not by path string. This was verified against
//     an actual self-referencing junction on Windows: filepath.EvalSymlinks
//     silently leaves junction path components unresolved (it only rewrites
//     true reparse-point symlinks), and os.Lstat doesn't set ModeSymlink for
//     them either — so a path-string or Lstat-mode-bit approach never
//     detects the cycle at all. os.Stat (which follows the junction the same
//     way the OS itself does when any program opens it) plus os.SameFile
//     (which compares the underlying volume+file-index Windows identity) is
//     what actually recognizes "this junction leads back to an ancestor
//     directory I'm already inside."
// maxRecurseDepth bounds -r/-R directory nesting. Real trees, even
// pathological ones, don't come close to this; it exists purely as a
// backstop against reparse-point topologies the identity-based cycle check
// doesn't catch (see the comment where it's checked, below).
const maxRecurseDepth = 200

func grepDir(root string, re *regexp.Regexp, opts *options) bool {
	matched := false

	rootInfo, err := os.Stat(root)
	if err != nil {
		warn("%s: %v", root, err)
		return false
	}

	type frame struct {
		path  string
		chain []os.FileInfo // root..path inclusive; used to detect cycles back to an ancestor
	}

	stack := []frame{{path: root, chain: []os.FileInfo{rootInfo}}}

	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		entries, err := os.ReadDir(f.path)
		if err != nil {
			warn("%s: %v", f.path, err)
			continue
		}

		var subdirs []frame
		for _, e := range entries {
			full := filepath.Join(f.path, e.Name())

			// os.ReadDir's DirEntry.IsDir() is Lstat-based (doesn't follow
			// the entry), so it reports false for a directory reached
			// through a symlink or junction. Using it here would let such
			// entries fall through to the file branch below, which hands
			// them to grepPath — and grepPath's own os.Stat *does* follow
			// the link, sees a directory, and calls grepDir again as a
			// fresh, ordinary Go function call with an empty ancestor
			// chain, completely bypassing this loop's iterative stack and
			// its cycle detection. That mutual recursion (grepDir ->
			// grepPath -> grepDir -> ...) is exactly the unbounded
			// call-stack growth this rewrite exists to eliminate, so
			// directory-ness must be decided from a real (following) Stat,
			// and every directory — real or reached through a link — must
			// be pushed onto this function's own stack, never hkanded back
			// to grepPath.
			info, err := os.Stat(full)
			if err != nil {
				warn("%s: %v", full, err)
				continue
			}

			if !info.IsDir() {
				if !fileIncluded(e.Name(), opts) {
					continue
				}
				if grepPath(full, re, opts, true) {
					matched = true
				}
				continue
			}

			if dirExcluded(e.Name(), opts) {
				continue
			}
			if !opts.dereference {
				// -r (not -R) doesn't follow symlinked/junctioned
				// directories: if following the path gives a different
				// identity than not following it, it's a link.
				linfo, lerr := os.Lstat(full)
				if lerr == nil && !os.SameFile(linfo, info) {
					continue
				}
			}
			cycle := false
			for _, anc := range f.chain {
				if os.SameFile(anc, info) {
					cycle = true
					break
				}
			}
			if cycle {
				warn("%s: filesystem loop detected, skipping", full)
				continue
			}
			// Hard backstop beyond the identity-based check above: two
			// distinct links that both resolve to the same real target,
			// neither one a direct ancestor of the other (e.g. two
			// separate junctions into the same directory, one reachable
			// through the other), can keep re-entering that target
			// without ever matching an entry already in the chain.
			// Observed in testing: such a case ran ~194KB of duplicate
			// output before Windows' own MAX_PATH (260 chars) finally
			// errored it out — an accident of path length, not a real
			// guarantee, and long-path-enabled systems wouldn't even
			// get that. This cap is depth, not the identity check, so
			// it holds regardless of path length or reparse topology.
			if len(f.chain) >= maxRecurseDepth {
				warn("%s: maximum directory depth (%d) exceeded, skipping", full, maxRecurseDepth)
				continue
			}
			chain := make([]os.FileInfo, len(f.chain)+1)
			copy(chain, f.chain)
			chain[len(f.chain)] = info
			subdirs = append(subdirs, frame{path: full, chain: chain})
		}

		// Push in reverse so popping the stack visits subdirectories in
		// their original (sorted) order, matching os.ReadDir's ordering.
		for i := len(subdirs) - 1; i >= 0; i-- {
			stack = append(stack, subdirs[i])
		}
	}

	return matched
}

// dirExcluded reports whether a directory name matches --exclude-dir.
func dirExcluded(name string, opts *options) bool {
	for _, pat := range opts.excludeDirs {
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
	}
	return false
}

// fileIncluded reports whether a file name passes --include/--exclude filters.
func fileIncluded(name string, opts *options) bool {
	for _, pat := range opts.excludeGlobs {
		if ok, _ := filepath.Match(pat, name); ok {
			return false
		}
	}
	if len(opts.includeGlobs) == 0 {
		return true
	}
	for _, pat := range opts.includeGlobs {
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
	}
	return false
}

// ---- usage ----

func usage() {
	fmt.Fprintf(stderr, `Usage: %s [OPTIONS] PATTERN [FILE...]
       %s [OPTIONS] -e PATTERN [-e PATTERN...] [FILE...]
       %s [OPTIONS] -f PATTERNFILE [FILE...]

Search for PATTERN in each FILE (extended regular expressions by default).
Reads from stdin if no FILE is given.

Pattern syntax:
  -E, --extended-regexp     Extended regex (default; always on)
  -G, --basic-regexp        Basic regex (POSIX BRE) syntax
  -P, --perl-regexp         Accepted; same RE2 engine as default (no
                             backreferences or lookaround)
  -F, --fixed-strings       Match patterns as literal strings, not regex

Matching:
  -i, --ignore-case         Ignore case
  -y                        Obsolete alias for -i
  -v, --invert-match        Invert match (print non-matching lines)
  -w, --word-regexp         Match whole words only
  -x, --line-regexp         Match whole lines only
  -e, --regexp=PATTERN      Use PATTERN (may be specified multiple times)
  -f, --file=FILE           Read patterns from FILE (one per line)

Output:
  -n, --line-number         Prefix each line with its line number
  -c, --count                Print only a count of matching lines per file
  -l, --files-with-matches  Print only names of files with matches
  -L, --files-without-match Print only names of files without matches
  -o, --only-matching       Print only the matched part of each line
  -H, --with-filename       Always print filename header
  -h, --no-filename         Never print filename header
  -b, --byte-offset         Print the byte offset of each match
  -T, --initial-tab         Add a tab before line content for alignment
  -m, --max-count=N         Stop after N matching lines
  -q, --quiet, --silent     Quiet — no output, exit code only
  -s, --no-messages         Suppress error messages
  -z, --null-data           Input/output records are NUL-separated, not
                             newline-separated
  -Z, --null                Print NUL after filenames in -l/-L/-c output
      --label=LABEL         Name to use for stdin input (default
                             "(standard input)")
      --group-separator=SEP Context group separator (default "--")
      --no-group-separator  Don't print a context group separator

Context:
  -A, --after-context=N     Print N lines after each match
  -B, --before-context=N    Print N lines before each match
  -C, --context=N           Print N lines before and after each match

Traversal:
  -r, -R, --recursive       Recursively search directories
  -d, --directories=ACTION  Directory action when not recursive: read
                             (default), skip, or recurse
  -D, --devices=ACTION      Accepted for compatibility (no-op on Windows)
      --include=GLOB        Only search files matching GLOB (repeatable)
      --exclude=GLOB        Skip files matching GLOB (repeatable)
      --exclude-dir=DIR     Skip directories matching DIR (repeatable)
      --exclude-from=FILE   Read --exclude globs from FILE, one per line

Binary files:
  -a, --text                 Treat binary files as text
  -I                          Skip binary files entirely
      --binary-files=TYPE    binary (default), text, or without-match

Color:
  --color, --colour[=WHEN]  Force color on, or set WHEN to always/never/auto
  --no-color, --no-colour   Force color output off
  WINEGREP_COLOR             Set to always, never, or auto
  NO_COLOR                   Any value disables color (https://no-color.org)

Other:
  -u                          Accepted for compatibility (no-op)
      --line-buffered        Accepted for compatibility (no-op)
  -V, --version               Print version and exit
  -h, --help                  Show this help (bare -h means --no-filename;
                               use --help for this text)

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
  %s -o -b "v[0-9]+\.[0-9]+\.[0-9]+" CHANGELOG.md
  %s -r --include="*.go" --exclude-dir=vendor "TODO" .
`, progName, progName, progName, progName, progName, progName, progName, progName, progName, progName)
	os.Exit(2)
}

// ---- main ----

func main() {
	opts, rest := parseFlags(os.Args[1:])
	resolveColor(opts.flagColor, opts.flagNoColor)
	noMessages = opts.noMessages

	if opts.showVersion {
		fmt.Fprintf(stdout, "%s %s\n", progName, version)
		os.Exit(0)
	}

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
		label := opts.label
		if label == "" {
			label = "(standard input)"
		}
		res := grepReader(os.Stdin, label, re, opts, false)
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
