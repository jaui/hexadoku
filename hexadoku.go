// Hexadoku (16x16 Sudoku) solver — also solves classic 9x9 Sudoku.
//
// Rewrite of hexadoku.cpp in Go, optimized for amd64:
//   - candidate sets are uint16 bitmasks (bit v = value v is possible),
//     so all set operations are single register instructions
//   - math/bits.OnesCount16 / TrailingZeros16 compile to POPCNT / TZCNT
//   - the whole solver state is one flat ~350-byte struct; branching in the
//     search tree saves/restores it with a single struct copy (SSE moves),
//     no heap allocation in the hot path
//
// Search strategy (tree pruning instead of blind brute force):
//   1. constraint propagation to a fixpoint:
//        naked singles  - a cell with exactly one candidate is assigned
//        hidden singles - a value with exactly one possible cell in a
//                         row/column/box is assigned
//   2. backtracking with MRV heuristic: branch on the cell with the
//      fewest candidates, so the tree stays as narrow as possible
//
// The grid size is detected from the input: 256 cells -> 16x16 hexadoku
// (values 0-F), 81 cells -> 9x9 sudoku (values 1-9, '0' or '.' = empty).
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	maxSize  = 16
	maxCells = maxSize * maxSize
	empty    = 0xFF
)

// geometry of the current puzzle size, set by initGeometry
// (the solver cores in solver.go are specialized per size and don't use these)
var (
	size    int    // 9 or 16
	box     int    // 3 or 4
	ncells  int    // size*size
	allMask uint16 // size low bits set
)

func initGeometry(n int) {
	size = n
	box = 3
	if n == maxSize {
		box = 4
	}
	ncells = n * n
	allMask = uint16(1)<<n - 1
}

// board is the complete solver state. It is deliberately small and flat:
// saving/restoring it during backtracking is a plain struct copy.
type board struct {
	rows  [maxSize]uint16 // values already used per row
	cols  [maxSize]uint16 // values already used per column
	boxes [maxSize]uint16 // values already used per box
	grid  [maxCells]uint8
	free  int16 // number of empty cells
}

func newBoard() *board {
	b := &board{free: int16(ncells)}
	for i := range b.grid {
		b.grid[i] = empty
	}
	return b
}

var nodes uint64 // branch counter for statistics

func boardFromClues(full *board, keep *[maxCells]bool) *board {
	b := newBoard()
	for k := 0; k < ncells; k++ {
		if keep[k] {
			b.assign(k, full.grid[k])
		}
	}
	return b
}

// generate creates a minimal puzzle: starting from a random full grid,
// clues are removed in random order as long as the solution stays unique.
// In the result every remaining clue is necessary - removing any single
// one yields multiple solutions ("gerade noch eindeutig lösbar").
// Returns the puzzle and its difficulty in branch nodes.
func generate(n int, rng *rand.Rand) (*board, uint64) {
	initGeometry(n)
	full := newBoard()
	fillRand(full, rng)

	order := rng.Perm(ncells)
	var keep [maxCells]bool
	for k := 0; k < ncells; k++ {
		keep[k] = true
	}
	// Removing clues can only ever increase the number of solutions, so a
	// clue that can't be removed now can't be removed later either: one
	// pass is enough for minimality.
	for _, k := range order {
		keep[k] = false
		check := boardFromClues(full, &keep)
		if countSolutions(check, 2, nil) != 1 {
			keep[k] = true
		}
	}

	pz := boardFromClues(full, &keep)
	nodes = 0
	work := *pz
	solve(&work)
	return pz, nodes
}

