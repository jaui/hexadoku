package pdftext

import (
	"fmt"
	"os"
	"strings"
)

// ReadBlock reads the rows x cols block of glyphs printed on one page:
// every single-character word accept admits is placed on the lattice
// fitted through all of them, and the densest window of that lattice is
// the puzzle - anything outside it is running text that happened to line
// up. The result holds '.' for an empty cell and the character otherwise;
// clues is how many characters were placed.
//
// margin is how many rows and columns of the block are known to be empty
// on every side. The wide puzzles have none, and their block is anchored
// on the outermost glyphs. The hexadocube prints the border ring of every
// face empty - those cells lie on a cube edge - so its glyphs fill only
// the interior, and the block is the densest interior window plus one
// ring around it; anchoring on the glyphs alone would put the block one
// row and one column too far in, and every box boundary with it.
//
// This is the whole of what cmd/alphaextract and cmd/cubeextract share:
// a puzzle printed across a double page is one such block per page,
// joined afterwards by the caller, who knows where each block lands.
func ReadBlock(pdftotext, path string, page, rows, cols, margin int, accept func(byte) bool, verbose bool) ([][]byte, int, error) {
	glyphs, err := ReadGlyphs(pdftotext, path, page, accept)
	if err != nil {
		return nil, 0, err
	}
	if len(glyphs) < 8 {
		return nil, 0, fmt.Errorf("only %d candidate glyphs - is this the puzzle page?", len(glyphs))
	}

	xs := make([]float64, len(glyphs))
	ys := make([]float64, len(glyphs))
	for i, g := range glyphs {
		xs[i], ys[i] = g.X, g.Y
	}
	ox, px, err := FitAxis(xs)
	if err != nil {
		return nil, 0, fmt.Errorf("column lattice: %v", err)
	}
	oy, py, err := FitAxis(ys)
	if err != nil {
		return nil, 0, fmt.Errorf("row lattice: %v", err)
	}
	if verbose {
		fmt.Fprintf(os.Stderr, "page %d lattice: columns at %.2f + k*%.3f, rows at %.2f + k*%.3f\n",
			page, ox, px, oy, py)
	}

	// index every glyph; anything off the lattice is running text
	var onLattice []Glyph
	var rowIdx, colIdx []int
	for _, g := range glyphs {
		c, okc := Index(g.X, ox, px)
		r, okr := Index(g.Y, oy, py)
		if !okc || !okr {
			if verbose {
				fmt.Fprintf(os.Stderr, "page %d: dropped %q at %.2f,%.2f (off the lattice)\n",
					page, g.Ch, g.X, g.Y)
			}
			continue
		}
		g.R, g.C = r, c
		onLattice = append(onLattice, g)
		rowIdx = append(rowIdx, r)
		colIdx = append(colIdx, c)
	}
	if len(onLattice) == 0 {
		return nil, 0, fmt.Errorf("no glyph sits on the fitted lattice")
	}

	// FitAxis anchors the lattice in the middle of the page, so half the
	// indices are negative; shift them to zero before looking for the
	// block, because Window counts lines from zero upwards.
	minR, minC := rowIdx[0], colIdx[0]
	for i := range onLattice {
		minR, minC = min(minR, rowIdx[i]), min(minC, colIdx[i])
	}
	for i := range onLattice {
		onLattice[i].R -= minR
		onLattice[i].C -= minC
		rowIdx[i], colIdx[i] = onLattice[i].R, onLattice[i].C
	}

	r0, r1 := Window(rowIdx, rows-2*margin)
	c0, c1 := Window(colIdx, cols-2*margin)
	r0, r1, c0, c1 = r0-margin, r1+margin, c0-margin, c1+margin

	grid := make([][]byte, rows)
	for r := range grid {
		grid[r] = []byte(strings.Repeat(".", cols))
	}
	clues := 0
	for _, g := range onLattice {
		if g.R < r0 || g.R > r1 || g.C < c0 || g.C > c1 {
			if verbose {
				fmt.Fprintf(os.Stderr, "page %d: dropped %q outside the block at row %d, column %d\n",
					page, g.Ch, g.R, g.C)
			}
			continue
		}
		r, c := g.R-r0, g.C-c0
		if grid[r][c] != '.' {
			return nil, 0, fmt.Errorf("two clues %q and %q land on row %d, column %d",
				grid[r][c], g.Ch, r+1, c+1)
		}
		grid[r][c] = g.Ch
		clues++
	}
	if verbose {
		fmt.Fprintf(os.Stderr, "page %d: %d clues in rows %d-%d, columns %d-%d\n",
			page, clues, r0, r1, c0, c1)
	}
	return grid, clues, nil
}

// IsAlnum admits every digit and capital letter - every character any of
// the puzzle alphabets can hold. Over-accepting is harmless, because a
// character off the lattice is dropped as running text anyway, while one
// on the lattice and outside the alphabet is a real finding: the solver
// reports it by name when it parses the file.
func IsAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z'
}

// IsHex admits the sixteen hexadoku characters.
func IsHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'F'
}
