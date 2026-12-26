package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// lineOf returns the row or column between the given grid lines that a
// position lies in, or -1.
func lineOf(lines []float64, at float64) int {
	for k := 0; k < 16; k++ {
		if at >= lines[k] && at < lines[k+1] {
			return k
		}
	}
	return -1
}

// columnsOf tells the columns of the characters of a word that begins at
// left. Tesseract takes neighbouring clues for one word, whatever empty
// cells lie between them. If the word covers as many cells with ink as it
// has characters, these are the ones. Otherwise the characters are taken to
// be spread evenly.
func columnsOf(text string, left, width float64, vg []float64, ink *[16]bool) []int {
	var cols []int
	for k := 0; k < 16; k++ {
		if at := (vg[k] + vg[k+1]) / 2; ink[k] && at >= left && at < left+width {
			cols = append(cols, k)
		}
	}
	if len(cols) == len(text) {
		return cols
	}
	cols = make([]int, len(text))
	for i := range cols {
		cols[i] = lineOf(vg, left+width*(float64(i)+0.5)/float64(len(text)))
	}
	return cols
}

// ocrGrid reads the puzzle digits with tesseract. The puzzle region is
// cropped, binarized and the grid lines are whitened, then tesseract
// runs once over the whole region; its TSV output carries bounding
// boxes, which map every recognized character back to its cell.
func ocrGrid(det *detection, tesseract, tmpDir string) (*grid, error) {
	bm, vg, hg := det.bm, det.vg, det.hg
	x0, y0 := int(vg[0])-2, int(hg[0])-2
	x1, y1 := int(vg[16])+3, int(hg[16])+3
	w, h := x1-x0, y1-y0
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(255)
			if bm.at(x0+x, y0+y, bm.ink) {
				v = 0
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	// whiten the grid lines so tesseract sees clean glyphs only
	line := int(float64(w) / 16 * 0.14)
	for _, lx := range vg {
		for dx := -line; dx <= line; dx++ {
			x := int(lx) - x0 + dx
			for y := 0; y < h; y++ {
				if x >= 0 && x < w {
					img.SetGray(x, y, color.Gray{Y: 255})
				}
			}
		}
	}
	for _, ly := range hg {
		for dy := -line; dy <= line; dy++ {
			y := int(ly) - y0 + dy
			for x := 0; x < w; x++ {
				if y >= 0 && y < h {
					img.SetGray(x, y, color.Gray{Y: 255})
				}
			}
		}
	}

	crop := filepath.Join(tmpDir, "ocr.png")
	f, err := os.Create(crop)
	if err != nil {
		return nil, err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return nil, err
	}
	f.Close()

	cmd := exec.Command(tesseract, crop, "stdout",
		"--psm", "6", "-c", "tessedit_char_whitelist=0123456789ABCDEF", "tsv")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("tesseract: %v", err)
	}

	g := &grid{}
	conf := [16][16]float64{}
	for _, lineStr := range strings.Split(string(out), "\n") {
		f := strings.Split(strings.TrimRight(lineStr, "\r"), "\t")
		if len(f) < 12 || f[0] != "5" {
			continue
		}
		left, _ := strconv.Atoi(f[6])
		top, _ := strconv.Atoi(f[7])
		width, _ := strconv.Atoi(f[8])
		height, _ := strconv.Atoi(f[9])
		cf, _ := strconv.ParseFloat(f[10], 64)
		text := strings.TrimSpace(f[11])
		if text == "" {
			continue
		}
		row := lineOf(hg, float64(y0+top)+float64(height)/2)
		if row < 0 {
			continue
		}
		cols := columnsOf(text, float64(x0+left), float64(width), vg, &det.m.given[row])
		for i, col := range cols {
			if col < 0 || !isHex(text[i]) {
				continue
			}
			if g.cells[row][col] == 0 {
				g.filled++
			}
			if g.cells[row][col] == 0 || cf > conf[row][col] {
				g.cells[row][col] = text[i]
				conf[row][col] = cf
			}
		}
	}
	if g.filled < 40 {
		return nil, fmt.Errorf("only %d characters recognized", g.filled)
	}
	return g, nil
}
