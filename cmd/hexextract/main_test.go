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
	ocrHead  = "# Elektor Hexadoku %s, digits read by tesseract OCR (PDF page %d), 112 cells\n"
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