// Compact returns the puzzle as size lines of size characters.
func (b *board) Compact() string {
	var sb strings.Builder
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if v := b.grid[r*size+c]; v == empty {
				sb.WriteByte('.')
			} else {
				sb.WriteByte(valChar(v))
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func valChar(v uint8) byte { return charOf(size, v) }

// parse reads a puzzle from text and auto-detects its size.
// Formats:
//   - 16x16: hex digits 0-9/a-f/A-F, empty cells '.', '*' or '_';
//     everything else (spaces, grid lines) is ignored
//   - 16x16 letter format a-p for 0-15 (used by some puzzle collections,
//     detected by letters g-p in the grid rows, which start with '|')
//   - 9x9: digits 1-9, empty cells '0', '.', '*' or '_' (81 cells total)
func parse(s string) (*board, error) {
	// tokens: 0-15 = value, -1 = empty; interpretation is decided
	// after counting, because '0' means "empty" in 9x9 but is a value in 16x16
	var toks []int8
	s = stripComments(s)

	if isLetterFormat(s) {
		// letter format: grid rows start with '|', the value of cell i
		// sits at column 4*i+2, a space means empty
		for _, line := range strings.Split(s, "\n") {
			if !strings.HasPrefix(line, "|") {
				continue
			}
			for i := 0; i < maxSize; i++ {
				pos := 4*i + 2
				if pos >= len(line) {
					return nil, fmt.Errorf("malformed grid line: %q", line)
				}
				switch ch := line[pos]; {
				case ch >= 'a' && ch <= 'p':
					toks = append(toks, int8(ch-'a'))
				case ch >= 'A' && ch <= 'P':
					toks = append(toks, int8(ch-'A'))
				case ch == ' ' || ch == '.' || ch == '*':
					toks = append(toks, -1)
				default:
					return nil, fmt.Errorf("unexpected character %q in grid line", ch)
				}
			}
		}
	} else {
		// collect the cell characters first: '0' means "empty" in a 9x9
		// sudoku but is a value in a 16x16 hexadoku, so the size has to be
		// known before the characters can be decoded
		var chars []byte
		for i := 0; i < len(s); i++ {
			if valueOf(maxSize, s[i]) != chNone {
				chars = append(chars, s[i])
			}
		}
		switch len(chars) {
		case maxCells:
			initGeometry(maxSize)
		case 81:
			initGeometry(9)
		default:
			return nil, fmt.Errorf("expected 256 (hexadoku) or 81 (sudoku) cells, got %d", len(chars))
		}
		if c := strayCells(s, size); c > 0 {
			return nil, fmt.Errorf("%d cell(s) do not fit into the rows of a %dx%d puzzle", c, size, size)
		}
		for _, ch := range chars {
			t := valueOf(size, ch)
			if t == chNone {
				return nil, fmt.Errorf("value %c is not valid in a %dx%d puzzle", ch, size, size)
			}
			toks = append(toks, int8(t))
		}
		return buildBoard(toks)
	}

	if len(toks) != maxCells {
		return nil, fmt.Errorf("expected 256 (hexadoku) cells, got %d", len(toks))
	}
	initGeometry(maxSize)

	return buildBoard(toks)
}

// buildBoard turns decoded tokens (value, or -1 for empty) into a board.
// initGeometry must have been called for the matching size.
func buildBoard(toks []int8) (*board, error) {
	b := newBoard()
	for k, t := range toks {
		if t < 0 {
			continue
		}
		v := uint8(t)
		if b.cand(k)&(1<<v) == 0 {
			return nil, fmt.Errorf("conflicting clue %c at row %d, column %d", valChar(v), k/size+1, k%size+1)
		}
		b.assign(k, v)
	}
	return b, nil
}

func (b *board) String() string {
	var sb strings.Builder
	segs := make([]string, box)
	for i := range segs {
		w := 2*box - 1 // block content width
		if i > 0 {
			w++
		}
		if i < box-1 {
			w++
		}
		segs[i] = strings.Repeat("-", w)
	}
	sep := strings.Join(segs, "+")
	for r := 0; r < size; r++ {
		if r > 0 && r%box == 0 {
			sb.WriteString(sep)
			sb.WriteByte('\n')
		}
		for c := 0; c < size; c++ {
			if c > 0 {
				if c%box == 0 {
					sb.WriteString(" | ")
				} else {
					sb.WriteByte(' ')
				}
			}
			if v := b.grid[r*size+c]; v == empty {
				sb.WriteByte('.')
			} else {
				sb.WriteByte(valChar(v))
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// runCollection handles files with one complete puzzle per line
// (e.g. Norvig's top95.txt): every puzzle is solved, only statistics
// are printed - or, with -compact, only the solutions. A puzzle that fails
// is reported and left out of the statistics.
func runCollection(name string, lines []filePuzzle, bench int, checkUnique bool) outcome {
	if !compact {
		fmt.Fprintf(&stdout, "=== %s (collection of %d puzzles)\n", name, len(lines))
	}
	var totalNodes, maxNodes uint64
	var total, worstTime time.Duration
	worst := 0
	allUnique, result := true, solved
	var done []filePuzzle // the solved ones
	for i, l := range lines {
		b, err := parse(l.text)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s line %d: %v\n", name, l.line, err)
			result = failed
			continue
		}
		startClock()
		start := time.Now()
		nsol := 0
		if checkUnique {
			check := *b
			nsol = countSolutions(&check, 2, b)
		} else if solve(b) {
			nsol = 1
		}
		elapsed := time.Since(start)
		if nsol == 0 {
			if timeUp {
				warn(name, fmt.Sprintf("puzzle %d: no solution found within the time limit of %v", i+1, timeLimit))
				result = max(result, expired)
				continue
			}
			warn(name, fmt.Sprintf("puzzle %d: no solution!", i+1))
			result = failed
			continue
		}
		done = append(done, l)
		if compact {
			printCompact(b.Compact())
		}
		if timeUp {
			warn(name, fmt.Sprintf("puzzle %d: time limit of %v reached before the solution was proven unique", i+1, timeLimit))
			allUnique, result = false, max(result, expired)
		} else if nsol > 1 {
			warn(name, fmt.Sprintf("puzzle %d: warning: solution is not unique", i+1))
			allUnique = false
		}
		totalNodes += nodes
		total += elapsed
		// by branch nodes: the clock is too coarse for easy puzzles
		if len(done) == 1 || nodes > maxNodes {
			worst, maxNodes, worstTime = i+1, nodes, elapsed
		}
	}
	if compact {
		return result
	}
	if len(done) == 0 {
		fmt.Fprintf(&stdout, "none of %d solved\n\n", len(lines))
		return result
	}
	count, which := fmt.Sprintf("all %d", len(lines)), fmt.Sprintf("all %d", len(lines))
	if len(done) < len(lines) {
		count, which = fmt.Sprintf("%d of %d", len(done), len(lines)), fmt.Sprintf("the %d solved", len(done))
		allUnique = false
	}
	fmt.Fprintf(&stdout, "%s solved in %v (avg %v/puzzle, %d branch nodes total)\n",
		count, total, total/time.Duration(len(done)), totalNodes)
	if checkUnique && allUnique {
		fmt.Fprintln(&stdout, "all solutions are unique")
	}
	fmt.Fprintf(&stdout, "hardest: puzzle %d with %v, %d branch nodes\n", worst, worstTime, maxNodes)
	if bench > 0 {
		nextCheck = math.MaxUint64 // no limit here
		total = 0
		for i := 0; i < bench; i++ {
			for _, l := range done {
				b, _ := parse(l.text)
				start := time.Now()
				solve(b)
				total += time.Since(start)
			}
		}
		fmt.Fprintf(&stdout, "bench: %d runs of %s puzzles, %v total, %v per solve\n",
			bench, which, total, total/time.Duration(bench)/time.Duration(len(done)))
	}
	fmt.Fprintln(&stdout)
	return result
}

// defaultPuzzle is the puzzle hardcoded in the original hexadoku.cpp.
const defaultPuzzle = "E......A...6.F8..65...E.18.F.0.A3.7B..65.D...2..8....." +
	"B..34...5....07...9.....2..B...2.0F7.8D..65.E...FBD16.C....D.6.3..2.0..A.7" +
	"....D.....C.287.73BE..9C0A82..6...A..1....7E.B9.29....0.64D...A.476..F...." +
	".A0..2B.C3A.5480...EF.DE9.0C2.4.F5..18F..5.B....19.4.."

var compact bool // -compact: print only the solution in compact form

// run solves the puzzles of a text that begins at the given line of its
// file. above is the layout of the puzzle before it, see part.
func run(name, text string, above *variant, line, bench int, checkUnique bool) outcome {
	// several puzzles, each with a "# variant:" header of its own?
	parts := splitLayouts(text)
	if len(parts) > 1 {
		result := solved
		for i, part := range parts {
			result = max(result, run(fmt.Sprintf("%s #%d", name, i+1), part.text, part.above, line, bench, checkUnique))
			line += strings.Count(part.text, "\n")
		}
		return result
	}
	text = parts[0].text // the titles above the header are gone

	// alphanumski or alphasudoku? Their alphabets do not fit a uint16, so
	// they have a core of their own; the cell count cannot detect them
	// (countTokens knows only 0-9A-F), the header names them.
	if wv := wideVariantForText(text); wv != nil {
		return runWide(name, wv, text, bench, checkUnique)
	}

	// samurai, cube or penta layout? (named in a "# variant:" header or
	// detected by its total cell count; the cells sit on a character
	// raster, so it needs the geometry-driven core)
	if v := variantForText(text); v != nil {
		return runVariant(name, v, text, above, bench, checkUnique)
	}

	// several puzzles? A damaged one stays in the list, so that parse
	// reports it. Without a single complete one the text is read as a
	// whole: a puzzle may be written in several blocks.
	found := findPuzzles(text, line)
	complete, lines := 0, 0
	unsure := false // see headerForgotten
	for _, p := range found {
		unsure = unsure || above != nil && above.ncells == countAllTokens(p.text)
		if p.complete {
			complete++
		}
		if p.oneLine {
			lines++
		}
	}
	if complete > 0 && len(found) > 1 {
		if lines == len(found) && !unsure {
			// a line has no room for the header that names its grey cells
			cells, _, code, err := greyHeader(text, maxSize, maxSize, func(r, c int) int { return 0 })
			if err != nil || len(cells) > 0 || code != "" {
				fmt.Fprintf(os.Stderr, "%s: a collection of puzzles cannot have a \"# grey:\" or \"# code:\" header\n", name)
				return failed
			}
			return runCollection(name, found, bench, checkUnique)
		}
		result := solved
		for i, p := range found {
			result = max(result, run(fmt.Sprintf("%s #%d", name, i+1), p.text, above, p.line, bench, checkUnique))
		}
		return result
	}
	whole := puzzleIn(text)
	if complete == 1 {
		whole = found[0].text
	}
	if whole != "" {
		text = whole
		// a layout, now that the lines beside it are gone?
		if v := variantForText(text); v != nil {
			return runVariant(name, v, text, above, bench, checkUnique)
		}
	} else if bare := withoutTitles(text, 0); len(found) > 0 && countAllTokens(bare) > 0 || isPuzzle(text) {
		text = bare
	}

	b, err := parse(text)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return failed
	}
	if above != nil && above.ncells == ncells {
		check := *b
		startClock()
		if headerForgotten(name, "hexadoku", countSolutions(&check, 2, nil), above) {
			return failed
		}
	}
	greyAt, ranges, code, err := greyHeader(text, size, size, func(r, c int) int { return r*size + c })
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return failed
	}
	if !compact {
		fmt.Fprintf(&stdout, "=== %s (%dx%d, %d clues)\n%s\n", name, size, size, ncells-int(b.free), b)
	}

	// With -unique the tree is searched once: the proof that no second
	// solution exists finds the first one on its way, so there is no
	// separate solve before it. The branch-node count reported is then
	// the proof's, which covers the whole tree rather than the part up to
	// the first solution.
	startClock()
	work := *b
	start := time.Now()
	var ok bool
	nsol := 0
	if checkUnique {
		check := *b
		nsol = countSolutions(&check, 2, &work)
		ok = nsol > 0
	} else {
		ok = solve(&work)
	}
	elapsed := time.Since(start)

	if !ok {
		return reportUnsolved(name, elapsed)
	}
	if compact {
		printCompact(work.Compact())
	} else {
		fmt.Fprintf(&stdout, "%s\nsolved in %v, %d branch nodes\n", &work, elapsed, nodes)
	}

	grey := greyCells{ranges: ranges, code: code}
	for _, k := range greyAt {
		grey.got += string(rune(charOf(size, work.grid[k])))
	}
	return reportSolution(name, grey, checkUnique, nsol, bench, func() {
		work := *b
		solve(&work)
	})
}

// headerForgotten reports a puzzle without a header below one with the layout
// above, which has as many cells and more rules. If it has just one solution
// by the plain rules, that is the right one in any case. If it has several
// (nsol), it may well be another puzzle of that layout.
func headerForgotten(name, plain string, nsol int, above *variant) bool {
	if nsol < 2 && !timeUp {
		return false
	}
	fmt.Fprintf(os.Stderr, "%s: no unique solution as a plain %s; if it is another %s like the one above, "+
		"it needs a \"# variant:\" header of its own\n", name, plain, above.name)
	return true
}

// decodeUTF16 converts a text in UTF-16, if it begins with the byte order
// mark of one. ">" in Windows PowerShell 5.1 writes such files.
func decodeUTF16(data []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		order = binary.BigEndian
	default:
		return data
	}
	units := make([]uint16, len(data)/2-1)
	for i := range units {
		units[i] = order.Uint16(data[2*i+2:])
	}
	return []byte(string(utf16.Decode(units)))
}

// readPuzzleFile reads a file as text. A byte order mark would hide the
// '#' of a comment in the first line. And the column of a cell is its byte
// offset in the line, so a byte that is no UTF-8 (a file in Windows-1252,
// say) has to stay one byte.
func readPuzzleFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.TrimPrefix(string(decodeUTF16(data)), "\uFEFF")
	if utf8.ValidString(text) {
		return text, nil
	}
	var sb strings.Builder
	for len(text) > 0 {
		r, n := utf8.DecodeRuneInString(text)
		if r == utf8.RuneError && n == 1 {
			sb.WriteByte('?')
		} else {
			sb.WriteString(text[:n])
		}
		text = text[n:]
	}
	return sb.String(), nil
}

// maxTimeout keeps the limit well inside a time.Duration (some 30 years).
const maxTimeout = 1_000_000_000

// reportIgnored names the options given that have no effect, with -gen or
// without it.
func reportIgnored(gen bool, bench int) {
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "bench", "compact", "timeout", "unique":
			if gen && f.Value.String() != f.DefValue {
				fmt.Fprintf(os.Stderr, "-%s is ignored: -gen solves no puzzles\n", f.Name)
			}
		case "count", "seed", "tries":
			if !gen {
				fmt.Fprintf(os.Stderr, "-%s is ignored without -gen\n", f.Name)
			}
		}
	})
	if gen && flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "the puzzle files are ignored: -gen solves no puzzles")
	}
	if !gen && compact && bench > 0 {
		fmt.Fprintln(os.Stderr, "-bench is ignored: -compact prints only the solutions")
	}
}

