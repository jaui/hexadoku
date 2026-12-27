package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for the tools hexextract calls.
// HEXEXTRACT_FAKE says how they behave.
func TestMain(m *testing.M) {
	mode, args := os.Getenv("HEXEXTRACT_FAKE"), os.Args[1:]
	switch {
	case mode == "":
		os.Exit(m.Run())
	case slices.Contains(args, "-bbox"): // pdftotext
		page := `<page width="1" height="1"><word xMin="1" yMin="1" xMax="2" yMax="2">Hexadoku</word></page>`
		if err := os.WriteFile(args[len(args)-1], []byte(page), 0o644); err != nil {
			os.Exit(1)
		}
	case slices.Contains(args, "-png"): // pdftoppm
		fmt.Println("cannot render")
		os.Exit(1)
	case mode == "crash":
		os.Exit(2)
	case mode == "hang" && len(args) > 1:
		time.Sleep(time.Minute)
	case slices.Contains(args, "-compact"):
		fmt.Print(strings.Repeat("0123456789ABCDEF\n", 16))
	case mode == "unique":
		fmt.Println("solution is unique")
	case mode == "count": // by the number of clues
		data, err := os.ReadFile(args[len(args)-1])
		if err != nil {
			os.Exit(1)
		}
		switch clues := 256 - strings.Count(string(data), "."); {
		case strings.HasPrefix(string(data), "C"):
			fmt.Println("no solution")
			os.Exit(1)
		case clues < 112:
			fmt.Println("solved in 1ms\nwarning: solution is not unique")
		default:
			fmt.Println("solved in 1ms\nsolution is unique")
		}
	}
	os.Exit(0)
}

