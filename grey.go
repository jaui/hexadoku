// The grey answer cells of a puzzle, and the code the magazine announced
// for them.
//
// Elektor asked its readers to send in the characters of a few shaded
// cells, and printed that string two issues later. For a puzzle without
// a printed solution grid this is the only hard check there is - and it
// is a strong one, since five to seven named cells out of hundreds or
// thousands cannot agree by chance. A puzzle file names the cells and
// may claim the code:
//
//	# grey: r20c6-c11          six cells along row 20
//	# grey: c32r10-r5          six cells down column 32, read upwards
//	# code: HKCEAO
//
// Coordinates are one-based rows and columns of the text raster, as the
// digest's "# block:" lines use them. A range is read in the direction it
// is written: on the hexadocube's fold-up template the answer cells run
// down a face that is printed turned, and which way the reader was meant
// to read them only shows once the solution is there.
//
// The wide core in alpha.go has the same header and the same reporting;
// the range parser here is shared.
package main

import (
	"fmt"
	"math/bits"
	"regexp"
	"strings"
)

var greyRangeRe = regexp.MustCompile(`^(?:r(\d+)c(\d+)-c(\d+)|c(\d+)r(\d+)-r(\d+))$`)

// parseGreyRange reads one range and returns its cells as zero-based
// (row, col) pairs on a width x height raster, in reading order, plus the
// range in canonical spelling for the report.
func parseGreyRange(rest string, width, height int) ([][2]int, string, error) {
	rest = strings.TrimSpace(rest)
	m := greyRangeRe.FindStringSubmatch(strings.ToLower(rest))
	if m == nil {
		return nil, "", fmt.Errorf("cannot read the grey range %q", rest)
	}
	var cells [][2]int
	if m[1] != "" { // along a row
		row, a, b := atoi(m[1]), atoi(m[2]), atoi(m[3])
		if row < 1 || row > height || a < 1 || a > width || b < 1 || b > width {
			return nil, "", fmt.Errorf("the grey range %s is not inside the %dx%d raster", rest, width, height)
		}
		for c := a; ; c += step(a, b) {
			cells = append(cells, [2]int{row - 1, c - 1})
			if c == b {
				break
			}
		}
		return cells, fmt.Sprintf("r%dc%d-c%d", row, a, b), nil
	}
	col, a, b := atoi(m[4]), atoi(m[5]), atoi(m[6]) // down a column
	if col < 1 || col > width || a < 1 || a > height || b < 1 || b > height {
		return nil, "", fmt.Errorf("the grey range %s is not inside the %dx%d raster", rest, width, height)
	}
	for r := a; ; r += step(a, b) {
		cells = append(cells, [2]int{r - 1, col - 1})
		if r == b {
			break
		}
	}
	return cells, fmt.Sprintf("c%dr%d-r%d", col, a, b), nil
}

func step(a, b int) int {
	if b < a {
		return -1
	}
	return 1
}

// atoi reads a number. Instead of overflowing, one too large for any raster
// is cut to a value that is so as well.
func atoi(s string) int {
	n := 0
	for _, ch := range s {
		n = min(n*10+int(ch-'0'), 1<<20)
	}
	return n
}

// headerValue returns what follows the keyword key and its colon in a
// comment line. The keyword has to open the comment: a sentence that
// happens to hold "variant:" or "codes:" is no header. It may be written in
// capitals and with blanks before the colon - passing such a header over
// would mean to solve by the wrong rules without a word.
func headerValue(line, key string) (string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "#") {
		return "", false
	}
	line = strings.TrimLeft(line, "# \t")
	if len(line) < len(key) || upperASCII(line[:len(key)]) != upperASCII(key) {
		return "", false
	}
	return strings.CutPrefix(strings.TrimLeft(line[len(key):], " \t"), ":")
}

func upperASCII(s string) string {
	b := []byte(s)
	for i, ch := range b {
		if ch >= 'a' && ch <= 'z' {
			b[i] = ch - 'a' + 'A'
		}
	}
	return string(b)
}

// greyHeader collects the "# grey:" ranges and the "# code:" claim of a
// puzzle text. toCell maps a raster position to a cell index, or -1 where
// no grid covers the position.
func greyHeader(text string, width, height int, toCell func(r, c int) int) (cells []int, ranges string, code string, err error) {
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := headerValue(line, "grey"); ok {
			rc, canon, perr := parseGreyRange(rest, width, height)
			if perr != nil {
				return nil, "", "", perr
			}
			for _, p := range rc {
				k := toCell(p[0], p[1])
				if k < 0 {
					return nil, "", "", fmt.Errorf("grey cell at grid row %d, column %d lies outside every grid", p[0]+1, p[1]+1)
				}
				cells = append(cells, k)
			}
			if ranges != "" {
				ranges += " "
			}
			ranges += canon
			continue
		}
		if rest, ok := headerValue(line, "code"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				code = upperASCII(f[0]) // as the solution is printed
			}
		}
	}
	if code != "" && len(code) != len(cells) {
		return nil, "", "", fmt.Errorf("the header claims the %d character code %s for %d grey cells",
			len(code), code, len(cells))
	}
	return cells, ranges, code, nil
}

// ---------------- the general core ----------------

// readGrey reads the answer cells and the claimed code into the variant.
func (v *variant) readGrey(text string) {
	cells, ranges, code, err := greyHeader(text, v.width, v.height, v.cellAt)
	if err != nil {
		v.builderr = fmt.Errorf("%s: %v", v.name, err)
		return
	}
	v.grey, v.greyText, v.greyCode = cells, ranges, code
}

// greyString reads the answer cells out of a board, in header order.
func (v *variant) greyString(g *gboard) string {
	var sb strings.Builder
	for _, k := range v.grey {
		if g.grid[k] == empty {
			sb.WriteByte('.')
			continue
		}
		sb.WriteByte(charOf(v.nvals, g.grid[k]))
	}
	return sb.String()
}

// greyPinned reports whether every solution agrees with sol on the grey
// cells; see the wide core for the argument. It is exact: a solution
// differing in a grey cell exists precisely when that cell can be forced
// to another value and the puzzle still solves.
func (v *variant) greyPinned(g *gboard, sol *gboard) bool {
	for _, k := range v.grey {
		if g.grid[k] != empty {
			continue // a clue
		}
		m := v.cand(g, k) &^ (1 << sol.grid[k])
		for m != 0 {
			val := uint8(bits.TrailingZeros16(m))
			m &= m - 1
			work := *g
			v.assign(&work, k, val)
			if v.solveWith(&work) {
				return false
			}
		}
	}
	return !timeUp
}
