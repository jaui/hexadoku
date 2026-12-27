// hexextract pulls the Hexadoku puzzles out of Elektor magazine PDFs.
//
// The magazines print two grids on the Hexadoku page:
//   - the current puzzle: an embedded graphic (NOT text in the PDF)
//   - the solution of the PREVIOUS issue: real text glyphs
//
// This allows a nearly OCR-free chain reconstruction:
//
//	phase A (default mode, per PDF):
//	  1. find the page mentioning "Hexadoku"
//	  2. extract the printed previous-issue solution from the text glyphs
//	     (16x16 lattice of hex digits) -> <key>_prevsolution.txt
//	  3. render the page with pdftoppm and detect the puzzle grid's
//	     *mask* - which cells contain ink - by finding the 17+17 grid
//	     lines and probing each cell -> <key>_mask.txt
//
//	phase B (-chain):
//	  the puzzle of issue N is mask(N) filled with digits from
//	  prevsolution(N+1) -> <key>.txt
//
// Every reconstructed puzzle can then be validated end-to-end with the
// solver: it must be uniquely solvable and reproduce the printed
// solution. Issues without a successor solution (gaps, last issue) are
// reported and left for manual/vision transcription.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"html"
	"image/png"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"hexadoku/internal/solver"
)

// ---------- shared helpers ----------

type glyph struct {
	x, y float64
	c    byte
	row  int
}

type cluster struct {
	center float64
	count  int
}

func isHex(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'A' && b <= 'F'
}

func clusterVals(vals []float64, tol float64) []cluster {
	if len(vals) == 0 {
		return nil
	}
	sort.Float64s(vals)
	var out []cluster
	sum, n := vals[0], 1
	for _, v := range vals[1:] {
		if v-sum/float64(n) <= tol {
			sum += v
			n++
		} else {
			out = append(out, cluster{sum / float64(n), n})
			sum, n = v, 1
		}
	}
	return append(out, cluster{sum / float64(n), n})
}

func findRun(cs []cluster, minCount int, minPitch, maxPitch, tol float64, want int) ([]float64, float64) {
	var centers []float64
	for _, c := range cs {
		if c.count >= minCount {
			centers = append(centers, c.center)
		}
	}
	for i := 0; i+want <= len(centers); i++ {
		pitch := centers[i+1] - centers[i]
		if pitch < minPitch || pitch > maxPitch {
			continue
		}
		ok := true
		for k := i + 1; k < i+want-1; k++ {
			if math.Abs((centers[k+1]-centers[k])-pitch) > tol {
				ok = false
				break
			}
		}
		if ok {
			return centers[i : i+want], pitch
		}
	}
	return nil, 0
}

type grid struct {
	cells  [16][16]byte // 0 = empty
	filled int
}

