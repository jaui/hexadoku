// The binary as a user calls it: standard output, standard error and exit
// code for inputs that have once gone wrong. The Rust ports have the same
// tests in tests/cli.rs.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// TestMain lets the test binary stand in for the solver, so that the tests
// need no separate build.
func TestMain(m *testing.M) {
	if os.Getenv("HEXADOKU_TEST_CLI") != "" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type cliResult struct {
	out, err string
	code     int
}

// lines counts the lines of the standard output that begin with prefix.
func (r cliResult) lines(prefix string) int {
	n := 0
	for l := range strings.Lines(r.out) {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func (r cliResult) want(t *testing.T, code int, errPart string) {
	t.Helper()
	if r.code != code || !strings.Contains(r.err, errPart) || errPart == "" && r.err != "" {
		t.Errorf("exit code %d, want %d; standard error, want %q:\n%s", r.code, code, errPart, r.err)
	}
}

func call(t *testing.T, args ...string) cliResult {
	t.Helper()
	var out, errOut strings.Builder
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "HEXADOKU_TEST_CLI=1")
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cliResult{out.String(), errOut.String(), cmd.ProcessState.ExitCode()}
}

// solveFile writes text to a file and runs the solver on it.
func solveFile(t *testing.T, text string, args ...string) cliResult {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return call(t, append(args, path)...)
}

// wantSolved runs the solver on a text with some puzzles and checks how many
// are solved and what is reported about the others, "" if there are none.
func wantSolved(t *testing.T, name, text string, solved int, errPart string) {
	t.Helper()
	r := solveFile(t, text)
	code := 0
	if errPart != "" {
		code = 1
	}
	r.want(t, code, errPart)
	if n := r.lines("solved in"); n != solved {
		t.Errorf("%s: %d solved, want %d\n%s%s", name, n, solved, r.out, r.err)
	}
}

// bareText is a puzzle file without its comments.
func bareText(t *testing.T, name string) string {
	t.Helper()
	return regexp.MustCompile(`#.*\n`).ReplaceAllString(puzzleText(t, name), "")
}

func puzzleText(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("puzzles", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r", "")
}

func replaced(t *testing.T, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("no %q in the puzzle", old)
	}
	return strings.Replace(s, old, new, 1)
}

// asGrid writes a one-line puzzle with one row per line.
func asGrid(t *testing.T, line string) string {
	t.Helper()
	b, err := parse(line)
	if err != nil {
		t.Fatal(err)
	}
	return b.Compact()
}

func top95(t *testing.T) []string {
	t.Helper()
	return strings.Split(strings.TrimSpace(puzzleText(t, "top95.txt")), "\n")
}

func TestSeveralGridsAreNoLayout(t *testing.T) {
	// three hexadokus have the 768 cells of the hexamurai plus, six the
	// 1536 of the hexadocube
	for _, n := range []int{3, 6} {
		r := solveFile(t, strings.Repeat(asGrid(t, defaultPuzzle)+"\n", n))
		r.want(t, 0, "")
		if r.lines("solved in") != n {
			t.Error(r.out)
		}
		r = solveFile(t, strings.Repeat(defaultPuzzle+"\n", n))
		r.want(t, 0, "")
		if r.lines(fmt.Sprintf("all %d solved", n)) != 1 {
			t.Error(r.out)
		}
	}
}

func TestTruncatedLayout(t *testing.T) {
	penta := strings.TrimSpace(puzzleText(t, "penta_generated.txt"))
	r := solveFile(t, penta[:strings.LastIndex(penta, "\n")], "-unique")
	r.want(t, 1, "EUC penta-hexadoku: 39 grid lines, want 40")
	r = solveFile(t, penta[:len(penta)-1])
	r.want(t, 1, "grid row 40 holds 15 cells, the raster has 16 there")
}

func TestCompactChecksTheCode(t *testing.T) {
	alsu := puzzleText(t, "elektor/2008-07_08.txt")
	r := solveFile(t, replaced(t, alsu, "# code: HKCEAO", "# code: AAAAAA"), "-compact")
	r.want(t, 1, "give HKCEAO, but the header claims the announced code is AAAAAA")
	r = solveFile(t, "# grey: r1c1-c3\n# code: 000\n"+puzzleText(t, "samurai_generated.txt"), "-compact")
	r.want(t, 1, "but the header claims the announced code is 000")
	// a matching code is no news in compact mode
	r = solveFile(t, alsu, "-compact", "-unique")
	r.want(t, 0, "")
	if n := strings.Count(r.out, "\n"); n != 25 {
		t.Errorf("%d lines, want 25", n)
	}
}

// The case of the letters in the header does not matter.
func TestLowerCaseCode(t *testing.T) {
	alsu := puzzleText(t, "elektor/2008-07_08.txt")
	r := solveFile(t, replaced(t, alsu, "# code: HKCEAO", "# code: hkceao"))
	r.want(t, 0, "")
	if !strings.Contains(r.out, "give HKCEAO, the code the magazine announced") {
		t.Error(r.out)
	}
}

func TestCompactReportsSecondSolution(t *testing.T) {
	r := call(t, "-compact", "-unique")
	if n := strings.Count(r.out, "\n"); n != 16 || r.code != 0 || r.err != "built-in: warning: solution is not unique\n" {
		t.Errorf("%d lines, exit code %d, %s", n, r.code, r.err)
	}
}

func TestDamagedPuzzleIsReported(t *testing.T) {
	lines := top95(t)
	damaged := replaced(t, asGrid(t, lines[1]), ".", "") // one cell is missing
	r := solveFile(t, asGrid(t, lines[0])+"\n"+damaged+"\nHard ones, by Gordon Royle\n\n"+asGrid(t, lines[2])+"\n")
	r.want(t, 1, "p.txt #2: expected 256 (hexadoku) or 81 (sudoku) cells, got 80")
	if r.lines("solved in") != 2 || !strings.Contains(r.out, "p.txt #3 (") {
		t.Error(r.out)
	}

	text := strings.Join(lines[:4], "\n")
	r = solveFile(t, text[:len(text)-1])
	r.want(t, 1, "line 4: expected 256 (hexadoku) or 81 (sudoku) cells, got 80")
	// the number is that of the line in the file, and text between the
	// puzzles is no puzzle
	r = solveFile(t, "# comment\nHard ones, by Gordon Royle\n\n"+text[:len(text)-1])
	r.want(t, 1, "line 7: expected 256 (hexadoku) or 81 (sudoku) cells, got 80")
	r = solveFile(t, "# variant: sudoku\n"+text+"\n# variant: sudoku\n"+text[:len(text)-1])
	r.want(t, 1, "p.txt #2 line 10: expected 256 (hexadoku) or 81 (sudoku) cells, got 80")
	r = solveFile(t, "Hard ones, by Gordon Royle\n"+text+"\n")
	r.want(t, 0, "")
	if r.lines("all 4 solved in") != 1 {
		t.Error(r.out)
	}
}

func TestLayoutNames(t *testing.T) {
	penta := puzzleText(t, "penta_generated.txt")
	r := solveFile(t, replaced(t, penta, "penta-hexadoku", "pentahexadoku"))
	r.want(t, 1, `unknown layout "pentahexadoku" in the "# variant:" header`)
	if r.out != "" {
		t.Error(r.out)
	}
	// naming the plain grid is fine
	solveFile(t, "# variant: hexadoku\n"+defaultPuzzle).want(t, 0, "")
	// and a sentence is no header, whatever follows the keyword
	for _, s := range []string{"# not an extra variant: just a grid", "# see the variant: samurai of 2009",
		"# a variant: alphasudoku", "# the codes: 12345 and the block: r1c1-c5 are elsewhere"} {
		r = solveFile(t, s+"\n"+defaultPuzzle)
		r.want(t, 0, "")
		if r.lines("solved in") != 1 {
			t.Errorf("%s:\n%s", s, r.out)
		}
	}
	solveFile(t, "# another variant: with letters\n"+puzzleText(t, "elektor/2008-07_08.txt"), "-compact").want(t, 0, "")
}

// A header in capitals or with a blank before the colon counts as well.
func TestHeaderSpelling(t *testing.T) {
	penta := puzzleText(t, "penta_generated.txt")
	digest := puzzleText(t, "elektor/2011-03.txt")
	digest = "# Grey : r1c1-c5\n" + digest[strings.Index(digest, "# variant:"):]
	for _, h := range []string{"# Variant: ", "# variant : ", "#VARIANT\t:"} {
		r := solveFile(t, replaced(t, penta, "# variant: ", h))
		r.want(t, 0, "")
		if !strings.Contains(r.out, "(EUC penta-hexadoku, ") {
			t.Errorf("%s\n%s", h, r.out)
		}
	}
	want := solveFile(t, digest, "-compact").out
	r := solveFile(t, strings.NewReplacer("# codes:", "# Codes :", "# block:", "# BLOCK:").Replace(digest), "-compact")
	r.want(t, 0, "")
	if r.out != want {
		t.Errorf("%s\nwant\n%s", r.out, want)
	}
	solveFile(t, digest+"# Code: AAAAAA\n", "-compact").want(t, 1, "the header claims the 6 character code AAAAAA for 5 grey cells")
}

func TestGeneratedLayoutsReadBack(t *testing.T) {
	r := call(t, "-gen", "samurai", "-count", "2", "-seed", "5")
	if r.lines("# variant: samurai") != 2 {
		t.Error(r.out)
	}
	r = solveFile(t, r.out, "-unique")
	r.want(t, 0, "")
	if r.lines("solution is unique") != 2 || !strings.Contains(r.out, "p.txt #2 (samurai, 369 cells") {
		t.Error(r.out)
	}
}

func TestLayoutHeaders(t *testing.T) {
	r := solveFile(t, puzzleText(t, "penta_generated.txt")+"\n"+puzzleText(t, "elektor/2008-07_08.txt")+
		"\n# variant: samurai\n"+puzzleText(t, "samurai_generated.txt"))
	r.want(t, 0, "")
	for i, layout := range []string{"EUC penta-hexadoku", "alphasudoku", "samurai"} {
		if !strings.Contains(r.out, fmt.Sprintf("p.txt #%d (%s, ", i+1, layout)) {
			t.Error(r.out)
		}
	}
}

func TestEncodings(t *testing.T) {
	solveFile(t, "\uFEFF"+puzzleText(t, "penta_generated.txt")).want(t, 0, "") // byte order mark
	// in UTF-16, as ">" in Windows PowerShell 5.1 writes it
	text := strings.ReplaceAll(puzzleText(t, "penta_generated.txt"), "\n", "\r\n")
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		data := order.AppendUint16(nil, 0xFEFF)
		for _, u := range utf16.Encode([]rune(text)) {
			data = order.AppendUint16(data, u)
		}
		solveFile(t, string(data), "-compact").want(t, 0, "")
	}
	// a no-break space in Windows-1252 for the first blank of every
	// indented line
	samurai := puzzleText(t, "samurai_generated.txt")
	r := solveFile(t, strings.ReplaceAll(samurai, "\n ", "\n\xa0"))
	r.want(t, 0, "")
	if r.lines("solved in") != 1 {
		t.Error(r.out)
	}
}

func TestCollectionOptions(t *testing.T) {
	lines := top95(t)
	empty := strings.Repeat(".", 81)
	r := solveFile(t, lines[0]+"\n"+empty+"\n", "-unique")
	if r.lines("puzzle 2: warning: solution is not unique") != 1 || r.lines("all solutions are unique") != 0 || r.code != 0 {
		t.Error(r.out)
	}
	r = solveFile(t, lines[0]+"\n"+empty+"\n", "-unique", "-compact")
	r.want(t, 0, ": puzzle 2: warning: solution is not unique\n")
	if !regexp.MustCompile(`^(\d{9}\n){9}\n(\d{9}\n){9}$`).MatchString(r.out) {
		t.Error(r.out)
	}
	r = solveFile(t, strings.Join(lines[:3], "\n"), "-unique", "-bench", "4")
	r.want(t, 0, "")
	if r.lines("all solutions are unique") != 1 || r.lines("bench: 4 runs of all 3 puzzles, ") != 1 {
		t.Error(r.out)
	}
}

// A puzzle that fails does not keep the ones after it from being solved.
func TestCollectionGoesOn(t *testing.T) {
	lines := top95(t)
	nosol := "12345678.........9" + strings.Repeat(".", 63)
	for bad, message := range map[string]string{
		nosol:                                  "puzzle 2: no solution!",
		lines[1][:80]:                          "line 2: expected 256 (hexadoku) or 81 (sudoku) cells, got 80",
		strings.ReplaceAll(lines[1], ".", "?"): "line 2: expected 256 (hexadoku) or 81 (sudoku) cells, got 17",
	} {
		text := lines[0] + "\n" + bad + "\n" + lines[2] + "\n"
		r := solveFile(t, text, "-unique", "-bench", "2")
		if r.code != 1 || !strings.Contains(r.out+r.err, message) || r.lines("2 of 3 solved in") != 1 ||
			r.lines("all solutions are unique") != 0 || r.lines("bench: 2 runs of the 2 solved puzzles, ") != 1 {
			t.Error(r.code, r.out, r.err)
		}
		r = solveFile(t, text, "-compact")
		r.want(t, 1, message)
		if strings.Count(r.out, "\n") != 19 {
			t.Error(r.out)
		}
	}
	r := solveFile(t, nosol+"\n"+nosol+"\n")
	r.want(t, 1, "")
	if r.lines("none of 2 solved") != 1 {
		t.Error(r.out)
	}
	// the hexadoku is too hard for a second, the default puzzle is not
	r = solveFile(t, defaultPuzzle+"\n"+hardLine+"\n"+defaultPuzzle+"\n", "-timeout", "1")
	r.want(t, 3, "")
	if r.lines("puzzle 2: no solution found within the time limit of 1s") != 1 || r.lines("2 of 3 solved in") != 1 {
		t.Error(r.out)
	}
}

// hardLine is a hexadoku that takes the solver very long.
const hardLine = "....E...C....6..D....F4.5..0.........8.5....0.D.B3.........6...2" +
	".....9.16C.2....C9D6....8.5..F...8F...................3.0..AE..." +
	"0.6..27..3.D.1........A......4B....5B..0....D.C..F.....9.E......" +
	".B.....6..........C.....1......7..3A94.........0561..3...4......"

// Titles are skipped, damaged puzzles reported and all others solved.
func TestFileIsTakenApart(t *testing.T) {
	lines := top95(t)
	grid, grid2 := asGrid(t, lines[0]), asGrid(t, lines[1])
	short := grid[:len(grid)-4] + "\n"
	samurai := puzzleText(t, "samurai_generated.txt")
	samurai = samurai[strings.LastIndex(samurai, "#"):]
	samurai = samurai[strings.Index(samurai, "\n")+1:]
	const header = "# variant: samurai\n"
	const got = "expected 256 (hexadoku) or 81 (sudoku) cells, got "
	shifted := replaced(t, header+samurai, "\n", "\nToo many lines\n")
	alfadoku := regexp.MustCompile(`#.*\n`).ReplaceAllString(puzzleText(t, "elektor/2006-07_08.txt"), "")
	for name, c := range map[string]struct {
		text   string
		solved int
		err    string // "" if there is nothing wrong
	}{
		"damaged one after a good one":  {grid + "\n" + short, 1, "p.txt #2: " + got + "78"},
		"damaged one before a good one": {short + "\n" + grid, 1, "p.txt #1: " + got + "78"},
		"title and blank line":          {"Hard ones, by Gordon Royle\n\n" + grid, 1, ""},
		"title":                         {"Hard ones, by Gordon Royle\n" + grid, 1, ""},
		"title above one line":          {"Hard ones, by Gordon Royle\n" + lines[0], 1, ""},
		"title above a header":          {"My puzzles\n# variant: sudoku\n" + grid + "\n" + grid2, 2, ""},
		"title above a layout":          {"My puzzles\n" + header + samurai, 1, ""},
		"title below the header":        {shifted, 1, ""},
		"title between layouts":         {header + samurai + "\nPuzzle 2\n" + header + samurai, 2, ""},
		"grid below a layout":           {header + samurai + "\nNext\n\n" + grid + "\n" + short, 2, "p.txt #2 #2: " + got + "78"},
		"grid below a wide layout":      {"# variant: alfadoku\n" + alfadoku + "\n" + grid, 2, ""},
		"title above a wide layout":     {"# variant: alfadoku\nThe Alfadoku, 25 by 25 big\nThe Alfadoku of last year\n" + alfadoku, 1, ""},
		"grid above a header":           {"First\n" + grid + "\nSecond\n" + header + samurai, 2, ""},
		"titles with a date":            {"Sudoku 12.12.2026\n\n" + grid + "\nSudoku 13.12.2026\n\n" + grid2, 2, ""},
		"dates right above":             {"12.12.2026\n" + grid + "\n2026-12-13\n" + grid2, 2, ""},
		"row that is no date":           {"Title\n1.23.4567\n" + strings.Repeat(".........\n", 8), 1, ""},
		"x for empty":                   {grid + "\n" + strings.ReplaceAll(grid2, ".", "x") + "\n" + grid, 2, "p.txt #2: " + got + "17"},
		"wide layout without header":    {grid + "\n" + alfadoku, 1, "p.txt #2: " + got},
		"label before a line":           {"Puzzle 1: " + lines[0] + "\n" + lines[1] + "\n" + lines[2], 0, "line 1: " + got},
		"layouts without header":        {samurai + "\n" + samurai, 2, ""},
		"layout and grid":               {samurai + "\n" + grid, 2, ""},
		"title above a bare layout":     {"Five grids\n\n" + samurai, 1, ""},
		"grid in three blocks":          {grid[:30] + "\n" + grid[30:60] + "\n" + grid[60:], 1, ""},
	} {
		wantSolved(t, name, c.text, c.solved, c.err)
	}
	// the output of -compact can be read in again
	r := solveFile(t, samurai+"\n"+samurai, "-compact")
	if r = solveFile(t, r.out); r.lines("solved in") != 2 {
		t.Error(r.out, r.err)
	}
	// two hexamurai have as many cells as a hexadocube
	plus := regexp.MustCompile(`#.*\n`).ReplaceAllString(puzzleText(t, "elektor/2011-07_08.txt"), "")
	if v := variantForText(plus + "\n" + plus); v != nil {
		t.Error("two hexamurai are taken for a", v.name)
	}
}

// A header holds for the puzzle below it only. The next one has as many cells
// as a plain layout, so its solution by those rules may be a wrong one.
func TestForgottenHeader(t *testing.T) {
	const penta, digest = "# variant: penta-hexadoku\n", "elektor/2011-03.txt"
	bare := bareText(t, "penta_generated.txt")
	hint := func(plain, above string) string {
		return "p.txt #2: no unique solution as a plain " + plain + "; if it is another " + above +
			" like the one above, it needs a \"# variant:\" header of its own\n"
	}
	wantSolved(t, "two pentas", penta+bare+"\n"+bare, 1, hint("hexamurai (pinwheel)", "EUC penta-hexadoku"))
	wantSolved(t, "two pentas with headers", penta+bare+"\n"+penta+bare, 2, "")
	wantSolved(t, "hexamurai below", penta+bare+"\n"+bareText(t, "elektor/2009-07_08.txt"), 2, "")
	wantSolved(t, "two digests", puzzleText(t, digest)+"\n"+bareText(t, digest), 1, hint("hexadoku", "hexadoku digest"))
	wantSolved(t, "two digests with headers", puzzleText(t, digest)+"\n"+puzzleText(t, digest), 2, "")
	wantSolved(t, "hexadoku below", puzzleText(t, digest)+"\n"+bareText(t, "elektor/2012-05.txt"), 2, "")
}

// The cells of a title do not stand in for missing ones of the grid.
func TestCellsBesideTheGrid(t *testing.T) {
	line := top95(t)[0]
	grid := asGrid(t, line)
	noFirst, noLast := grid[1:], strings.TrimSpace(grid)[:len(strings.TrimSpace(grid))-1]+"\n"
	digest := strings.TrimSpace(puzzleText(t, "elektor/2011-03.txt"))
	const got80 = "expected 256 (hexadoku) or 81 (sudoku) cells, got 80"
	const stray = "1 cell(s) do not fit into the rows"
	wantSolved(t, "title above", "Nr 1\n"+noFirst, 0, got80)
	wantSolved(t, "title below", noLast+"\nNr 1\n", 0, got80)
	wantSolved(t, "number above", "1)\n"+noLast, 0, stray+" of a 9x9 puzzle")
	wantSolved(t, "title before a line", "Nr 1 "+line[:80], 0, stray+" of a 9x9 puzzle")
	wantSolved(t, "number below a digest", digest[:len(digest)-1]+"\n1)\n", 0, "hexadoku digest: "+stray)
	// nothing is missing here
	wantSolved(t, "good one with a title", "Nr 1\n"+grid, 1, "")
	wantSolved(t, "good line with a title", "Top: "+line, 1, "")
}

// Four sudokus and 45 cells of a fifth make the 369 cells of a samurai, four
// hexadokus and 12 rows the 1216 of a hexa-samurai.
func TestDamagedPuzzleMakesNoLayout(t *testing.T) {
	const got = "p.txt #5: expected 256 (hexadoku) or 81 (sudoku) cells, got "
	grid, big := asGrid(t, top95(t)[0]), asGrid(t, defaultPuzzle)
	wantSolved(t, "sudokus", strings.Repeat(grid+"\n", 4)+grid[:50], 4, got+"45")
	wantSolved(t, "sudokus with titles", strings.Repeat("A sudoku\n"+grid+"\n", 4)+"A sudoku\n"+grid[:50], 4, got+"45")
	wantSolved(t, "hexadokus", strings.Repeat("A hexadoku\n"+big+"\n", 4)+big[:12*17], 4, got+"192")
}

func TestUpperCaseRanges(t *testing.T) {
	r := solveFile(t, "# GREY: R1C9-C11\n# grey: C2R3-R5\n"+puzzleText(t, "medium.txt"))
	r.want(t, 0, "")
	if r.lines("grey cells r1c9-c11 c2r3-r5 give 092F82") != 1 {
		t.Error(r.out)
	}
	digest := regexp.MustCompile(`#.*`).ReplaceAllStringFunc(puzzleText(t, "elektor/2011-03.txt"), strings.ToUpper)
	wantSolved(t, "digest", digest, 1, "")
	wantSolved(t, "wrong range", "# GREY: R1C1-X3\n"+defaultPuzzle, 0, `cannot read the grey range "R1C1-X3"`)
}

func TestRowLikeADate(t *testing.T) {
	empty := func(n int) string { return strings.Repeat(".........\n", n) }
	wantSolved(t, "no month 45", "Title\n1........\n.2.......\n3.45.1967\n"+empty(6), 1, "")
	wantSolved(t, "a date by its look", "Title\n23.4.1967\n"+empty(8), 1, "")
	wantSolved(t, "month first", "12.31.2026\n"+asGrid(t, top95(t)[0]), 1, "")
}

// Short lines above and below a grid, with or without a header.
func TestLinesBesideTheGrid(t *testing.T) {
	const header = "# variant: samurai\n"
	samurai := bareText(t, "samurai_generated.txt")
	samurai = samurai[strings.LastIndex(strings.TrimSpace(samurai), "\n\n")+1:]
	samurai = strings.TrimLeft(samurai, "\n")
	for _, l := range []string{"1)", "Feb 5", "7-8/2009", "======", "====================="} {
		wantSolved(t, l+" above a grid", l+"\n"+asGrid(t, top95(t)[0]), 1, "")
		wantSolved(t, l+" above a samurai", l+"\n\n"+samurai, 1, "")
		wantSolved(t, l+" below the header", header+l+"\n"+samurai, 1, "")
		wantSolved(t, l+" between two", header+samurai+"\n"+l+"\n\n"+header+samurai, 2, "")
	}
}

// The clock often shows no time at all for an easy puzzle.
func TestHardestPuzzle(t *testing.T) {
	easy := "53..7....6..195....98....6.8...6...34..8.3..17...2...6.6....28....419..5....8..79"
	r := solveFile(t, easy+"\n"+easy+"\n")
	r.want(t, 0, "")
	if r.lines("hardest: puzzle 1 with ") != 1 {
		t.Error(r.out)
	}
	r = solveFile(t, easy+"\n"+top95(t)[0]+"\n"+easy+"\n")
	if r.lines("hardest: puzzle 2 with ") != 1 {
		t.Error(r.out)
	}
}

// The solutions of several puzzles can be read in again.
func TestCompactSeparatesSolutions(t *testing.T) {
	lines := top95(t)
	dir := t.TempDir()
	var files []string
	for i, text := range []string{asGrid(t, lines[0]) + "\n" + asGrid(t, lines[1]), lines[2] + "\n" + lines[3], defaultPuzzle} {
		files = append(files, filepath.Join(dir, fmt.Sprint(i)))
		if err := os.WriteFile(files[i], []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := call(t, append([]string{"-compact"}, files...)...)
	r.want(t, 0, "")
	if strings.HasSuffix(r.out, "\n\n") {
		t.Errorf("a blank line at the end:\n%s", r.out)
	}
	again := solveFile(t, r.out, "-compact")
	again.want(t, 0, "")
	if again.out != r.out || strings.Count(r.out, "\n\n") != 4 {
		t.Errorf("first:\n%s\nread in again:\n%s", r.out, again.out)
	}
}

func TestCodeOfAPlainGrid(t *testing.T) {
	// the solution of the built-in puzzle begins with E4D13
	grid := asGrid(t, defaultPuzzle)
	r := solveFile(t, "# grey: r1c1-c5\n# code: E4D13\n"+grid)
	r.want(t, 0, "")
	if r.lines("grey cells r1c1-c5 give E4D13, the code the magazine announced") != 1 {
		t.Error(r.out)
	}
	wrong := "# grey: r1c1-c5\n# code: 00000\n\n" + grid
	for _, args := range [][]string{nil, {"-compact"}} {
		solveFile(t, wrong, args...).want(t, 1, "give E4D13, but the header claims the announced code is 00000")
	}
	// the header belongs to the puzzle after it, also across a blank line
	r = solveFile(t, grid+"\n"+wrong+"\n"+grid, "-compact")
	r.want(t, 1, "p.txt #2: grey cells")
	if strings.Count(r.err, "\n") != 1 || strings.Count(r.out, "\n") != 50 {
		t.Error(r.out, r.err)
	}
	solveFile(t, "# grey: r1c1-c5\n"+defaultPuzzle+"\n"+defaultPuzzle+"\n").want(t, 1,
		`a collection of puzzles cannot have a "# grey:" or "# code:" header`)
}

// With several solutions a code that the first one does not give is no
// proof of a mistake, and the report has to say so.
func TestCodeWithSeveralSolutions(t *testing.T) {
	r := solveFile(t, "# grey: r1c1-c5\n# code: 00000\n"+defaultPuzzle, "-unique")
	r.want(t, 1, "give E4D13 in the first of several solutions, but the header claims the announced code is 00000, which another")
	if r.lines("warning: solution is not unique") != 1 {
		t.Error(r.out)
	}
	// a samurai with a single clue: all cells differ but that one, which
	// is the same in every solution
	raster := regexp.MustCompile(`#.*\n`).ReplaceAllString(puzzleText(t, "samurai_generated.txt"), "")
	raster = "5" + regexp.MustCompile(`\d`).ReplaceAllString(raster, ".")[1:]
	r = solveFile(t, "# grey: r1c1-c2\n# code: 50\n"+raster, "-unique")
	r.want(t, 1, " in the first of several solutions, but the header claims the announced code is 50, which another")
	r = solveFile(t, "# grey: r1c1-c1\n# code: 0\n"+raster, "-unique")
	r.want(t, 1, "give 5, but the header claims the announced code is 0\n")
	if r.lines("the grey cells are the same in every solution") != 1 {
		t.Error(r.out)
	}
}

// A clue among the grey cells made the comparison force a second value
// into its cell, which broke the board and lost the answer.
func TestClueAmongGreyCells(t *testing.T) {
	v := gridVariant(9)
	v.grey = []int{0, 1}
	g := v.newBoard()
	v.assign(g, 0, 0)
	v.assign(g, 1, 1)
	sol := *g
	if !v.solve(&sol) {
		t.Fatal("no solution")
	}
	if !v.greyPinned(g, &sol) {
		t.Error("two clues are the same in every solution")
	}
	w := alfadokuVariant()
	w.grey = []int{0, 1}
	wg := w.newBoard()
	w.assign(wg, 0, 0)
	w.assign(wg, 1, 1)
	if !w.greyPinned(wg, wg) {
		t.Error("two clues are the same in every solution (wide core)")
	}
}

func TestLetterFormatBlocks(t *testing.T) {
	b, err := parse(defaultPuzzle)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for r := range 16 {
		for c := range 16 {
			ch := byte(' ')
			if v := b.grid[r*16+c]; v != empty {
				ch = 'a' + v
			}
			fmt.Fprintf(&sb, "| %c ", ch)
		}
		sb.WriteString("|\n")
	}
	grid := sb.String()
	r := solveFile(t, grid+"\n"+b.Compact()+"\n"+grid)
	r.want(t, 0, "")
	if r.lines("solved in") != 3 {
		t.Error(r.out)
	}
	_, short, _ := strings.Cut(grid, "\n")
	r = solveFile(t, grid+"\n"+short+"\n"+grid)
	r.want(t, 1, "p.txt #2: expected 256 (hexadoku) cells, got 240")
	// a title does not switch to that format
	r = solveFile(t, "Top\n"+b.Compact())
	r.want(t, 0, "")
	if r.lines("solved in") != 1 {
		t.Error(r.out)
	}
}

func TestCompactKeepsNoSolutionOffStdout(t *testing.T) {
	// the first row leaves no value for its last cell
	nosol := "12345678.\n........9\n" + strings.Repeat(".........\n", 7)
	r := solveFile(t, nosol, "-compact")
	r.want(t, 1, "p.txt: no solution (")
	if r.out != "" {
		t.Error(r.out)
	}
	r = solveFile(t, nosol)
	r.want(t, 1, "")
	if r.lines("no solution (") != 1 {
		t.Error(r.out)
	}
	line := "12345678.........9" + strings.Repeat(".", 63)
	wide := "# variant: alfadoku\nABCDEFGHIJKLMNOPQRSTUVWX.\n" + strings.Repeat(".", 24) + "Y\n" +
		strings.Repeat(strings.Repeat(".", 25)+"\n", 23)
	for _, text := range []string{line + "\n" + line + "\n", wide} {
		r = solveFile(t, text, "-compact")
		r.want(t, 1, "no solution")
		if r.out != "" {
			t.Error(r.out)
		}
	}
}

func TestTimeLimit(t *testing.T) {
	// the proof takes some 20 s, the first solution half of that
	r := solveFile(t, puzzleText(t, "elektor/2011-07_08.txt"), "-unique", "-timeout", "1", "-compact")
	r.want(t, 3, "p.txt: no solution found within the time limit of 1s (")
	if r.out != "" {
		t.Error(r.out)
	}
	// a second puzzle has a limit of its own, and the limit is no failure
	samurai := puzzleText(t, "samurai_generated.txt")
	r = solveFile(t, "# variant: hexamurai-plus\n"+puzzleText(t, "elektor/2011-07_08.txt")+"\n# variant: samurai\n"+samurai,
		"-timeout", "1")
	r.want(t, 3, "")
	if r.lines("no solution found within the time limit of 1s (") != 1 || r.lines("solved in") != 1 {
		t.Error(r.out)
	}
	call(t, "-timeout", "60", "-unique").want(t, 0, "")
	call(t, "-timeout", "-1").want(t, 2, "-timeout must not be negative")
	call(t, "-timeout", "99999999999999").want(t, 0, "")
}

// The first solution of the Hexamurai of 2011 is found at once if its
// digits are exchanged in this way, but the proof that there is no other one
// takes seconds.
func TestTimeLimitDuringTheProof(t *testing.T) {
	text := regexp.MustCompile(`#.*\n`).ReplaceAllString(puzzleText(t, "elektor/2011-07_08.txt"), "")
	var exchange []string
	for i, ch := range "C017A6F2BE95D843" {
		exchange = append(exchange, string("0123456789ABCDEF"[i]), string(ch))
	}
	text = strings.NewReplacer(exchange...).Replace(text)
	const limit = "time limit of 1s reached before the solution was proven unique"
	r := solveFile(t, text, "-unique", "-timeout", "1", "-compact")
	r.want(t, 3, "p.txt: "+limit+"\n")
	if strings.Count(r.out, "\n") != 32 {
		t.Error(r.out)
	}
	// nobody knows whether another solution exists
	r = solveFile(t, "# grey: r1c9-c11\n# code: 000\n"+text, "-unique", "-timeout", "1")
	r.want(t, 1, " in the first solution found, but the header claims the announced code is 000, which another solution may give\n")
	if r.lines(limit) != 1 || r.lines("solution is unique") != 0 {
		t.Error(r.out)
	}
}

func TestTimeLimitOfTheProof(t *testing.T) {
	defer func() { timeLimit = 0; startClock() }()
	timeLimit = time.Hour
	b, err := parse(defaultPuzzle)
	if err != nil {
		t.Fatal(err)
	}
	startClock()
	deadline = time.Now()
	if work := *b; solve(&work) || !timeUp {
		t.Error("solved after the deadline")
	}
	startClock()
	if work := *b; !solve(&work) || timeUp {
		t.Error("not solved within an hour")
	}
}

// An option that has no effect is not passed over in silence.
func TestIgnoredOptions(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"-gen 9 -count 0 -bench 3", "-bench is ignored: -gen solves no puzzles\n"},
		{"-gen 9 -count 0 -unique -timeout 5 -compact", "-compact is ignored: -gen solves no puzzles\n" +
			"-timeout is ignored: -gen solves no puzzles\n-unique is ignored: -gen solves no puzzles\n"},
		{"-gen 9 -count 0 p.txt", "the puzzle files are ignored: -gen solves no puzzles\n"},
		{"-tries 5 -seed 1 -count 2", "-count is ignored without -gen\n-seed is ignored without -gen\n-tries is ignored without -gen\n"},
		{"-compact -bench 3", "-bench is ignored: -compact prints only the solutions\n"},
		{"-gen 9 -count 0 -seed 1 -tries 3 -timeout 0", ""},
		{"-bench 3 -unique -timeout 60", ""},
	} {
		if r := call(t, strings.Fields(tc.args)...); r.code != 0 || r.err != tc.want {
			t.Errorf("%s: exit code %d, standard error\n%s", tc.args, r.code, r.err)
		}
	}
}

// Messages about a layout count the rows of the grid, not the lines of the
// file, and say so. Huge numbers do not wrap around to valid ones.
func TestPositions(t *testing.T) {
	samurai := puzzleText(t, "samurai_generated.txt")
	samurai = samurai[strings.LastIndex(samurai, "#"):]
	samurai = samurai[strings.Index(samurai, "\n")+1:]
	head := "# variant: samurai\n#\n#\n"
	solveFile(t, head+"11"+samurai[2:]).want(t, 1, "conflicting clue 1 at grid row 1, column 2")
	wide := puzzleText(t, "elektor/2008-07_08.txt")
	solveFile(t, replaced(t, wide, "\n.1I6", "\n.1i6")).want(t, 1, "character 'i' at grid row 2, column 3 is not one of")
	for _, cells := range []string{"r18446744073709551617c1-c2", "c1r1-r18446744073709551618", "r1c99999999999999999999-c2"} {
		solveFile(t, "# grey: "+cells+"\n"+defaultPuzzle).want(t, 1, "the grey range "+cells+" is not inside the 16x16 raster")
	}
}

// Output that cannot be written is no success.
func TestOutputError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readonly")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-compact"}, {"-gen", "9", "-count", "1"}} {
		file, err := os.Open(path) // for reading only
		if runtime.GOOS != "windows" {
			file, err = os.OpenFile("/dev/full", os.O_WRONLY, 0)
		}
		if err != nil {
			t.Skip(err)
		}
		cmd := exec.Command(os.Args[0], args...)
		cmd.Env = append(os.Environ(), "HEXADOKU_TEST_CLI=1")
		cmd.Stdout = file
		var errOut strings.Builder
		cmd.Stderr = &errOut
		_ = cmd.Run()
		file.Close()
		if code := cmd.ProcessState.ExitCode(); code != 1 || !strings.HasPrefix(errOut.String(), "cannot write the output: ") {
			t.Errorf("%v: exit code %d, %s", args, code, errOut.String())
		}
	}
}

func TestOptions(t *testing.T) {
	for _, tries := range []string{"0", "-3"} {
		call(t, "-gen", "9", "-count", "1", "-tries", tries).want(t, 2, "-tries must be at least 1\n")
	}
	call(t, "-gen", "samurai", "-count", "0", "-tries", "50").want(t, 0, "-tries is ignored")
	call(t, "-gen", "samurai", "-count", "0").want(t, 0, "")
	call(t, "-h").want(t, 0, "9, 16, samurai, hexa-samurai, hexamurai, penta or hexadocube")
}