// a complete valid grid
func solution() string {
	const digits = "0123456789ABCDEF"
	var sb strings.Builder
	for r := range 16 {
		for c := range 16 {
			sb.WriteByte(digits[(c+4*(r%4)+r/4)%16])
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

const (
	maskHead = "# clue mask of the Elektor %s Hexadoku (PDF page %d), 112 clues\n"
	ocrHead  = "# Elektor Hexadoku %s, digits read by tesseract OCR (PDF page %d), 256 cells\n"
	solHead  = "# solution of the previous issue's Hexadoku, printed in Elektor %s (PDF page %d)\n"
)

var maskGrid = strings.Repeat("#######.........\n", 16)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = string(data)
	}
	return files
}

// output returns what f prints.
func output(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	old := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = old }()
	f()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const builtPuzzle = "# Elektor Hexadoku 2012-05 (112 clues)\n# digits from 2012-06_prevsolution (OCR match 99% of 112 cells)\n"

func archive() map[string]string {
	return map[string]string{
		"2012-05_mask.txt":         fmt.Sprintf(maskHead, "2012-05", 75) + maskGrid,
		"2012-06_prevsolution.txt": fmt.Sprintf(solHead, "2012-06", 76) + solution(),
		"2012-05.txt":              builtPuzzle + "old\n",
	}
}

func TestIssueKeys(t *testing.T) {
	for name, want := range map[string]string{
		"Elektornonlinear.ir2010-7_8.pdf":    "2010-07_08",
		"Elektornonlinear.ir2010-07_08.pdf":  "2010-07_08",
		"Elektor Electronics 2016-01,02.pdf": "2016-01_02",
		"Elektor 2012-05_scan.pdf":           "2012-05",
		"Elektor 2012-5.pdf":                 "2012-05",
		"some other.pdf":                     "some other",
	} {
		if got := issueKey(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	// a file of the archive keeps its old name
	dir := writeFiles(t, map[string]string{"2010-7_8.txt": "", "2010-7_8_mask.txt": "", "2010-09.txt": ""})
	for key, want := range map[string]string{"2010-07_08": "2010-7_8.txt", "2010-09": "2010-09.txt", "2010-10": "2010-10.txt"} {
		if got := filepath.Base(issueFile(dir, key, ".txt")); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
}

func TestChainNeedsAWorkingSolver(t *testing.T) {
	t.Setenv("HEXEXTRACT_FAKE", "crash")
	for _, path := range []string{"no such solver.exe", os.Args[0]} {
		dir := writeFiles(t, archive())
		if err := chain(dir, path); err == nil {
			t.Errorf("%s: no error", path)
		}
		if got := readFiles(t, dir); !maps.Equal(got, archive()) {
			t.Errorf("%s: the files have changed: %v", path, got)
		}
	}
}

func TestChainBuildsPuzzles(t *testing.T) {
	t.Setenv("HEXEXTRACT_FAKE", "unique")
	dir := writeFiles(t, archive())
	if err := chain(dir, os.Args[0]); err != nil {
		t.Fatal(err)
	}
	got := readFiles(t, dir)["2012-05.txt"]
	if !chainBuilt(got) || !strings.Contains(got, "(112 clues)") || !strings.Contains(got, "2012-06_prevsolution") {
		t.Error(got)
	}
}

// A timeout says nothing about the puzzle.
func TestChainKeepsPuzzleOnTimeout(t *testing.T) {
	t.Setenv("HEXEXTRACT_FAKE", "hang")
	defer func(d time.Duration) { solverTimeout = d }(solverTimeout)
	solverTimeout = 300 * time.Millisecond
	dir := writeFiles(t, archive())
	out := output(t, func() {
		if err := chain(dir, os.Args[0]); err != nil {
			t.Error(err)
		}
	})
	if got := readFiles(t, dir); !maps.Equal(got, archive()) || !strings.Contains(out, "keep 2012-05: 2012-06_prevsolution") {
		t.Error(out, got["2012-05.txt"])
	}
}

func TestChainKeepsOtherPuzzles(t *testing.T) {
	for name, text := range map[string]string{
		"transcribed":  "# Elektor Hexadoku 2012-05\n# read by eye from the scan\n" + solution(),
		"remark added": builtPuzzle + "# grey: r1c1-c5\n" + solution(),
		"bare grid":    solution(),
	} {
		for _, stale := range []bool{false, true} {
			files := archive()
			files["2012-05.txt"] = text
			if stale { // nothing to build the puzzle from
				delete(files, "2012-06_prevsolution.txt")
			}
			dir := writeFiles(t, files)
			if err := chain(dir, ""); err != nil {
				t.Fatal(err)
			}
			if got := readFiles(t, dir)["2012-05.txt"]; got != text {
				t.Errorf("%s (stale %v) was replaced by:\n%s", name, stale, got)
			}
		}
	}
}

func TestChainCountsMissingClues(t *testing.T) {
	files := archive()
	files["2012-05_ocr.txt"] = fmt.Sprintf(ocrHead, "2012-05", 75) + solution()
	files["2012-06_prevsolution.txt"] = fmt.Sprintf(solHead, "2012-06", 76) + "...." + solution()[4:]
	dir := writeFiles(t, files)
	out := output(t, func() {
		if err := chain(dir, ""); err != nil {
			t.Error(err)
		}
	})
	got := readFiles(t, dir)["2012-05.txt"]
	if !strings.Contains(got, "(108 clues)") || !strings.Contains(got, "4 of the 112 printed clues missing") ||
		!strings.Contains(out, "ok   2012-05: 108 clues") {
		t.Error(out, got)
	}
}

// otherSolution is another complete valid grid.
func otherSolution() string {
	return strings.Map(func(r rune) rune {
		if i := strings.IndexRune("0123456789ABCDEF", r); i >= 0 {
			return rune("56789ABCDEF01234"[i])
		}
		return r
	}, solution())
}

// clues returns the cells of a grid that maskGrid leaves.
func clues(grid string) string {
	b := []byte(grid)
	for i, ch := range maskGrid {
		if ch == '.' {
			b[i] = '.'
		}
	}
	return string(b)
}

// Whatever is wrong with the files a puzzle was built from, it stays as it
// is, and so does a solution somebody has worked on.
func TestChainKeepsPuzzleInDoubt(t *testing.T) {
	fromSol := builtPuzzle + clues(solution())
	fromOCR := "# Elektor Hexadoku 2012-05 (112 clues)\n# digits from tesseract OCR only (no matching printed solution found)\n" + clues(solution())
	ocr := fmt.Sprintf(ocrHead, "2012-05", 75) + solution()
	sol := fmt.Sprintf(solHead, "2012-06", 76) + solution()
	const ocrFile, solFile = "2012-05_ocr.txt", "2012-06_prevsolution.txt"
	twoWrong := strings.Replace(sol, "\n01", "\n10", 1)
	for name, c := range map[string]struct {
		puzzle, ocr, sol string
		noSolver         bool
	}{
		"damaged OCR":                        {fromOCR, ocr[:len(ocr)-3], "", false},
		"damaged OCR, other solution":        {fromOCR, ocr[:len(ocr)-3], fmt.Sprintf(solHead, "2012-06", 76) + otherSolution(), false},
		"damaged solution, no solver":        {fromSol, "", sol[:len(sol)-3], true},
		"damaged solution, no solver, OCR":   {fromSol, ocr, sol[:len(sol)-3], true},
		"wrong digits, no solver":            {fromSol, ocr, twoWrong, true},
		"solution is gone":                   {fromSol, ocr, "", false},
		"both are gone":                      {fromSol, "", "", false},
		"clues are gone":                     {fromOCR, strings.Replace(strings.Replace(ocr, "\n01", "\n..", 1), "256 cells", "254 cells", 1), "", false},
		"nothing confirms the pairing":       {fromOCR, "", sol, false},
		"clue filled in by hand":             {strings.Replace(fromSol, "\n0123456.", "\n01234567", 1), ocr, sol, false},
		"comment in the damaged solution":    {fromSol, ocr, strings.Replace(sol, "\n01", "\n# my note\n.1", 1), false},
		"cell of the solution blank by hand": {fromSol, ocr, strings.Replace(sol, "\n01", "\n.1", 1), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HEXEXTRACT_FAKE", "unique")
			files := map[string]string{"2012-05_mask.txt": fmt.Sprintf(maskHead, "2012-05", 75) + maskGrid,
				"2012-05.txt": c.puzzle, ocrFile: c.ocr, solFile: c.sol}
			maps.DeleteFunc(files, func(_, text string) bool { return text == "" })
			dir, path := writeFiles(t, files), os.Args[0]
			if c.noSolver {
				path = ""
			}
			out := output(t, func() {
				if err := chain(dir, path); err != nil {
					t.Error(err)
				}
			})
			got := readFiles(t, dir)
			if strings.Contains(c.sol, "\n.1") || strings.Contains(c.sol, "note") {
				// the solution is usable all the same, the fake solver
				// has a grid of its own
				delete(got, "2012-05.txt")
				delete(files, "2012-05.txt")
			}
			if !maps.Equal(got, files) || !strings.Contains(out, "keep 2012-0") {
				t.Errorf("%s\n%v", out, got)
			}
		})
	}
}

// A puzzle that solves uniquely with the digits of a solution may still
// belong to another one.
func TestChainRejectsWrongSolution(t *testing.T) {
	mask := func(key string) string { return fmt.Sprintf(maskHead, key, 75) + maskGrid }
	sol := func(key, grid string) string { return fmt.Sprintf(solHead, key, 76) + grid }
	ocr := func(key string) string { return fmt.Sprintf(ocrHead, key, 75) + solution() }
	for name, c := range map[string]struct {
		files map[string]string
		want  string // in 2012-05.txt, "" if there is none
	}{
		"the OCR contradicts it": {map[string]string{"2012-05_mask.txt": mask("2012-05"), "2012-05_ocr.txt": ocr("2012-05"),
			"2012-06_prevsolution.txt": sol("2012-06", otherSolution())}, "tesseract OCR only"},
		"it belongs to another puzzle": {map[string]string{"2012-05_mask.txt": mask("2012-05"), "2012-04_mask.txt": mask("2012-04"),
			"2012-04_ocr.txt": ocr("2012-04"), "2012-06_prevsolution.txt": sol("2012-06", solution())}, ""},
		"two of them fit": {map[string]string{"2012-05_mask.txt": mask("2012-05"), "2012-06_prevsolution.txt": sol("2012-06", solution()),
			"2012-07_08_prevsolution.txt": sol("2012-07_08", otherSolution())}, ""},
		"it is the right one": {map[string]string{"2012-05_mask.txt": mask("2012-05"), "2012-05_ocr.txt": ocr("2012-05"),
			"2012-06_prevsolution.txt": sol("2012-06", solution()), "2012-07_08_prevsolution.txt": sol("2012-07_08", otherSolution())}, "2012-06_prevsolution (OCR match 100% of 112 cells)"},
	} {
		t.Setenv("HEXEXTRACT_FAKE", "unique")
		dir := writeFiles(t, c.files)
		out := output(t, func() {
			if err := chain(dir, os.Args[0]); err != nil {
				t.Error(err)
			}
		})
		if got, exists := readFiles(t, dir)["2012-05.txt"]; exists != (c.want != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %s\n%s", name, out, got)
		}
	}
}

// chain never replaces a puzzle by a worse one, whatever is the reason, and
// it says how to have that all the same.
func TestChainKeepsBetterPuzzle(t *testing.T) {
	const ocrNote = "# digits from tesseract OCR only (no matching printed solution found)\n"
	head := func(n int) string { return fmt.Sprintf("# Elektor Hexadoku 2012-05 (%d clues)\n", n) }
	fromSol := builtPuzzle + clues(solution())
	fromOCR := head(112) + ocrNote + clues(solution())
	mask := fmt.Sprintf(maskHead, "2012-05", 75) + maskGrid
	ocr := fmt.Sprintf(ocrHead, "2012-05", 75) + solution()
	sol := fmt.Sprintf(solHead, "2012-06", 76) + solution()
	other := fmt.Sprintf(solHead, "2012-06", 76) + otherSolution()
	// maskWith returns a mask that was detected with other cells
	maskWith := func(old, new string, n, clues int) string {
		return strings.Replace(strings.Replace(mask, old, new, n), "112 clues", fmt.Sprintf("%d clues", clues), 1)
	}
	oneMore := head(113) + strings.Replace(ocrNote+clues(solution()), "\n0123456.", "\n01234567", 1)
	// 0 and 7 mistaken for each other
	swapped := strings.NewReplacer("0", "7", "7", "0").Replace(solution())
	otherOCR := ocr[:len(ocr)-272] + swapped
	oneLess := "\n.######.........\n"
	for name, c := range map[string]struct {
		puzzle, mask, ocr, sol string
		noSolver               bool
		want                   string // the reason; "" if the puzzle is replaced
	}{
		"the OCR contradicts itself":            {fromOCR, mask, strings.Replace(ocr, "\n012", "\n112", 1), "", false, "no solution"},
		"the OCR contradicts itself, no solver": {fromOCR, mask, strings.Replace(ocr, "\n012", "\n112", 1), "", true, "no solution"},
		"the OCR has no solution":               {fromOCR, mask, strings.Replace(ocr, "\n01234567", "\nC1234567", 1), "", false, "no solution"},
		"the OCR has another digit":             {fromOCR, mask, otherOCR, "", false, "only the OCR"},
		"the OCR has another digit, no solver":  {fromOCR, mask, otherOCR, "", true, "no solver"},
		"clues are gone from the mask":          {fromSol, maskWith("\n#######.........\n", oneLess, 1, 111), ocr, sol, false, "lose 1 of its clues"},
		"clue gone, still unique":               {oneMore, mask, ocr, "", false, "lose 1 of its clues"},
		"mask by hand, no longer unique":        {fromSol, strings.Replace(mask, "\n#######.........\n", oneLess, 1), ocr, sol, false, "more than one solution"},
		"mask by hand, no solver":               {fromSol, strings.Replace(mask, "\n#######.........\n", oneLess, 1), ocr, sol, true, "no solver"},
		"mask of a solution":                    {fromSol, maskWith(".", "#", -1, 256), ocr, sol, false, "256 clues"},
		"OCR and solution of another puzzle":    {fromSol, mask, fmt.Sprintf(ocrHead, "2012-05", 75) + otherSolution(), other, false, "contradict 2012-06_prevsolution"},
		"written in another form":               {strings.Replace(fromSol, "\n0123", "\n0 1 2 3 ", 1), mask, ocr, other, false, "not built by -chain"},

		"mask by hand":                       {oneMore, "# checked by eye\n" + mask, ocr, "", false, ""},
		"more clues":                         {fromSol, maskWith("\n#######.", "\n########", 1, 113), ocr, sol, false, ""},
		"the OCR was wrong":                  {fromOCR, mask, ocr, sol[:len(sol)-272] + swapped, false, ""},
		"was from an unconfirmed one":        {strings.Replace(fromSol, "OCR match 99%", "OCR match 6%", 1), mask, fmt.Sprintf(ocrHead, "2012-05", 75) + otherSolution(), other, false, ""},
		"had no solution":                    {strings.Replace(fromOCR, "\n012", "\n112", 1), mask, ocr, "", false, ""},
		"had no solution, but one clue more": {strings.Replace(oneMore, "\n012", "\n112", 1), mask, ocr, "", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HEXEXTRACT_FAKE", "count")
			files := map[string]string{"2012-05.txt": c.puzzle, "2012-05_mask.txt": c.mask, "2012-05_ocr.txt": c.ocr, "2012-06_prevsolution.txt": c.sol}
			maps.DeleteFunc(files, func(_, text string) bool { return text == "" })
			dir, path := writeFiles(t, files), os.Args[0]
			if c.noSolver {
				path = ""
			}
			out := output(t, func() {
				if err := chain(dir, path); err != nil {
					t.Error(err)
				}
			})
			got := readFiles(t, dir)
			if kept := got["2012-05.txt"] == c.puzzle; kept != (c.want != "") || !strings.Contains(out, c.want) {
				t.Errorf("%s\n%s", out, got["2012-05.txt"])
			}
			if name == "mask by hand" && !strings.Contains(out, "112 clues, 113 before") {
				t.Error(out)
			}
			if len(got) != len(files) {
				t.Error("files left behind:", slices.Sorted(maps.Keys(got)))
			}
			if c.want == "" || strings.Contains(out, "not built by -chain") {
				return
			}
			if !strings.Contains(out, "delete 2012-05.txt") {
				t.Error(out)
			}
		})
	}
}

// An interrupted run must not leave half a file behind, so the old one is
// not written to: a second name for it still shows the old text.
func TestFilesAreReplacedAsAWhole(t *testing.T) {
	t.Setenv("HEXEXTRACT_FAKE", "unique")
	dir := writeFiles(t, archive())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Link(filepath.Join(dir, "2012-05.txt"), link); err != nil {
		t.Skip(err)
	}
	if err := chain(dir, os.Args[0]); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(link); err != nil || string(data) != archive()["2012-05.txt"] {
		t.Errorf("%v: %s", err, data)
	}
	if got := readFiles(t, dir); len(got) != 3 || !chainBuilt(got["2012-05.txt"]) || got["2012-05.txt"] == archive()["2012-05.txt"] {
		t.Error(got)
	}
	// a file that cannot be replaced leaves nothing behind either
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "a"), "text"); err == nil {
		t.Error("no error")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Error(err, entries)
	}
}

