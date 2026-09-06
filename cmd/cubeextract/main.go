// cubeextract reads the Hexadocube of Elektor 7-8/2010 out of the text
// layer of the Dutch edition (Elektuur 561, archive.org item
// elektuur-561-2010-7-8), which unlike the English scan is born-digital
// and carries every clue as a text glyph.
//
// The puzzle is printed as a fold-up template across the double page:
// faces 0 and 1 on the left page, faces 2 and 3 in the middle of the
// right page with face 4 above face 3 and face 5 below it - the very net
// cube.go folds. Each face is printed turned inside its square so that
// the characters read upright after folding, and the sheet has glue tabs
// and big yellow dice pips; none of that matters here. A cell is the cell
// at its position on the page, and the character comes from the text
// layer, so there is no 6/9 to get wrong. The border ring of every face
// is printed empty on purpose: those cells lie on a cube edge and belong
// to two faces at once.
//
//	cubeextract.exe -pdftotext <poppler>\pdftotext.exe -page 60 -page2 61 ^
//	                -o puzzles\elektor\2010-7_8.txt elektor_pdfs\Elektuur2010-07_08.pdf
//
// The output is the 64x48 raster hexadocubeVariant reads - the net four
// faces wide and three tall, blanks where the net has no face.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hexadoku/internal/pdftext"
)

const n = 16 // face side

// The net as cube.go prints it: (row, column) of each face in units of
// whole faces. Faces 0-3 wrap around the cube, 4 is its top, 5 its bottom.
var net = [][2]int{{1, 0}, {1, 1}, {1, 2}, {1, 3}, {0, 3}, {2, 3}}

// A page holds a block of the net: the left page the two faces of the
// middle row that lie on it, the right page a full column of three.
type pageBlock struct {
	rows, cols       int // in cells
	rasterR, rasterC int // where the block's top left lands on the raster
}

var blocks = []pageBlock{
	{n, 2 * n, n, 0},         // left page: faces 0, 1
	{3 * n, 2 * n, 0, 2 * n}, // right page: faces 2, 3 and, above and below face 3, faces 4 and 5
}

func main() {
	pdftotext := flag.String("pdftotext", "pdftotext", "path to poppler's pdftotext")
	page := flag.Int("page", 0, "left page of the spread")
	page2 := flag.Int("page2", 0, "right page of the spread")
	out := flag.String("o", "", "write the puzzle here (default: stdout)")
	verbose := flag.Bool("v", false, "report the fitted lattices")
	flag.Parse()
	if flag.NArg() != 1 || *page == 0 || *page2 == 0 {
		fmt.Fprintln(os.Stderr, "usage: cubeextract -page N -page2 M [options] file.pdf")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if err := run(*pdftotext, flag.Arg(0), []int{*page, *page2}, *out, *verbose); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(pdftotext, path string, pages []int, out string, verbose bool) error {
	width, height := 4*n, 3*n
	raster := make([][]byte, height)
	for r := range raster {
		raster[r] = []byte(strings.Repeat(" ", width))
		for c := 0; c < width; c++ {
			if onFace(r, c) {
				raster[r][c] = '.'
			}
		}
	}

	clues := 0
	for i, p := range pages {
		b := blocks[i]
		grid, nclues, err := pdftext.ReadBlock(pdftotext, path, p, b.rows, b.cols, 1, pdftext.IsHex, verbose)
		if err != nil {
			return fmt.Errorf("page %d: %v", p, err)
		}
		for r := 0; r < b.rows; r++ {
			for c := 0; c < b.cols; c++ {
				ch := grid[r][c]
				if ch == '.' {
					continue
				}
				R, C := b.rasterR+r, b.rasterC+c
				if !onFace(R, C) {
					return fmt.Errorf("page %d: clue %q at block row %d, column %d lies where the net has no face",
						p, ch, r+1, c+1)
				}
				raster[R][C] = ch
			}
		}
		clues += nclues
	}
	if clues < 300 || clues > 500 {
		return fmt.Errorf("%d clues on the two pages, a hexadocube has some 400", clues)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Elektor Hexadocube from %s p. %d-%d, %d clues\n",
		filepath.Base(path), pages[0], pages[1], clues)
	fmt.Fprintf(&sb, "# read from the PDF text layer by cmd/cubeextract (exact, not OCR)\n")
	for _, row := range raster {
		sb.Write(row)
		sb.WriteByte('\n')
	}
	if out == "" {
		fmt.Print(sb.String())
		return nil
	}
	return os.WriteFile(out, []byte(sb.String()), 0o644)
}

// onFace reports whether raster position (r, c) lies on one of the six
// faces of the net.
func onFace(r, c int) bool {
	for _, f := range net {
		if r/n == f[0] && c/n == f[1] {
			return true
		}
	}
	return false
}
