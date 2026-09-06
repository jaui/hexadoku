// alphaextract reads one of the two wide Elektor puzzles out of the text
// layer of a PDF page: the Alphanumski of 7-8/2007 (36x36 over 0-9 and
// A-Z) and the AlphaSudoku of 7-8/2008 (25x25 over 1-9 and A-P).
//
// Like the Hexamurai pages, these carry every clue as a real text glyph,
// so the transcription is exact instead of read off a scan. The lattice
// fitting is shared with cmd/muraiextract in internal/pdftext.
//
// The Alphanumski is printed across a double page, eighteen columns on
// each side, so it needs two pages that are fitted separately and joined
// left to right:
//
//	alphaextract.exe -variant alphanumski -page 140 -page2 141 ^
//	                 -o puzzles\elektor\2007-07_08.txt ^
//	                 elektor_pdfs\Elektornonlinear.ir2007-07_08.pdf
//	alphaextract.exe -variant alphasudoku -page 118 ^
//	                 -o puzzles\elektor\2008-07_08.txt ^
//	                 elektor_pdfs\Elektornonlinear.ir2008-07_08.pdf
//
// Glyphs are accepted by shape only - any digit or capital letter - and
// never checked against the alphabet of the puzzle. Over-accepting is
// harmless, because a character that is not on the fitted lattice is
// dropped as running text anyway, while a character that *is* on the
// lattice and outside the alphabet is a real finding: the solver reports
// it by name when it parses the file, which is where that knowledge
// belongs.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hexadoku/internal/pdftext"
)

type spec struct {
	title   string // how the magazine spells it
	variant string // the "# variant:" name the solver knows
	n       int    // grid side
	// columns printed on each page, in printing order. A puzzle that
	// spans a double page need not be halved evenly: the Alphanumski is
	// 18 + 18, but the Alfadoku is 16 + 9.
	cols     []int
	minClues int // a sanity floor per page
}

var specs = map[string]spec{
	"alphanumski": {"Alphanumski", "alphanumski", 36, []int{18, 18}, 150},
	"alphasudoku": {"AlphaSudoku", "alphasudoku", 25, []int{25}, 150},
	"alfadoku":    {"Alfadoku", "alfadoku", 25, []int{16, 9}, 80},
}

func main() {
	pdftotext := flag.String("pdftotext", "pdftotext", "path to poppler's pdftotext")
	variant := flag.String("variant", "", "alphanumski, alphasudoku or alfadoku")
	page := flag.Int("page", 0, "page holding the puzzle, or its left half")
	page2 := flag.Int("page2", 0, "page holding the right half, for a puzzle across a double page")
	out := flag.String("o", "", "write the puzzle here (default: stdout)")
	verbose := flag.Bool("v", false, "report the fitted lattices")
	flag.Parse()

	sp, ok := specs[strings.ToLower(*variant)]
	if flag.NArg() != 1 || *page == 0 || !ok {
		fmt.Fprintln(os.Stderr, "usage: alphaextract -variant alphanumski|alphasudoku|alfadoku -page N [options] file.pdf")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if err := run(*pdftotext, flag.Arg(0), sp, *page, *page2, *out, *verbose); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(pdftotext, path string, sp spec, page, page2 int, out string, verbose bool) error {
	pages := []int{page}
	if page2 != 0 {
		pages = append(pages, page2)
	}
	if len(pages) != len(sp.cols) {
		return fmt.Errorf("%s is printed on %d page(s), %d given", sp.title, len(sp.cols), len(pages))
	}
	total := 0
	for _, c := range sp.cols {
		total += c
	}
	if total != sp.n {
		return fmt.Errorf("%s: the pages hold %d columns, the grid is %d wide", sp.title, total, sp.n)
	}

	// one grid per page, sp.n rows by that page's share of the columns
	halves := make([][][]byte, len(pages))
	clues := 0
	for i, p := range pages {
		h, n, err := readPage(pdftotext, path, p, sp, sp.cols[i], verbose)
		if err != nil {
			return fmt.Errorf("page %d: %v", p, err)
		}
		halves[i], clues = h, clues+n
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Elektor %s from %s p. %s, %d clues\n",
		sp.title, filepath.Base(path), pageList(pages), clues)
	fmt.Fprintf(&sb, "# read from the PDF text layer by cmd/alphaextract (exact, not OCR)\n")
	fmt.Fprintf(&sb, "# variant: %s\n", sp.variant)
	for r := 0; r < sp.n; r++ {
		for _, h := range halves {
			sb.Write(h[r])
		}
		sb.WriteByte('\n')
	}

	if out == "" {
		fmt.Print(sb.String())
		return nil
	}
	return os.WriteFile(out, []byte(sb.String()), 0o644)
}

func pageList(pages []int) string {
	s := make([]string, len(pages))
	for i, p := range pages {
		s[i] = fmt.Sprint(p)
	}
	return strings.Join(s, "-")
}

// readPage returns the sp.n x cols block of characters printed on one
// page, and how many of them are clues.
func readPage(pdftotext, path string, page int, sp spec, cols int, verbose bool) ([][]byte, int, error) {
	grid, clues, err := pdftext.ReadBlock(pdftotext, path, page, sp.n, cols, 0, pdftext.IsAlnum, verbose)
	if err != nil {
		return nil, 0, err
	}
	if clues < sp.minClues {
		return nil, 0, fmt.Errorf("only %d clues on the page - is this the puzzle page?", clues)
	}
	return grid, clues, nil
}