func main() {
	bench := flag.Int("bench", 0, "additionally solve n times and report the average time")
	unique := flag.Bool("unique", false, "check whether the solution is unique")
	flag.BoolVar(&compact, "compact", false, "print only the solution in compact 16-line form")
	gen := flag.String("gen", "", "generate puzzles instead of solving: 9, 16, samurai, hexa-samurai, hexamurai, penta or hexadocube")
	count := flag.Int("count", 3, "with -gen: number of puzzles to generate")
	tries := flag.Int("tries", 8, "with -gen 9 or 16: attempts per puzzle, the hardest is kept")
	seed := flag.Uint64("seed", 0, "with -gen: random seed (0 = time-based)")
	timeout := flag.Int("timeout", 0, "give up on a puzzle after this many seconds (0 = no limit)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [options] [puzzle files...]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "with no files, the built-in puzzle is solved\n\noptions:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *timeout < 0 {
		fmt.Fprintln(os.Stderr, "-timeout must not be negative")
		os.Exit(2)
	}
	timeLimit = time.Duration(min(*timeout, maxTimeout)) * time.Second

	if *gen != "" {
		var v *variant
		layout := "" // its name in a "# variant:" header
		var n int
		switch *gen {
		case "9":
			n = 9
		case "16":
			n = maxSize
		case "samurai":
			layout, v = "samurai", samuraiVariant(9)
		case "hexa-samurai":
			layout, v = "hexa-samurai", samuraiVariant(maxSize)
		case "hexamurai", "murai":
			layout, v = "hexamurai", hexamuraiVariant()
		case "penta", "penta-hexadoku":
			layout, v = "penta-hexadoku", pentaVariant()
		case "hexadocube", "cube":
			layout, v = "hexadocube", hexadocubeVariant()
		default:
			fmt.Fprintln(os.Stderr, "-gen must be 9, 16, samurai, hexa-samurai, hexamurai, penta or hexadocube")
			os.Exit(2)
		}
		if v == nil && *tries < 1 {
			fmt.Fprintln(os.Stderr, "-tries must be at least 1")
			os.Exit(2)
		}
		if v != nil {
			flag.Visit(func(f *flag.Flag) {
				if f.Name == "tries" {
					fmt.Fprintln(os.Stderr, "-tries is ignored: only -gen 9 and -gen 16 make several attempts per puzzle")
				}
			})
		}
		reportIgnored(true, *bench)
		if *seed == 0 {
			*seed = uint64(time.Now().UnixNano())
		}
		rng := rand.New(rand.NewPCG(*seed, 0x9e3779b97f4a7c15))
		for i := 0; i < *count; i++ {
			if v != nil {
				pz, d := generateVariant(v, rng)
				fmt.Fprintf(&stdout, "# variant: %s\n", layout)
				fmt.Fprintf(&stdout, "# %s puzzle %d: %d clues, difficulty %d branch nodes, unique, minimal up to a %d node budget per removal, seed %d\n",
					v.name, i+1, v.ncells-int(pz.free), d, genBudget, *seed)
				fmt.Fprint(&stdout, v.render(pz))
				if _, err := fmt.Fprintln(&stdout); err != nil {
					break // nobody reads the output any more
				}
				continue
			}
			var best *board
			var bestNodes uint64
			for t := 0; t < *tries; t++ {
				pz, d := generate(n, rng)
				if best == nil || d > bestNodes {
					best, bestNodes = pz, d
				}
			}
			fmt.Fprintf(&stdout, "# %dx%d puzzle %d: %d clues, difficulty %d branch nodes, minimal (removing any clue loses uniqueness), seed %d\n",
				n, n, i+1, ncells-int(best.free), bestNodes, *seed)
			fmt.Fprint(&stdout, best.Compact())
			if _, err := fmt.Fprintln(&stdout); err != nil {
				break // nobody reads the output any more
			}
		}
		exit(0)
	}

	reportIgnored(false, *bench)
	result := solved
	if flag.NArg() == 0 {
		result = run("built-in", defaultPuzzle, nil, 1, *bench, *unique)
	}
	for _, f := range flag.Args() {
		text, err := readPuzzleFile(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			result = failed
			continue
		}
		result = max(result, run(f, text, nil, 1, *bench, *unique))
	}
	exit(result.exitCode())
}