func TestChainReportsIgnoredFiles(t *testing.T) {
	files := archive()
	files["2012-05_mask.txt"] = strings.Replace(files["2012-05_mask.txt"], "#######.\n", "#######\n", 1)[:300]
	files["2012-05__prevsolution.txt"] = "x"
	dir := writeFiles(t, files)
	out := output(t, func() {
		if err := chain(dir, ""); err != nil {
			t.Error(err)
		}
	})
	for _, want := range []string{"ignored 2012-05_mask.txt: ", "ignored 2012-05__prevsolution.txt: ", "2 files ignored"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// Digits of one page must not end up in the mask of another.
func TestWriteResults(t *testing.T) {
	mask := fmt.Sprintf(maskHead, "2012-05", 75) + maskGrid
	byHand := fmt.Sprintf(ocrHead, "2012-05", 60) + "# checked by eye\n" + solution()
	for _, c := range []struct {
		name, ocr string
		kept      bool
	}{
		{"other page", fmt.Sprintf(ocrHead, "2012-05", 60) + solution(), false},
		{"same page", fmt.Sprintf(ocrHead, "2012-05", 75) + solution(), true},
		{"edited by hand", byHand, true},
	} {
		dir := writeFiles(t, map[string]string{"2012-05_mask.txt": fmt.Sprintf(maskHead, "2012-05", 60) + maskGrid,
			"2012-05_ocr.txt": c.ocr, "2012-05.txt": "puzzle"})
		if err := writeResults(dir, "2012-05", 75, map[string]string{"_mask.txt": mask}); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"2012-05_mask.txt": mask, "2012-05.txt": "puzzle"}
		if c.kept {
			want["2012-05_ocr.txt"] = c.ocr
		}
		if got := readFiles(t, dir); !maps.Equal(got, want) {
			t.Errorf("%s: %v", c.name, slices.Sorted(maps.Keys(got)))
		}
	}
	// new digits do not replace the edited ones either
	dir := writeFiles(t, map[string]string{"2012-05_ocr.txt": byHand})
	if err := writeResults(dir, "2012-05", 75, map[string]string{"_ocr.txt": "new"}); err != nil {
		t.Fatal(err)
	}
	if got := readFiles(t, dir)["2012-05_ocr.txt"]; got != byHand {
		t.Error(got)
	}
}

func TestRenderErrorIsReported(t *testing.T) {
	t.Setenv("HEXEXTRACT_FAKE", "tools")
	dir := t.TempDir()
	exe := os.Args[0]
	err := processPDF("Elektor 2012-05.pdf", dir, exe, exe, "", 150, false)
	if err == nil || !strings.Contains(err.Error(), "render") {
		t.Error(err)
	}
	if got := readFiles(t, dir); len(got) != 0 {
		t.Error(got)
	}
	if err := exportCells("Elektor 2012-05.pdf", 1, exe, exe, dir, 300); err == nil || !strings.Contains(err.Error(), "render") {
		t.Error(err)
	}
	if err := exportCrops("Elektor 2012-05.pdf", -1, exe, exe, dir, 300, 4); err == nil || !strings.Contains(err.Error(), "render") {
		t.Error(err)
	}
}

func TestPageOutsideThePDF(t *testing.T) {
	t.Setenv("HEXEXTRACT_FAKE", "tools")
	exe := os.Args[0]
	defer func() { forcePage = 0 }()
	forcePage = 2
	for name, err := range map[string]error{
		"-page":  processPDF("Elektor 2012-05.pdf", t.TempDir(), exe, exe, "", 150, false),
		"-cells": exportCells("Elektor 2012-05.pdf", 2, exe, exe, t.TempDir(), 300),
		"-crops": exportCrops("Elektor 2012-05.pdf", 2, exe, exe, t.TempDir(), 300, 4),
	} {
		if err == nil || !strings.Contains(err.Error(), "page 2 does not exist, the PDF has 1 pages") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every row of the grid is in one of the bands, whatever their number.
// Tesseract reads clues with empty cells between them as one word.
func TestColumnsOfAWord(t *testing.T) {
	var vg []float64
	for i := 0; i <= 16; i++ {
		vg = append(vg, float64(100+20*i))
	}
	// the start of a row in issue 2015-11_12: 5.BE.84..F
	ink := [16]bool{0: true, 2: true, 3: true, 5: true, 6: true, 9: true}
	for _, tc := range []struct {
		text        string
		left, width float64
		want        []int
	}{
		{"5BE84", 105, 130, []int{0, 2, 3, 5, 6}},
		{"F", 285, 10, []int{9}},
		{"BE", 145, 30, []int{2, 3}},
		{"5BE8", 105, 130, []int{1, 2, 4, 5}}, // one was not read: spread evenly
		{"84", 90, 20, []int{-1, 0}},          // begins left of the grid
	} {
		if got := columnsOf(tc.text, tc.left, tc.width, vg, &ink); !slices.Equal(got, tc.want) {
			t.Errorf("%s: columns %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestCropBands(t *testing.T) {
	bm := &bitmap{w: 170, h: 170, lum: make([]uint8, 170*170)}
	var lines []float64
	for i := range 17 {
		lines = append(lines, float64(5+10*i))
	}
	for bands := 1; bands <= 16; bands++ {
		dir := t.TempDir()
		if err := writeCrop(&detection{bm: bm, vg: lines, hg: lines}, filepath.Join(dir, "g.png"), bands); err != nil {
			t.Fatal(err)
		}
		height := 0
		for name := range readFiles(t, dir) {
			crop, err := loadBitmap(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			height += crop.h - 7 // the margins
		}
		if height != 160 {
			t.Errorf("%d bands show %d of 160 pixel rows", bands, height)
		}
	}
}
