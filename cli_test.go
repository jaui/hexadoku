// The binary as a user calls it: standard output, standard error and exit
// code for inputs that have once gone wrong. The Rust ports have the same
// tests in tests/cli.rs.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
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
	r.want(t, 1, "line 40 holds 15 cells, the raster has 16 there")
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

func TestOptions(t *testing.T) {
	for _, tries := range []string{"0", "-3"} {
		call(t, "-gen", "9", "-count", "1", "-tries", tries).want(t, 2, "-tries must be at least 1\n")
	}
	call(t, "-gen", "samurai", "-count", "0", "-tries", "50").want(t, 0, "-tries is ignored")
	call(t, "-gen", "samurai", "-count", "0").want(t, 0, "")
	call(t, "-h").want(t, 0, "9, 16, samurai, hexa-samurai, hexamurai, penta or hexadocube")
}