func (g *grid) String() string {
	var sb strings.Builder
	for r := 0; r < 16; r++ {
		for c := 0; c < 16; c++ {
			if g.cells[r][c] == 0 {
				sb.WriteByte('.')
			} else {
				sb.WriteByte(g.cells[r][c])
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// ---------- issue keys and ordering ----------

var keyRe = regexp.MustCompile(`(20\d\d)[-_ ]?([0-9][0-9,_]*)`)

func issueKey(path string) string {
	m := keyRe.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return strings.TrimSuffix(filepath.Base(path), filepath.Ext(filepath.Base(path)))
	}
	return normalizeKey(m[1] + "-" + strings.TrimRight(strings.ReplaceAll(m[2], ",", "_"), "_"))
}

// normalizeKey writes the months of a key with two digits, so that
// 2010-7_8 and 2010-07_08 are the same issue. Anything else is returned
// as it is.
func normalizeKey(key string) string {
	if !regexp.MustCompile(`^20\d\d-[\d_]+$`).MatchString(key) {
		return key
	}
	months := strings.FieldsFunc(key[5:], func(r rune) bool { return r == '_' })
	for i, m := range months {
		if len(m) == 1 {
			months[i] = "0" + m
		}
	}
	return key[:5] + strings.Join(months, "_")
}

// issueFile returns the path of an issue's file. The archive may hold it
// under another spelling of the key, and then that file is the one meant.
func issueFile(dir, key, suffix string) string {
	path := filepath.Join(dir, key+suffix)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if k, ok := strings.CutSuffix(e.Name(), suffix); ok && normalizeKey(k) == key {
			return filepath.Join(dir, e.Name())
		}
	}
	return path
}

type issueDate struct {
	year, m1, m2 int
}

func parseKey(key string) (issueDate, bool) {
	m := regexp.MustCompile(`^(20\d\d)-(\d+)(?:_(\d+))?$`).FindStringSubmatch(key)
	if m == nil {
		return issueDate{}, false
	}
	y, _ := strconv.Atoi(m[1])
	m1, _ := strconv.Atoi(m[2])
	m2 := m1
	if m[3] != "" {
		m2, _ = strconv.Atoi(m[3])
	}
	return issueDate{y, m1, m2}, true
}

// ---------- phase A: page text via poppler pdftotext -bbox ----------

// ptRect is a bounding box in PDF points, origin top-left (pdftotext
// -bbox coordinates).
type ptRect struct {
	x0, y0, x1, y1 float64
}

type word struct {
	x, y float64 // center
	s    string
}

var forcePage int // -page: examine only this page

var wordRe = regexp.MustCompile(`<word xMin="([0-9.]+)" yMin="([0-9.]+)" xMax="([0-9.]+)" yMax="([0-9.]+)">([^<]*)</word>`)

// pdfWords extracts per-word text with coordinates for every page.
func pdfWords(pdftotext, path, tmpDir string) ([][]word, error) {
	out := filepath.Join(tmpDir, "text.html")
	cmd := exec.Command(pdftotext, "-bbox", "-q", path, out)
	if o, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("pdftotext: %v: %s", err, o)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	var pages [][]word
	for _, pageStr := range strings.Split(string(data), "<page ")[1:] {
		var ws []word
		for _, m := range wordRe.FindAllStringSubmatch(pageStr, -1) {
			x0, _ := strconv.ParseFloat(m[1], 64)
			y0, _ := strconv.ParseFloat(m[2], 64)
			x1, _ := strconv.ParseFloat(m[3], 64)
			y1, _ := strconv.ParseFloat(m[4], 64)
			ws = append(ws, word{(x0 + x1) / 2, (y0 + y1) / 2, html.UnescapeString(m[5])})
		}
		pages = append(pages, ws)
	}
	return pages, nil
}

// solutionFromWords finds a dense 16x16 lattice of hex-digit words and
// returns it with its bounding box (top-left origin, points).
func solutionFromWords(words []word) (*grid, *ptRect) {
	var glyphs []glyph
	for _, w := range words {
		s := strings.TrimSpace(w.s)
		if len(s) == 1 && isHex(s[0]) {
			glyphs = append(glyphs, glyph{w.x, w.y, s[0], -1})
		}
	}
	if len(glyphs) < 256 {
		return nil, nil
	}
	var ys []float64
	for _, g := range glyphs {
		ys = append(ys, g.y)
	}
	rows, pitchY := findRun(clusterVals(ys, 2.0), 10, 8, 34, 2.0, 16)
	if rows == nil {
		return nil, nil
	}
	var onGrid []glyph
	for _, g := range glyphs {
		for k, ry := range rows {
			if math.Abs(g.y-ry) < pitchY/3 {
				g.row = k // y grows downward: first cluster = top row
				onGrid = append(onGrid, g)
				break
			}
		}
	}
	var xs []float64
	for _, g := range onGrid {
		xs = append(xs, g.x)
	}
	cols, pitchX := findRun(clusterVals(xs, 3.5), 10, 8, 34, 3.0, 16)
	if cols == nil {
		return nil, nil
	}
	g := &grid{}
	for _, gl := range onGrid {
		for k, cx := range cols {
			if math.Abs(gl.x-cx) < pitchX/2.5 {
				if g.cells[gl.row][k] != 0 {
					return nil, nil
				}
				g.cells[gl.row][k] = gl.c
				g.filled++
				break
			}
		}
	}
	if g.filled != 256 {
		return nil, nil
	}
	// cols/rows are cell centers, so the grid edge lies half a cell out
	bbox := &ptRect{
		cols[0] - pitchX/2, rows[0] - pitchY/2,
		cols[15] + pitchX/2, rows[15] + pitchY/2,
	}
	return g, bbox
}

// ---------- phase A: puzzle mask from rendered page ----------

type mask struct {
	given  [16][16]bool
	filled int
}

func (m *mask) String() string {
	var sb strings.Builder
	for r := 0; r < 16; r++ {
		for c := 0; c < 16; c++ {
			if m.given[r][c] {
				sb.WriteByte('#')
			} else {
				sb.WriteByte('.')
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func renderPage(pdftoppm, pdfPath string, page, dpi int, tmpDir string) (string, error) {
	prefix := filepath.Join(tmpDir, "page")
	cmd := exec.Command(pdftoppm, "-f", strconv.Itoa(page), "-l", strconv.Itoa(page),
		"-r", strconv.Itoa(dpi), "-png", pdfPath, prefix)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("pdftoppm: %v: %s", err, out)
	}
	matches, _ := filepath.Glob(prefix + "*.png")
	if len(matches) == 0 {
		return "", fmt.Errorf("pdftoppm produced no output")
	}
	return matches[0], nil
}

// thresholds: grid lines can render as light anti-aliased gray, digits
// and bold lines are much darker
const (
	thrInk  = 160 // digits, bold lines
	thrLine = 205 // faint hairline grid lines
)

type bitmap struct {
	w, h int
	lum  []uint8
	// Thresholds start at the constants above, which fit every
	// born-digital page and most scans. A faint scan prints its "black"
	// well above them; raiseThresholds fits them to that page instead.
	ink, line uint8
}

// raiseThresholds refits the ink/paper split to this page with Otsu's
// method and reports whether that actually moved. It only ever raises:
// lowering the bar on a page that simply has no lattice would invent one.
func (bm *bitmap) raiseThresholds() bool {
	var hist [256]int
	for _, v := range bm.lum {
		hist[v]++
	}
	total := len(bm.lum)
	var sum float64
	for i, c := range hist {
		sum += float64(i) * float64(c)
	}
	var wB, sumB float64
	bestVar, bestT := -1.0, 0
	for t := 0; t < 256; t++ {
		wB += float64(hist[t])
		if wB == 0 {
			continue
		}
		wF := float64(total) - wB
		if wF == 0 {
			break
		}
		sumB += float64(t) * float64(hist[t])
		mB, mF := sumB/wB, (sum-sumB)/wF
		if v := wB * wF * (mB - mF) * (mB - mF); v > bestVar {
			bestVar, bestT = v, t
		}
	}
	if bestT <= thrInk+10 || bestT > 245 {
		return false
	}
	bm.ink = uint8(bestT)
	bm.line = uint8(min(bestT+(thrLine-thrInk), 250))
	return true
}

func loadBitmap(path string) (*bitmap, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	bm := &bitmap{w: b.Dx(), h: b.Dy(), lum: make([]uint8, b.Dx()*b.Dy()), ink: thrInk, line: thrLine}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			bm.lum[(y-b.Min.Y)*bm.w+(x-b.Min.X)] = uint8((299*r + 587*g + 114*bl) / 1000 >> 8)
		}
	}
	return bm, nil
}

func (bm *bitmap) at(x, y int, thr uint8) bool {
	if x < 0 || y < 0 || x >= bm.w || y >= bm.h {
		return false
	}
	return bm.lum[y*bm.w+x] < thr
}

// longestRun returns, for every column (or row), the longest dark run.
func (bm *bitmap) longestRun(vertical bool, lo, hi int, thr uint8) []int {
	n := bm.w
	if !vertical {
		n = bm.h
	}
	out := make([]int, n)
	for i := 0; i < n; i++ {
		run, best := 0, 0
		for j := lo; j < hi; j++ {
			var d bool
			if vertical {
				d = bm.at(i, j, thr)
			} else {
				d = bm.at(j, i, thr)
			}
			if d {
				run++
				if run > best {
					best = run
				}
			} else {
				run = 0
			}
		}
		out[i] = best
	}
	return out
}

// lineCenters clusters positions whose run length exceeds minLen.
func lineCenters(runs []int, minLen int) []float64 {
	var vals []float64
	for i, r := range runs {
		if r >= minLen {
			vals = append(vals, float64(i))
		}
	}
	var out []float64
	for _, c := range clusterVals(vals, 4.5) {
		out = append(out, c.center)
	}
	return out
}

// splitGroups splits sorted line positions where the gap is much larger
// than the median gap.
func splitGroups(lines []float64) [][]float64 {
	if len(lines) < 2 {
		return nil
	}
	var gaps []float64
	for i := 1; i < len(lines); i++ {
		gaps = append(gaps, lines[i]-lines[i-1])
	}
	sorted := append([]float64(nil), gaps...)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]
	var groups [][]float64
	cur := []float64{lines[0]}
	for i := 1; i < len(lines); i++ {
		if lines[i]-lines[i-1] > 1.45*median {
			groups = append(groups, cur)
			cur = nil
		}
		cur = append(cur, lines[i])
	}
	return append(groups, cur)
}

func evenSpaced(lines []float64, tolFrac float64) bool {
	if len(lines) != 17 {
		return false
	}
	pitch := (lines[16] - lines[0]) / 16
	for i := 1; i < 17; i++ {
		if math.Abs((lines[i]-lines[i-1])-pitch) > tolFrac*pitch {
			return false
		}
	}
	return true
}

// evenWindows returns every 17-line window with uniform spacing. The
// two grids can sit so close together that their line sequences merge
// into one group, so fixed-size grouping is not enough.
func evenWindows(lines []float64) [][]float64 {
	var out [][]float64
	for i := 0; i+17 <= len(lines); i++ {
		w := lines[i : i+17]
		if evenSpaced(w, 0.25) {
			out = append(out, w)
		}
	}
	return out
}

// maskFromImage finds 17x17-line lattices and returns the sparse one.
//
// Pass 1 finds any clean lattice via long contiguous dark runs - the
// boldly printed solution grid is always found this way. Its y-band
// then anchors pass 2: within that band, faint (anti-aliased) grid
// lines of the puzzle graphic are recovered by counting dark pixels
// per column/row instead of requiring contiguous runs.
// detection is a successfully located puzzle lattice on a rendered page.
type detection struct {
	m      *mask
	vg, hg []float64
	bm     *bitmap
	dense  *detection // the nearly full lattice on the same page, if any
	skew   float64    // degrees the page was rotated back before detection
}

func maskFromImage(imgPath string, dpi int, solBox *ptRect, deep bool) (*detection, error) {
	bm, err := loadBitmap(imgPath)
	if err != nil {
		return nil, err
	}
	// Straighten scans before looking for straight lines. Only pages
	// without a text layer are candidates: where the solution grid's
	// position comes from the PDF text, rotating the image would put the
	// two coordinate systems out of step - and such pages are born-digital
	// and square anyway.
	var skew float64
	if solBox == nil {
		skew = bm.deskew()
	}
	det, err := detectLattice(bm, dpi, solBox, skew)
	// Windows overlapping the printed solution are normally not the
	// puzzle - but on some born-digital pages the layout is the other way
	// round: the *puzzle* carries the text, holding all 256 digits of its
	// own solution with only the clues actually inked, while the previous
	// issue's solution is the graphic. There the exclusion zone sits on
	// top of the puzzle and throws away the only correct window. So if
	// nothing was found, look again without it.
	if det == nil && solBox != nil {
		if d2, e2 := detectLattice(bm, dpi, nil, skew); d2 != nil {
			det, err = d2, e2
		}
	}
	// A pale scan prints its darkest ink lighter than the fixed
	// thresholds, so nothing is ink and no line exists. Refit the
	// ink/paper split to this page and look again.
	if det == nil && bm.raiseThresholds() {
		if d2, e2 := detectLattice(bm, dpi, solBox, skew); d2 != nil {
			det, err = d2, e2
		}
	}
	// Last resort: a bowed scan has no single angle that squares it, but
	// each region on its own is nearly straight. Only for pages without a
	// text layer - elsewhere the solution box is in page coordinates and a
	// tile would put it out of step.
	if det == nil && solBox == nil && deep {
		tw, th := bm.tileSize()
		for _, p := range bm.tiles() {
			tile := bm.crop(p.X, p.Y, tw, th)
			// start from the standard thresholds: a page-wide refit is
			// tuned to the whole page's ink, which over a single tile
			// turns background texture into ink and drowns the skew signal
			tile.ink, tile.line = thrInk, thrLine
			a := tile.deskew()
			d2, e2 := detectLattice(tile, dpi, nil, a)
			if d2 == nil && tile.raiseThresholds() {
				d2, e2 = detectLattice(tile, dpi, nil, a)
			}
			if os.Getenv("HEXDEBUG") != "" {
				fmt.Fprintf(os.Stderr, "  tile %d,%d %dx%d skew %+.2f: %v %v\n",
					p.X, p.Y, tw, th, a, d2 != nil, e2)
			}
			if d2 != nil {
				return d2, nil
			}
		}
	}
	return det, err
}

// Clue range a sparse lattice must fall into to count as a puzzle. The
// upper bound is explained in detectLattice: past it, the lattice is a
// faintly printed solution grid. Every pass applies the same bounds.
const (
	minPuzzleClues = 60
	maxPuzzleClues = 160
)

func detectLattice(bm *bitmap, dpi int, solBox *ptRect, skew float64) (*detection, error) {
	// the printed solution grid's position is known exactly from the
	// PDF text; windows overlapping it are never the puzzle
	var excl *ptRect // in image pixels
	if solBox != nil {
		scale := float64(dpi) / 72
		excl = &ptRect{
			solBox.x0 * scale, solBox.y0 * scale,
			solBox.x1 * scale, solBox.y1 * scale,
		}
	}
	overlapsSolution := func(vg, hg []float64) bool {
		if excl == nil {
			return false
		}
		ox := math.Min(vg[16], excl.x1) - math.Max(vg[0], excl.x0)
		oy := math.Min(hg[16], excl.y1) - math.Max(hg[0], excl.y0)
		cell := (vg[16] - vg[0]) / 16
		return ox > cell && oy > cell
	}

	minVLen := bm.h / 5
	vlines := lineCenters(bm.longestRun(true, 0, bm.h, bm.ink), minVLen)

	var best, dense *detection
	var bandY0, bandY1 int
	// Among plausible windows keep the one seeing the MOST clues: a
	// misaligned window (the grids sit about one pitch apart, so
	// shifted windows are equally uniform) always loses an edge
	// column. Windows overlapping the dense solution grid are ruled
	// out by the full-row/column check - no real puzzle has 16 givens
	// in one line.
	tryLattice := func(vg, hg []float64) {
		if !latticeIsReal(bm, vg, hg) {
			return
		}
		if bandY0 == 0 {
			bandY0, bandY1 = int(hg[0]), int(hg[16])
		}
		m := probeCells(bm, vg, hg)
		if os.Getenv("HEXDEBUG") != "" {
			fmt.Fprintf(os.Stderr, "  lattice x %.0f-%.0f y %.0f-%.0f: %d cells inked, plausible=%v\n",
				vg[0], vg[16], hg[0], hg[16], m.filled, plausibleMask(m))
		}
		// a nearly full lattice is the printed previous-issue solution
		// (interesting on scanned issues, where it exists only as an
		// image and is later read via OCR)
		if m.filled >= 230 {
			if dense == nil || m.filled > dense.m.filled {
				dense = &detection{m: m, vg: vg, hg: hg, bm: bm, skew: skew}
			}
			return
		}
		if overlapsSolution(vg, hg) {
			return
		}
		// A printed solution grid whose digits are faint - red ink on a
		// scan - loses enough cells to the ink probe to slip under the
		// "dense" bar and pose as a puzzle. It then even validates,
		// because a subset of the right solution is uniquely solvable and
		// matches the printed one. The real range across every verified
		// Elektor puzzle is 104 to 144 clues, so anything past 160 is a
		// solution grid, not a puzzle.
		if m.filled < minPuzzleClues || m.filled > maxPuzzleClues {
			return
		}
		if !plausibleMask(m) {
			return
		}
		if best == nil || m.filled > best.m.filled {
			best = &detection{m: m, vg: vg, hg: hg, bm: bm, skew: skew}
		}
	}

	for _, vg := range evenWindows(vlines) {
		x0, x1 := int(vg[0]), int(vg[16])
		minHLen := (x1 - x0) * 8 / 10
		for _, hg := range evenWindows(lineCenters(bm.longestRun(false, x0, x1+1, bm.ink), minHLen)) {
			tryLattice(vg, hg)
		}
	}
	if best != nil {
		best.dense = dense
		return best, nil
	}
	savedDense := dense

	// Pass 2a: scanned pages have broken, speckled grid lines that no
	// contiguous run survives. Counting dark pixels per column/row over
	// the whole page finds them anyway.
	colDark := make([]int, bm.w)
	for x := 0; x < bm.w; x++ {
		n := 0
		for y := 0; y < bm.h; y++ {
			if bm.at(x, y, bm.line) {
				n++
			}
		}
		colDark[x] = n
	}
	for _, vg := range evenWindows(lineCenters(colDark, bm.h/4)) {
		x0, x1 := int(vg[0]), int(vg[16])
		rowDark := make([]int, bm.h)
		for y := 0; y < bm.h; y++ {
			n := 0
			for x := x0; x <= x1 && x < bm.w; x++ {
				if bm.at(x, y, bm.line) {
					n++
				}
			}
			rowDark[y] = n
		}
		for _, hg := range evenWindows(lineCenters(rowDark, (x1-x0)*7/10)) {
			tryLattice(vg, hg)
		}
	}
	if best != nil {
		if dense == nil {
			dense = savedDense
		}
		best.dense = dense
		return best, nil
	}

	// Pass 2b: in a scan the thin cell lines print unevenly - some come
	// out solid, others too faint for any per-line threshold, so the rows
	// are never all found at once even though the columns are. But a
	// hexadoku cell is square: the row pitch must equal the column pitch
	// of the vertical lattice that *was* found. So the 17 rows are placed
	// as one rigid comb and only its offset and a little pitch tolerance
	// are searched - scored, as everywhere here, by its second weakest
	// line, because a criterion that averages tolerates one line lying
	// somewhere else entirely.
	vwins := evenWindows(vlines)
	vwins = append(vwins, evenWindows(lineCenters(colDark, bm.h/4))...)
	for _, vg := range vwins {
		x0, x1 := int(vg[0]), int(vg[16])
		rowDark := make([]int, bm.h)
		for y := 0; y < bm.h; y++ {
			n := 0
			for x := x0; x <= x1 && x < bm.w; x++ {
				if bm.at(x, y, bm.line) {
					n++
				}
			}
			rowDark[y] = n
		}
		if hg := bestComb(rowDark, (vg[16]-vg[0])/16, (x1-x0)*6/10); hg != nil {
			tryLattice(vg, hg)
		}
	}
	if best != nil {
		if dense == nil {
			dense = savedDense
		}
		best.dense = dense
		return best, nil
	}

	if bandY0 == 0 {
		return nil, fmt.Errorf("no 17x17 lattice found at all")
	}

	// pass 2: darkness-count line detection inside the known y-band,
	// with the low threshold that catches anti-aliased hairlines
	h := bandY1 - bandY0
	counts := make([]int, bm.w)
	for x := 0; x < bm.w; x++ {
		n := 0
		for y := bandY0; y <= bandY1; y++ {
			if bm.at(x, y, bm.line) {
				n++
			}
		}
		counts[x] = n
	}
	for _, vg := range evenWindows(lineCenters(counts, h*6/10)) {
		x0, x1 := int(vg[0]), int(vg[16])
		w := x1 - x0
		hcounts := make([]int, bm.h)
		for y := max(0, bandY0-h/10); y <= bandY1+h/10 && y < bm.h; y++ {
			n := 0
			for x := x0; x <= x1; x++ {
				if bm.at(x, y, bm.line) {
					n++
				}
			}
			hcounts[y] = n
		}
		for _, hg := range evenWindows(lineCenters(hcounts, w*6/10)) {
			tryLattice(vg, hg)
		}
	}
	if best == nil && excl != nil {
		// Pass 3: some layouts draw the puzzle with thin, uniform lines
		// that no line search picks up reliably. But both grids are
		// printed side by side at the same size, and the solution grid's
		// geometry is known exactly from the text layer - so mirror it:
		// keep pitch and row lines, and slide the column block left
		// until the lines sit on actual ink.
		pitch := (excl.x1 - excl.x0) / 16
		hg := make([]float64, 17)
		for i := range hg {
			hg[i] = excl.y0 + float64(i)*(excl.y1-excl.y0)/16
		}
		// Score by the SECOND weakest of the 17 lines, not the median: a
		// window shifted by a whole cell still has 16 lines sitting on
		// ink and only one hanging outside the grid, which a median
		// happily ignores - and the result is a grid short one column.
		// The outermost border can be printed lighter, hence second
		// weakest rather than weakest. Cell pitch is searched too: the
		// puzzle grid is not always exactly the size of the solution.
		score := func(vg []float64) float64 {
			fs := make([]float64, 0, 17)
			for _, x := range vg {
				n, dark := 0, 0
				for y := int(hg[0]); y <= int(hg[16]); y++ {
					n++
					if bm.at(int(x)-1, y, bm.line) || bm.at(int(x), y, bm.line) || bm.at(int(x)+1, y, bm.line) {
						dark++
					}
				}
				if n > 0 {
					fs = append(fs, float64(dark)/float64(n))
				}
			}
			sort.Float64s(fs)
			if len(fs) < 2 {
				return 0
			}
			return fs[1]
		}
		// Keep the best-scoring window that also yields a plausible clue
		// pattern - the highest score alone can be a window slid one
		// cell off the grid, whose outermost column stays empty.
		bestScore := 0.0
		for k := -12; k <= 12; k++ {
			p := pitch * (1 + float64(k)*0.0025)
			for x := 0.0; x+16*p < excl.x0; x++ {
				vg := make([]float64, 17)
				for i := range vg {
					vg[i] = x + float64(i)*p
				}
				s := score(vg)
				if s <= bestScore {
					continue
				}
				m := probeCells(bm, vg, hg)
				if m.filled < minPuzzleClues || m.filled > maxPuzzleClues || !plausibleMask(m) {
					continue
				}
				bestScore = s
				best = &detection{m: m, vg: vg, hg: hg, bm: bm, skew: skew}
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no sparse 17x17 lattice found")
	}
	if dense == nil {
		dense = savedDense
	}
	best.dense = dense
	return best, nil
}

// plausibleMask rejects clue patterns no published puzzle has. A fully
// occupied line means the window has slid into the solution grid; an
// empty line means it has slid off the puzzle, so one of its 16 columns
// sits outside the grid and stays blank.
func plausibleMask(m *mask) bool {
	for i := 0; i < 16; i++ {
		nr, nc := 0, 0
		for j := 0; j < 16; j++ {
			if m.given[i][j] {
				nr++
			}
			if m.given[j][i] {
				nc++
			}
		}
		if nr == 16 || nc == 16 || nr == 0 || nc == 0 {
			return false
		}
	}
	return true
}

// latticeIsReal checks that the candidate's 17+17 positions carry
// actual lines: at a real grid line most pixels along it are dark,
// while a lattice accidentally fitted over text has no such contrast.
// bestComb slides a rigid comb of 17 equally spaced lines over a darkness
// profile and returns the best placement, or nil if even the best one has
// a second weakest line below minDark. The pitch is taken from the
// lattice already found in the other direction and varied by +-1.2%, which
// covers scanner stretch without letting the comb drift a whole cell.
func bestComb(dark []int, pitch float64, minDark int) []float64 {
	bestScore := 0
	var best []float64
	for k := -6; k <= 6; k++ {
		p := pitch * (1 + float64(k)*0.002)
		last := float64(len(dark)-1) - 16*p
		for y0 := 0.0; y0 < last; y0++ {
			var vals [17]int
			for i := 0; i <= 16; i++ {
				y := min(int(y0+float64(i)*p+0.5), len(dark)-1)
				d := dark[y]
				// one pixel of jitter, as elsewhere: a scanned line is
				// not perfectly straight even on a square page
				if y > 0 && dark[y-1] > d {
					d = dark[y-1]
				}
				if y+1 < len(dark) && dark[y+1] > d {
					d = dark[y+1]
				}
				vals[i] = d
			}
			s := vals[:]
			sort.Ints(s)
			if s[1] > bestScore {
				bestScore = s[1]
				lines := make([]float64, 17)
				for i := range lines {
					lines[i] = y0 + float64(i)*p
				}
				best = lines
			}
		}
	}
	if bestScore < minDark {
		return nil
	}
	return best
}

func latticeIsReal(bm *bitmap, vlines, hlines []float64) bool {
	frac := func(vertical bool, at float64, lo, hi float64) float64 {
		p := int(at)
		n, dark := 0, 0
		for q := int(lo); q <= int(hi); q++ {
			n++
			// allow one pixel of jitter for scanned, slightly skewed lines
			hit := false
			for d := -1; d <= 1 && !hit; d++ {
				if vertical {
					hit = bm.at(p+d, q, bm.line)
				} else {
					hit = bm.at(q, p+d, bm.line)
				}
			}
			if hit {
				dark++
			}
		}
		if n == 0 {
			return 0
		}
		return float64(dark) / float64(n)
	}
	medianOK := func(fs []float64) bool {
		sort.Float64s(fs)
		return fs[len(fs)/2] >= 0.7
	}
	var vf, hf []float64
	for _, x := range vlines {
		vf = append(vf, frac(true, x, hlines[0], hlines[16]))
	}
	for _, y := range hlines {
		hf = append(hf, frac(false, y, vlines[0], vlines[16]))
	}
	return medianOK(vf) && medianOK(hf)
}

func probeCells(bm *bitmap, vlines, hlines []float64) *mask {
	m := &mask{}
	for r := 0; r < 16; r++ {
		for c := 0; c < 16; c++ {
			cx0, cx1 := vlines[c], vlines[c+1]
			cy0, cy1 := hlines[r], hlines[r+1]
			// probe the central area, away from the grid lines
			px0 := int(cx0 + (cx1-cx0)*0.28)
			px1 := int(cx0 + (cx1-cx0)*0.72)
			py0 := int(cy0 + (cy1-cy0)*0.22)
			py1 := int(cy0 + (cy1-cy0)*0.78)
			ink := 0
			for y := py0; y <= py1; y++ {
				for x := px0; x <= px1; x++ {
					if bm.at(x, y, bm.ink) {
						ink++
					}
				}
			}
			area := (px1 - px0 + 1) * (py1 - py0 + 1)
			// A digit covers a few percent of the probed area; near-total
			// coverage is a shaded (always empty) prize cell. The upper
			// bound used to sit at 45%, which on the heavier 2010 scans
			// threw away every cell holding a B - the densest glyph of the
			// set - and silently shortened those masks. Ground truth from
			// three visually read issues puts B at well under 70%.
			if ink*100 >= area*3 && ink*100 <= area*70 && ink >= 6 {
				m.given[r][c] = true
				m.filled++
			}
		}
	}
	return m
}

// ---------- phase A driver ----------

func processPDF(path, outDir, pdftoppm, pdftotext, tesseract string, dpi int, verbose bool) error {
	key := issueKey(path)
	tmpDir, err := os.MkdirTemp("", "hexextract")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	pages, err := pdfWords(pdftotext, path, tmpDir)
	if err != nil {
		return err
	}

	// Which pages to examine: normally the ones naming the puzzle.
	// Pure image scans have no text layer at all, so every page is a
	// candidate - swept from the back, where the Hexadoku always sits.
	var candidates []int
	for i, words := range pages {
		var all strings.Builder
		for _, w := range words {
			all.WriteString(w.s)
		}
		if strings.Contains(strings.ToLower(all.String()), "hexadoku") {
			candidates = append(candidates, i+1)
		}
	}
	if err := checkPage(forcePage, len(pages)); err != nil {
		return err
	}
	if forcePage > 0 {
		// the page was identified elsewhere, typically by OCR of a scan
		// that has no text layer for the sweep to work from
		candidates = []int{forcePage}
	}
	sweep := len(candidates) == 0
	if sweep {
		for p := len(pages); p >= 1; p-- {
			candidates = append(candidates, p)
		}
		if verbose {
			fmt.Printf("  %s: no text layer, sweeping %d pages\n", key, len(candidates))
		}
	}

	// Searching a page in tiles finds a lattice in almost anything, the
	// photos of the next-issue preview included. So the tiles only get
	// their turn when no candidate shows a grid in the ordinary way.
	var found []pageGrids
	var renderErr error
	for _, deep := range []bool{false, true} {
		if deep && (sweep || len(found) > 0) {
			break
		}
		for _, pageNo := range candidates {
			sol, solBox := solutionFromWords(pages[pageNo-1])
			var det *detection
			if img, rerr := renderPage(pdftoppm, path, pageNo, dpi, tmpDir); rerr == nil {
				var merr error
				det, merr = maskFromImage(img, dpi, solBox, deep)
				os.Remove(img)
				// On a scan the thin cell lines can fall below one pixel at
				// the working resolution and disappear into the paper. That
				// is a sampling problem, not a detection one, so a page that
				// was named by the text layer is worth a second look at the
				// resolution the crops use anyway.
				if det == nil && !sweep && dpi < 300 {
					var hi string
					if hi, rerr = renderPage(pdftoppm, path, pageNo, 300, tmpDir); rerr == nil {
						if d2, e2 := maskFromImage(hi, 300, solBox, deep); d2 != nil {
							det, merr = d2, e2
							if verbose {
								fmt.Printf("  %s p.%d: found only at 300 dpi\n", key, pageNo)
							}
						}
						os.Remove(hi)
					} else {
						renderErr = reportRender(key, pageNo, rerr)
					}
				}
				if merr != nil && det == nil && verbose {
					fmt.Printf("  %s p.%d mask: %v\n", key, pageNo, merr)
				}
			} else {
				renderErr = reportRender(key, pageNo, rerr)
			}
			if verbose {
				skew := ""
				if det != nil && det.skew != 0 {
					skew = fmt.Sprintf(", deskewed by %+.2f deg", det.skew)
				}
				fmt.Printf("  %s p.%d: solution=%v mask=%v%s\n", key, pageNo, sol != nil, det != nil, skew)
			}
			p := pageGrids{no: pageNo, sol: sol, solBox: solBox, det: det}
			if sweep {
				// Without a text layer the page has to be identified from
				// the image alone. A 16x16 lattice is already distinctive;
				// OCR confirms the cells really hold hex characters, which
				// rules out tables and coupon forms.
				if det == nil {
					continue
				}
				if tesseract != "" {
					if ok, oerr := p.confirmed(tesseract, tmpDir); !ok {
						if verbose {
							fmt.Printf("  %s p.%d: lattice not confirmed by OCR (%v)\n", key, pageNo, oerr)
						}
						continue
					}
				}
				found = append(found, p)
				break
			}
			if sol != nil && det != nil {
				found = []pageGrids{p} // both grids end the search
				break
			}
			if sol != nil || det != nil {
				found = append(found, p)
			}
		}
	}
	if len(found) == 0 {
		if renderErr != nil {
			return fmt.Errorf("no hexadoku grids found, but not every page could be rendered: %w", renderErr)
		}
		return fmt.Errorf("no hexadoku grids found")
	}

	// The Hexadoku always sits in the back of the magazine, while the
	// contents page up front mentions it too and can carry a table that
	// passes for a lattice. So a later page beats an earlier one - unless
	// only the earlier one holds digits that can be read, for a preview of
	// the next issue may follow.
	best := found[len(found)-1]
	if len(found) > 1 && tesseract != "" {
		for i := len(found) - 1; i >= 0; i-- {
			ok, oerr := found[i].confirmed(tesseract, tmpDir)
			if ok {
				best = found[i]
				break
			}
			if verbose {
				fmt.Printf("  %s p.%d: lattice not confirmed by OCR (%v)\n", key, found[i].no, oerr)
			}
		}
	}
	bestSol, bestSolBox, bestDet, bestPage := best.sol, best.solBox, best.det, best.no
	if renderErr != nil && (bestDet == nil || !sweep && bestSol == nil) {
		// what is missing may well be on the page that failed
		return fmt.Errorf("only an incomplete result, nothing written: %w", renderErr)
	}

	// The page is located at the lower render resolution, but faint
	// digits can drop out of the ink test there. Re-detect the mask on
	// the 300 dpi render used for OCR and keep that one - it sees the
	// same grid with more pixels per cell.
	var ocrDet *detection
	const ocrDpi = 300
	if bestDet != nil {
		img, err := renderPage(pdftoppm, path, bestPage, ocrDpi, tmpDir)
		if err != nil {
			return fmt.Errorf("nothing written: %w", reportRender(key, bestPage, err))
		}
		if d, merr := maskFromImage(img, ocrDpi, bestSolBox, true); merr == nil {
			// Always prefer the high-resolution detection. Comparing
			// clue counts across resolutions is wrong: a lattice
			// fitted to the wrong thing can carry MORE "clues" than
			// the real grid and would win on count alone.
			if verbose && d.m.filled != bestDet.m.filled {
				fmt.Printf("  %s: mask %d clues at %d dpi -> %d clues at %d dpi\n",
					key, bestDet.m.filled, dpi, d.m.filled, ocrDpi)
			}
			ocrDet = d
			bestDet = d
		}
		os.Remove(img)
	}

	parts := []string{}
	results := map[string]string{} // file name suffix -> contents
	if bestSol != nil {
		results["_prevsolution.txt"] = fmt.Sprintf("# solution of the previous issue's Hexadoku, printed in Elektor %s (PDF page %d)\n", key, bestPage) + bestSol.String()
		parts = append(parts, "solution")
	}
	if bestDet != nil {
		results["_mask.txt"] = fmt.Sprintf("# clue mask of the Elektor %s Hexadoku (PDF page %d), %d clues\n", key, bestPage, bestDet.m.filled) + bestDet.m.String()
		parts = append(parts, fmt.Sprintf("mask(%d clues)", bestDet.m.filled))
	}

	// independent digit OCR on the same high-resolution detection
	if ocrDet != nil && tesseract != "" {
		if og, oerr := ocrGrid(ocrDet, tesseract, tmpDir); oerr == nil {
			results["_ocr.txt"] = fmt.Sprintf("# Elektor Hexadoku %s, digits read by tesseract OCR (PDF page %d), %d cells\n", key, bestPage, og.filled) + og.String()
			parts = append(parts, fmt.Sprintf("ocr(%d cells)", og.filled))
		} else if verbose {
			fmt.Printf("  %s ocr: %v\n", key, oerr)
		}
		// scanned issues have no text layer: read the printed
		// previous-issue solution from the dense lattice
		if bestSol == nil && ocrDet.dense != nil {
			if sg, oerr := ocrGrid(ocrDet.dense, tesseract, tmpDir); oerr == nil && sg.filled >= 240 {
				results["_prevsolution.txt"] = fmt.Sprintf("# solution of a previous issue's Hexadoku, printed in Elektor %s (PDF page %d)\n# read by tesseract OCR from the scan, %d of 256 cells\n", key, bestPage, sg.filled) + sg.String()
				parts = append(parts, fmt.Sprintf("solution-ocr(%d cells)", sg.filled))
			} else if verbose {
				fmt.Printf("  %s solution ocr: %v\n", key, oerr)
			}
		}
	}
	if err := writeResults(outDir, key, bestPage, results); err != nil {
		return err
	}
	fmt.Printf("ok   %s: p.%d %s\n", key, bestPage, strings.Join(parts, " + "))
	return nil
}

// pageGrids is what one page of a PDF holds.
type pageGrids struct {
	no     int
	sol    *grid
	solBox *ptRect
	det    *detection
}

// confirmed reports whether the page holds hex digits and not just lines:
// a solution comes from the text layer, a lattice needs the OCR.
func (p pageGrids) confirmed(tesseract, tmpDir string) (bool, error) {
	if p.sol != nil {
		return true, nil
	}
	g, err := ocrGrid(p.det, tesseract, tmpDir)
	return err == nil && g.filled >= p.det.m.filled/2, err
}

// reportRender prints a render error, which leaves the result of a page
// in doubt whatever else is found, and hands it back.
func reportRender(key string, page int, err error) error {
	err = fmt.Errorf("p.%d render: %w", page, err)
	fmt.Printf("  %s %v\n", key, err)
	return err
}

// checkPage reports a page number the PDF does not have. 0 stands for
// "not given".
func checkPage(page, pages int) error {
	if page < 0 || page > pages {
		return fmt.Errorf("page %d does not exist, the PDF has %d pages", page, pages)
	}
	return nil
}

// The comments of the files written by processPDF and by the repair in
// chain. Older versions of the latter left the page out.
var (
	ownHead = regexp.MustCompile(`^# (?:clue mask of the Elektor|solution of (?:the|a) previous issue's Hexadoku, printed in Elektor|solution printed in Elektor|Elektor Hexadoku) \S+(?:.*\(PDF page (\d+)\))?`)
	ownNote = regexp.MustCompile(`^# (?:read by tesseract OCR from the scan|\d+ OCR-damaged cells repaired)`)
)

// writeFile replaces a file as a whole: whatever interrupts the writing,
// the old one is still there.
func writeFile(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(0o644), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// writeResults writes the files of an issue. Files of an earlier run that
// has read another page would be mixed with them by -chain and are
// removed once the new ones are written. A file with comments of its own is somebody's work: it is
// neither replaced nor removed.
func writeResults(outDir, key string, page int, results map[string]string) error {
	var stale []string
	for _, suffix := range []string{"_mask.txt", "_ocr.txt", "_prevsolution.txt"} {
		path := issueFile(outDir, key, suffix)
		old, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		exists := err == nil
		own, oldPage := ownResult(string(old))
		text, isNew := results[suffix]
		switch {
		case exists && !own:
			fmt.Printf("  %s: %s was edited by hand, left untouched\n", key, filepath.Base(path))
		case isNew:
			if err := writeFile(path, text); err != nil {
				return err
			}
		case exists && oldPage == 0:
			fmt.Printf("  %s: %s of an earlier run left in place, it does not say which page it is from\n", key, filepath.Base(path))
		case exists && oldPage != page:
			stale = append(stale, path)
		}
	}
	for _, path := range stale {
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Printf("  %s: removed %s of an earlier run, which read another page\n", key, filepath.Base(path))
	}
	return nil
}

// ownResult reports whether a file is unchanged output of this program, as
// far as its comments and its number of cells tell, and the page it was
// read from (0 if unknown).
func ownResult(text string) (own bool, page int) {
	head, rest, _ := strings.Cut(strings.ReplaceAll(text, "\r", ""), "\n")
	m := ownHead.FindStringSubmatch(head)
	if m == nil {
		return false, 0
	}
	for _, l := range strings.Split(rest, "\n") {
		if strings.HasPrefix(l, "#") && !isGridLine(l) && !ownNote.MatchString(l) {
			return false, 0
		}
	}
	if !countFits(text) {
		return false, 0
	}
	page, _ = strconv.Atoi(m[1])
	return true, page
}

var statedCount = regexp.MustCompile(`(?m)^#.*?\b(\d+)(?: of 256)? (?:clues|cells)\b`)

// countFits reports whether a grid still holds as many cells as its header
// states; a solution without a number there is complete. If not, somebody
// has filled in or removed some by hand. A file without a whole grid is
// damaged, which is another matter.
func countFits(text string) bool {
	g, err := parseGrid(text)
	if err != nil {
		return true
	}
	want, cells := 256, 0
	if m := statedCount.FindStringSubmatch(text); m != nil {
		want, _ = strconv.Atoi(m[1])
	}
	for _, row := range g {
		cells += 16 - bytes.Count(row[:], []byte("."))
	}
	return cells == want
}

// ---------- phase B: chain ----------

// isGridLine reports whether a line is a row of a mask or grid file.
func isGridLine(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < 16; i++ {
		if !isHex(s[i]) && s[i] != '.' && s[i] != '#' {
			return false
		}
	}
	return true
}

func readGridFile(path string) ([16][16]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return [16][16]byte{}, err
	}
	g, err := parseGrid(string(data))
	if err != nil {
		return g, fmt.Errorf("%s: %w", path, err)
	}
	return g, nil
}

func parseGrid(text string) ([16][16]byte, error) {
	var g [16][16]byte
	row := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !isGridLine(line) {
			continue
		}
		if row >= 16 {
			return g, errors.New("more than 16 grid rows")
		}
		for c := 0; c < 16; c++ {
			g[row][c] = line[c]
		}
		row++
	}
	if row != 16 {
		return g, fmt.Errorf("got %d rows", row)
	}
	return g, nil
}

// chain matches each puzzle mask with the printed solution that belongs
// to it. Elektor prints a puzzle's solution a few issues later (about
// three months for the prize draw), and the lag varies between the
// monthly and bimonthly eras - so solutions are matched by CONTENT:
// the tesseract OCR digits of a puzzle identify its printed solution
// (>=85% agreement on the clue cells). The typical lag learned from
// those matches is then applied to masks without usable OCR.
//
// The solver's verdict decides what is written, so if the one given does
// not work nothing is touched.
//
// A puzzle file that exists is only replaced by a reading that is surely no
// worse, see worse. In any doubt it stays as it is and the reason is
// printed. It is never removed. Who wants the new reading all the same
// deletes the file.
func chain(outDir, solverPath string) error {
	if solverPath != "" {
		if err := solver.Check(solverPath); err != nil {
			return fmt.Errorf("-chain: %w; nothing changed", err)
		}
	}
	unread := 0
	// solutions that exist but cannot be used now: damaged files, and those
	// the solver timed out on
	undecided := map[string]bool{}
	unreadOCR := map[string]bool{}
	loadSet := func(suffix string) map[string][16][16]byte {
		out := map[string][16][16]byte{}
		files, _ := filepath.Glob(filepath.Join(outDir, "*"+suffix))
		for _, f := range files {
			ignore := func(reason any) {
				fmt.Printf("ignored %s: %v\n", filepath.Base(f), reason)
				unread++
			}
			key := normalizeKey(strings.TrimSuffix(filepath.Base(f), suffix))
			if _, ok := parseKey(key); !ok {
				ignore("the name does not start with an issue like 2012-05 or 2012-07_08")
				continue
			}
			if _, dup := out[key]; dup {
				ignore("another file holds the same issue")
				continue
			}
			g, err := readGridFile(f)
			if err != nil {
				ignore(err)
				switch suffix {
				case "_prevsolution.txt":
					undecided[key] = true
				case "_ocr.txt":
					unreadOCR[key] = true
				}
				continue
			}
			out[key] = g
		}
		return out
	}
	masks := loadSet("_mask.txt")
	sols := loadSet("_prevsolution.txt")
	ocrs := loadSet("_ocr.txt")

	// the solver's input files go here, never into the corpus directory,
	// where an interrupted run would leave them behind
	var tmpDir string
	if solverPath != "" {
		d, err := os.MkdirTemp("", "hexchain")
		if err != nil {
			return err
		}
		defer os.RemoveAll(d)
		tmpDir = d
	}

	// OCR'd solutions (scanned issues) may carry misread characters.
	// Those break the hexadoku property, so the affected cells can be
	// blanked and recomputed by the solver - provably correct whenever
	// the remainder is uniquely solvable.
	if solverPath != "" {
		repaired, dropped := 0, 0
		for k, g := range sols {
			fixed, n, err := repairSolution(g, solverPath, tmpDir)
			if n == 0 {
				continue
			}
			if errors.Is(err, solver.ErrTimeout) {
				undecided[k] = true
			} else if err != nil && !errors.Is(err, errNotUnique) {
				return err
			}
			if err != nil {
				fmt.Printf("drop %s solution: %v\n", k, err)
				delete(sols, k)
				dropped++
				continue
			}
			sols[k] = fixed
			p := issueFile(outDir, k, "_prevsolution.txt")
			old, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			own, pageNo := ownResult(string(old))
			if !own {
				fmt.Printf("keep %s: edited by hand, left untouched; its %d damaged cells are repaired for this run only\n", filepath.Base(p), n)
				continue
			}
			page := ""
			if pageNo > 0 {
				page = fmt.Sprintf(" (PDF page %d)", pageNo)
			}
			head := fmt.Sprintf("# solution printed in Elektor %s%s\n# %d OCR-damaged cells repaired via the hexadoku constraints\n", k, page, n)
			if err := writeFile(p, head+gridString(fixed)); err != nil {
				return err
			}
			repaired++
		}
		if repaired+dropped > 0 {
			fmt.Printf("solutions: %d repaired, %d dropped as unrecoverable\n", repaired, dropped)
		}
	} else {
		// nobody can say which of the contradicting characters are wrong
		for k, g := range sols {
			bad := conflicts(g, false)
			for r := range bad {
				for c := range bad[r] {
					if bad[r][c] {
						g[r][c] = '.'
					}
				}
			}
			if n := countBad(bad); n > 0 {
				sols[k] = g
				fmt.Printf("%s solution: %d damaged cells left out, only a solver can repair them\n", k, n)
			}
		}
	}

	// timeline over all known issue keys
	seen := map[string]bool{}
	var timeline []string
	for k := range masks {
		seen[k] = true
	}
	for k := range sols {
		seen[k] = true
	}
	for k := range undecided {
		seen[k] = true
	}
	for k := range seen {
		timeline = append(timeline, k)
	}
	sort.Slice(timeline, func(i, j int) bool {
		a, _ := parseKey(timeline[i])
		b, _ := parseKey(timeline[j])
		if a.year != b.year {
			return a.year < b.year
		}
		return a.m1 < b.m1
	})
	pos := map[string]int{}
	for i, k := range timeline {
		pos[k] = i
	}

	// OCR-based matching
	const minOCR = 30 // fewer cells say nothing
	agreement := func(maskKey, solKey string) (float64, int) {
		m, o, s := masks[maskKey], ocrs[maskKey], sols[solKey]
		match, n := 0, 0
		for r := 0; r < 16; r++ {
			for c := 0; c < 16; c++ {
				if m[r][c] == '#' && isHex(o[r][c]) && isHex(s[r][c]) {
					n++
					if o[r][c] == s[r][c] {
						match++
					}
				}
			}
		}
		if n < minOCR {
			return 0, n
		}
		return float64(match) / float64(n), n
	}

	assigned := map[string]string{} // maskKey -> solKey
	var lags []int
	var maskKeys []string
	for k := range masks {
		maskKeys = append(maskKeys, k)
	}
	sort.Slice(maskKeys, func(i, j int) bool { return pos[maskKeys[i]] < pos[maskKeys[j]] })

	for _, mk := range maskKeys {
		if _, ok := ocrs[mk]; !ok {
			continue
		}
		bestKey, bestScore := "", 0.0
		for sk := range sols {
			d := pos[sk] - pos[mk]
			if d < 1 || d > 6 {
				continue
			}
			if sc, _ := agreement(mk, sk); sc > bestScore {
				bestKey, bestScore = sk, sc
			}
		}
		if bestScore >= sameDigits {
			assigned[mk] = bestKey
			lags = append(lags, pos[bestKey]-pos[mk])
		}
	}
	lagMode := 0
	if len(lags) > 0 {
		cnt := map[int]int{}
		for _, l := range lags {
			cnt[l]++
		}
		// in ascending order, so a tie goes to the shortest lag and not
		// to whichever the map iteration happens to visit first
		order := make([]int, 0, len(cnt))
		for l := range cnt {
			order = append(order, l)
		}
		sort.Ints(order)
		for _, l := range order {
			if c := cnt[l]; c > cnt[lagMode] {
				lagMode = l
			}
		}
		fmt.Printf("solution lag: mode %d issue(s), from %d OCR matches\n", lagMode, len(lags))
	}

	// A solution belongs to one puzzle only.
	owner := map[string]string{} // solKey -> maskKey
	for mk, sk := range assigned {
		owner[sk] = mk
	}

	built, skipped := 0, 0
	for _, mk := range maskKeys {
		// Never overwrite a puzzle that did not come from this chain: a
		// hand-checked transcription, or one of the Hexamurai, whose page
		// also carries something that looks like a plain 16x16 lattice -
		// rebuilding that from a mask would silently replace a correct
		// 1088-cell puzzle with a wrong 256-cell one.
		pf := issueFile(outDir, mk, ".txt")
		old, err := os.ReadFile(pf)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		exists := err == nil
		if exists && !chainBuilt(string(old)) {
			fmt.Printf("keep %s: not built by -chain, left untouched\n", mk)
			continue
		}
		keep := func(format string, args ...any) {
			fmt.Printf("keep %s: %s, left untouched\n", mk, fmt.Sprintf(format, args...))
		}
		if exists && unreadOCR[mk] {
			keep("its _ocr file could not be read")
			continue
		}
		mask := masks[mk]
		solKey := assigned[mk]

		// Where the OCR could not name the solution, try the candidates in
		// order of plausibility and let the solver decide. That a pairing
		// solves uniquely is not proof enough - about one wrong one in
		// fifty does. So the digits that were read must not speak against
		// it, and where there are none it must be the only one that fits.
		note, unsure := "", ""
		weak := false // nothing on the page confirms the pairing
		if solKey == "" {
			var cands []string
			if lagMode > 0 && pos[mk]+lagMode < len(timeline) {
				cands = append(cands, timeline[pos[mk]+lagMode])
			}
			usual := len(cands)
			for d := 1; d <= 6 && pos[mk]+d < len(timeline); d++ {
				if c := timeline[pos[mk]+d]; !slices.Contains(cands, c) {
					cands = append(cands, c)
				}
			}
			var guesses []string
			for i, c := range cands {
				if undecided[c] {
					unsure = c
				}
				if _, ok := sols[c]; !ok || owner[c] != "" {
					continue
				}
				score, n := agreement(mk, c)
				if n >= minOCR && score < 0.5 {
					continue
				}
				if solverPath == "" {
					if i >= usual {
						continue // only the usual lag is worth a guess
					}
				} else {
					v, err := judge(buildPuzzle(mask, sols[c]), solverPath, tmpDir)
					if err != nil {
						return err
					}
					if v == unknown {
						unsure = c
					}
					if v != unique {
						continue
					}
				}
				if n >= minOCR {
					solKey = c
					if solverPath != "" {
						note = fmt.Sprintf("digits from %s_prevsolution (OCR match %.0f%% of %d cells, pairing confirmed by unique solvability)", c, score*100, n)
					}
					break
				}
				guesses = append(guesses, c)
			}
			if solKey == "" && len(guesses) > 1 {
				unsure = guesses[0]
				fmt.Printf("%s: several solutions fit and no OCR tells which: %s\n", mk, strings.Join(guesses, ", "))
			} else if solKey == "" && len(guesses) == 1 {
				solKey, weak = guesses[0], true
				how := "unique solvability"
				if solverPath == "" {
					how = "the usual lag"
				}
				note = fmt.Sprintf("digits from %s_prevsolution (paired by %s alone)", solKey, how)
			}
		}
		if exists && solKey == "" && unsure != "" {
			keep("%s_prevsolution could not be read or judged", unsure)
			continue
		}
		if solKey != "" {
			owner[solKey] = mk
		}

		var sb strings.Builder
		clues := 0
		if solKey != "" {
			sol := sols[solKey]
			for r := 0; r < 16; r++ {
				for c := 0; c < 16; c++ {
					if mask[r][c] == '#' && isHex(sol[r][c]) {
						sb.WriteByte(sol[r][c])
						clues++
					} else {
						sb.WriteByte('.')
					}
				}
				sb.WriteByte('\n')
			}
			if note == "" {
				sc, n := agreement(mk, solKey)
				note = fmt.Sprintf("digits from %s_prevsolution (OCR match %.0f%% of %d cells)", solKey, sc*100, n)
			}
		} else if o, ok := ocrs[mk]; ok {
			for r := 0; r < 16; r++ {
				for c := 0; c < 16; c++ {
					if mask[r][c] == '#' && o[r][c] != '.' && o[r][c] != 0 {
						sb.WriteByte(o[r][c])
						clues++
					} else {
						sb.WriteByte('.')
					}
				}
				sb.WriteByte('\n')
			}
			note = "digits from tesseract OCR only (no matching printed solution found)"
			if solverPath != "" {
				var pg [16][16]byte
				for r := 0; r < 16; r++ {
					copy(pg[r][:], sb.String()[r*17:r*17+16])
				}
				tmpDir, err := os.MkdirTemp("", "hexrepair")
				if err != nil {
					return err
				}
				fixed, nbad, rerr := repairPuzzle(pg, solverPath, tmpDir)
				os.RemoveAll(tmpDir)
				if exists && errors.Is(rerr, solver.ErrTimeout) {
					keep("%v", rerr)
					continue
				}
				if rerr != nil && !errors.Is(rerr, solver.ErrTimeout) && !errors.Is(rerr, errNotUnique) {
					return rerr
				}
				if nbad > 0 {
					if rerr != nil {
						note += fmt.Sprintf("; %d OCR conflicts NOT repairable (%v)", nbad, rerr)
					} else {
						sb.Reset()
						sb.WriteString(gridString(fixed))
						note += fmt.Sprintf("; %d OCR-damaged cells repaired via the hexadoku constraints", nbad)
					}
				}
			}
		} else if exists {
			keep("no matching solution and no OCR digits to build it from again")
			continue
		} else {
			fmt.Printf("skip %s: no matching solution and no OCR digits\n", mk)
			skipped++
			continue
		}

		want := 0
		for _, row := range mask {
			want += bytes.Count(row[:], []byte("#"))
		}
		if clues < want {
			note += fmt.Sprintf("; %d of the %d printed clues missing", want-clues, want)
		}
		head := fmt.Sprintf("# Elektor Hexadoku %s (%d clues)\n# %s\n", mk, clues, note)
		before := ""
		if exists {
			if was, err := parseGrid(string(old)); err == nil {
				if n := 256 - strings.Count(gridString(was), "."); n > clues {
					before = fmt.Sprintf(", %d before", n)
				}
			}
			maskText, err := os.ReadFile(issueFile(outDir, mk, "_mask.txt"))
			if err != nil {
				return err
			}
			ownMask, _ := ownResult(string(maskText))
			why, err := worse(string(old), head+sb.String(), solKey, weak, mask, !ownMask, func(g [16][16]byte) (verdict, error) {
				return judge(g, solverPath, tmpDir)
			})
			if err != nil {
				return err
			}
			if why != "" {
				keep("%s", why)
				fmt.Printf("     to have it built all the same, delete %s and run -chain again\n", filepath.Base(pf))
				continue
			}
		}
		if err := writeFile(pf, head+sb.String()); err != nil {
			return err
		}
		fmt.Printf("ok   %s: %d clues%s (%s)\n", mk, clues, before, note)
		built++
	}
	fmt.Printf("chain: %d puzzles built, %d skipped", built, skipped)
	if unread > 0 {
		fmt.Printf(", %d files ignored", unread)
	}
	fmt.Println()
	return nil
}

var chainHead = regexp.MustCompile(`^# Elektor Hexadoku \S+ \(\d+ clues\)\n# digits from [^\n]*\n[^#]*$`)

// chainBuilt reports whether a puzzle file is the work of chain alone: it
// has the two header lines written below, as many clues as they say and no
// other comment, which somebody would have added by hand. Nor would chain
// write a whole grid in another form, with blanks between the cells, say.
func chainBuilt(text string) bool {
	if !chainHead.MatchString(strings.ReplaceAll(text, "\r", "")) || !countFits(text) {
		return false
	}
	_, err := parseGrid(text)
	return err == nil || cellsIn(text) != 256
}

// cellsIn counts the cells of a puzzle the way the solver does.
func cellsIn(text string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		for _, ch := range l {
			if strings.ContainsRune("0123456789abcdefABCDEF.*_", ch) {
				n++
			}
		}
	}
	return n
}

// sameDigits is the share of equal digits from which on two readings are
// taken to be of the same puzzle.
const sameDigits = 0.85

var (
	fromSolution = regexp.MustCompile(`(?m)^# digits from (\S+)_prevsolution `)
	statedMatch  = regexp.MustCompile(`(?m)^# digits from \S+_prevsolution \(OCR match (\d+)%`)
)

// worse says what speaks against replacing the puzzle old, which chain has
// built before, by the one built now; "" if nothing does. solKey is the
// solution its digits are from, "" if they come from the OCR alone, and
// weak means that nothing on the page confirms this solution. byHand means
// that somebody has worked on the mask.
//
// The rule is the same whatever went wrong before: the new puzzle must not
// be a worse one for the solver, and every clue of the old one must be in
// it, unless there is a source that says otherwise. That is a mask edited
// by hand for a clue that is gone, and a printed solution which the page
// confirms for one that has changed. Only a puzzle that has no solution
// may give way to one that has.
func worse(old, built, solKey string, weak bool, mask [16][16]byte, byHand bool,
	judge func([16][16]byte) (verdict, error)) (string, error) {
	was, err := parseGrid(old)
	if err != nil {
		return "", nil // damaged
	}
	now, err := parseGrid(built)
	if err != nil {
		return err.Error(), nil
	}
	if weak {
		return fmt.Sprintf("nothing confirms that %s_prevsolution is its solution", solKey), nil
	}
	if m := fromSolution.FindStringSubmatch(old); m != nil && solKey == "" {
		return fmt.Sprintf("its digits are from %s_prevsolution, now there is only the OCR", m[1]), nil
	}
	if now == was {
		return "", nil
	}

	before, err := judge(was)
	if err != nil {
		return "", err
	}
	after, err := judge(now)
	if err != nil {
		return "", err
	}
	lost, changed, same, added := 0, 0, 0, 0
	for r := range was {
		for c, v := range was[r] {
			switch {
			case !isHex(v):
				if isHex(now[r][c]) {
					added++
				}
			case now[r][c] == v:
				same++
			case isHex(now[r][c]):
				changed++
			case !byHand || mask[r][c] == '#':
				lost++
			}
		}
	}
	repaired := before == broken && after != broken
	switch {
	case after == broken && before != broken:
		return "the new one would have no solution", nil
	case lost > 0 && !(repaired && after == unique):
		return fmt.Sprintf("it would lose %d of its clues", lost), nil
	case after == unknown && before != broken:
		return "no solver has confirmed that the new one is as good", nil
	case after == ambiguous && before != ambiguous && before != broken:
		return "the new one would have more than one solution", nil
	case added > 0 && same+changed+added > maxPuzzleClues:
		return fmt.Sprintf("the new one would have %d clues, more than any hexadoku", same+changed+added), nil
	case changed == 0 || repaired:
		return "", nil
	case solKey == "":
		return fmt.Sprintf("only the OCR speaks for changing %d of its clues", changed), nil
	}
	// The old digits were read off the page as well, so its solution has
	// to agree with them - unless they are from a solution that the page
	// did not confirm.
	trusted := true
	if fromSolution.MatchString(old) {
		m := statedMatch.FindStringSubmatch(old)
		if trusted = m != nil; trusted {
			percent, _ := strconv.Atoi(m[1])
			trusted = percent >= 50
		}
	}
	if trusted && float64(same) < sameDigits*float64(same+changed) {
		return fmt.Sprintf("%d of its clues contradict %s_prevsolution", changed, solKey), nil
	}
	return "", nil
}

// ---------- main ----------

func main() {
	if maybeDebug(os.Args[1:]) {
		return
	}
	outDir := flag.String("out", "puzzles/elektor", "output directory")
	doChain := flag.Bool("chain", false, "combine masks and next-issue solutions into puzzles")
	crops := flag.Int("crops", 0, "export grid crops of this PDF page as PNG for visual reading (-1 = auto-detect page)")
	cells := flag.Int("cells", 0, "export the clue cells of this page as numbered contact sheets, so reading supplies only the glyphs and never their position")
	assemble := flag.String("assemble", "", "with the order file of -cells: rebuild the grid from the glyphs given as the argument")
	bands := flag.Int("bands", 4, "with -crops: split each grid into this many horizontal bands")
	dpi := flag.Int("dpi", 150, "render resolution for mask detection")
	pdftoppm := flag.String("pdftoppm", "pdftoppm", "path to poppler's pdftoppm")
	pdftotext := flag.String("pdftotext", "", "path to poppler's pdftotext (default: next to pdftoppm)")
	tesseract := flag.String("tesseract", "", "path to tesseract for independent digit OCR (empty = skip)")
	solverPath := flag.String("solver", "./hexadoku.exe", "path to the hexadoku solver, used to repair OCR damage")
	flag.IntVar(&forcePage, "page", 0, "examine only this page (for scans whose page was identified elsewhere)")
	verbose := flag.Bool("v", false, "verbose diagnostics")
	flag.Parse()
	if *pdftotext == "" {
		*pdftotext = filepath.Join(filepath.Dir(*pdftoppm), "pdftotext"+filepath.Ext(*pdftoppm))
	}
	if !*doChain && *crops == 0 && *cells == 0 && *assemble == "" && flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: hexextract [options] file.pdf ...\n       hexextract -chain [options]")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if *crops != 0 && (*bands < 1 || *bands > 16) {
		fmt.Fprintln(os.Stderr, "-bands must be between 1 and 16, the rows of a grid")
		os.Exit(2)
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *doChain {
		if err := chain(*outDir, *solverPath); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *crops != 0 {
		if flag.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "-crops needs exactly one PDF")
			os.Exit(2)
		}
		if err := exportCrops(flag.Arg(0), *crops, *pdftoppm, *pdftotext, *outDir, 300, *bands); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *cells != 0 {
		if flag.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "-cells needs exactly one PDF")
			os.Exit(2)
		}
		if err := exportCells(flag.Arg(0), *cells, *pdftoppm, *pdftotext, *outDir, 300); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *assemble != "" {
		order, err := os.ReadFile(*assemble)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if flag.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "-assemble needs the glyphs read off the sheets as its argument")
			os.Exit(2)
		}
		g, err := gridFromCells(strings.Fields(string(order)), flag.Arg(0))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Print(g)
		return
	}
	if *tesseract != "" {
		// OCR that fails only leaves files out, issue after issue
		if err := exec.Command(*tesseract, "--version").Run(); err != nil {
			fmt.Fprintf(os.Stderr, "-tesseract %s: %v\n", *tesseract, err)
			os.Exit(1)
		}
	}
	ok, fail := 0, 0
	done := map[string]string{} // issue -> the file it was read from
	for _, pattern := range flag.Args() {
		files, _ := filepath.Glob(pattern)
		if files == nil {
			files = []string{pattern}
		}
		for _, f := range files {
			// the English and the Dutch edition of an issue would
			// overwrite each other's results
			key := issueKey(f)
			if first, dup := done[key]; dup {
				fmt.Printf("skip %s: issue %s was already read from %s\n", filepath.Base(f), key, first)
				continue
			}
			if err := processPDF(f, *outDir, *pdftoppm, *pdftotext, *tesseract, *dpi, *verbose); err != nil {
				fail++
				fmt.Printf("FAIL %s: %v\n", filepath.Base(f), err)
			} else {
				done[key] = filepath.Base(f)
				ok++
			}
		}
	}
	fmt.Printf("%d processed, %d failed\n", ok, fail)
	if fail > 0 {
		os.Exit(1)
	}
}
