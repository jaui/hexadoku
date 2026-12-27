// Taking a file apart into its puzzles.
//
// There is one rule. Puzzles are separated by blank lines or stand one per
// line, and a "# variant:" header begins a new one. A title - a line with
// words in it, or a date - is no part of a puzzle and is skipped, wherever
// it stands, and so is a short line above or below a grid, like "1)" or
// "=====". Everything else that looks like a grid is a puzzle: complete if
// its number of cells is right, damaged if not. A damaged one is reported
// like any other that cannot be solved, and the rest is solved all the same.
//
// The cells of a title or a short line never stand in for missing ones: that
// would shift the cells between them and give the solution of another puzzle.
package main

import (
	"slices"
	"strings"
	"unicode"
)

func isComment(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), "#") }

// stripComments removes lines whose first non-space character is '#'.
func stripComments(s string) string {
	if !strings.Contains(s, "#") {
		return s
	}
	return strings.Join(slices.DeleteFunc(strings.Split(s, "\n"), isComment), "\n")
}

// isLetterFormat reports whether the grid rows of a text are written in
// the a-p format. Letters elsewhere, in a title say, do not matter.
func isLetterFormat(text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "|") && strings.ContainsAny(l, "ghijklmnopGHIJKLMNOP") {
			return true
		}
	}
	return false
}

// countTokens counts puzzle cells in one line of text.
func countTokens(line string) int {
	n := 0
	for i := 0; i < len(line); i++ {
		if valueOf(maxSize, line[i]) != chNone {
			n++
		}
	}
	return n
}

// countAllTokens counts the puzzle cells in a whole text.
func countAllTokens(text string) int { return countTokens(stripComments(text)) }

// countWritten counts the characters of a text apart from comments, blanks
// and the borders of a grid.
func countWritten(text string) int {
	n := 0
	for _, ch := range stripComments(text) {
		if !unicode.IsSpace(ch) && !strings.ContainsRune("|+-", ch) {
			n++
		}
	}
	return n
}

// minRow is the number of cells in the shortest row there is. A line with
// fewer above or below a grid is no part of it.
const minRow = 9

// strayCells looks for cells that are none of a plain n x n puzzle, although
// their number is right: a number above, below or beside a damaged one. It
// returns how many there are in the first such place, 0 if there is none.
//
// How the cells are spread over the lines does not matter, but if most lines
// are rows of the grid, each of them has to begin a new row.
func strayCells(text string, n int) int {
	var lines []string // those with cells
	rows := 0
	for _, l := range strings.Split(stripComments(text), "\n") {
		if c := countTokens(l); c > 0 {
			lines = append(lines, l)
			if c == n {
				rows++
			}
		}
	}
	if len(lines) == 0 {
		return 0
	}
	first, last := lines[0], lines[len(lines)-1]
	if len(lines) == 1 {
		return strayInLine(first)
	}
	inRows := 2*rows > len(lines)
	if isNumbering(first) && countTokens(first) < countTokens(lines[1]) {
		return countTokens(first)
	}
	sum, odd := 0, 0
	for _, l := range lines {
		c := countTokens(l)
		if inRows && c == n && sum%n != 0 {
			return odd
		}
		if c != n {
			odd = c
		}
		sum += c
	}
	// long lines may have left a last cell that looks like a number
	if isNumbering(last) && (inRows || !isNumber(strings.TrimSpace(last))) {
		return countTokens(last)
	}
	return 0
}

// strayInLine does the same for a puzzle on one line: if it is written
// without a blank, a number before or behind it is no part of it.
func strayInLine(line string) int {
	stray, long := 0, 0
	for _, f := range strings.Fields(line) {
		if isNumbering(f) && stray == 0 {
			stray = countTokens(f)
		}
		long = max(long, countTokens(f))
	}
	if 2*long <= countTokens(line) {
		return 0
	}
	return stray
}

// isNumbering reports whether a short text is something like "1", "12" or
// "(3)" rather than a piece of a row.
func isNumbering(s string) bool {
	c := countTokens(s)
	return c > 0 && c < minRow && (isNumber(strings.TrimSpace(s)) || c < countWritten(s))
}

// isPuzzle reports whether a text holds a complete plain puzzle (81 or 256
// cells) in either format.
func isPuzzle(text string) bool {
	n := 0
	if isLetterFormat(text) {
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, "|") {
				n += maxSize
			}
		}
	} else {
		n = countAllTokens(text)
		if n == 81 && strayCells(text, 9) > 0 || n == maxCells && strayCells(text, maxSize) > 0 {
			return false
		}
	}
	return n == 81 || n == maxCells
}

// isComplete reports whether a text holds a complete puzzle, be it a plain
// one or a multi-grid layout.
func isComplete(text string) bool {
	return isPuzzle(text) || !isLetterFormat(text) && layoutFor(countAllTokens(text)) != nil
}

// puzzleIn returns the lines of a text that make a complete puzzle, together
// with its comments, or "" if there are none.
func puzzleIn(text string) string {
	bare := withoutTitles(text, 0)
	if isComplete(bare) {
		return bare
	}
	// A row may look like a title: like a date, or with a label before it.
	// Then it has as many cells as the others.
	for _, t := range []string{withoutLines(text, isLabel), text} {
		if isComplete(t) && sameWidth(t) {
			return t
		}
	}
	if t := withoutEnds(bare, minRow, 0); !isLetterFormat(text) && isComplete(t) {
		return t
	}
	return ""
}

// sameWidth reports whether all lines with cells have the same number.
func sameWidth(text string) bool {
	width := 0
	for _, l := range strings.Split(stripComments(text), "\n") {
		c := countTokens(l)
		if c > 0 && width > 0 && c != width {
			return false
		}
		width = max(width, c)
	}
	return true
}

// isDamaged reports whether a text without a complete puzzle was meant to
// hold one. Either most of its characters are cells, or it has the shape of
// a puzzle, with some other character for the empty cells.
func isDamaged(text string) bool {
	if isLetterFormat(text) {
		return true
	}
	rows := withoutTitles(text, 0)
	cells, written := countAllTokens(rows), countWritten(rows)
	if hasValue(rows) && (cells >= 9 && 2*cells > written ||
		written == 81 || written == maxCells || layoutFor(written) != nil) {
		return true
	}
	// Rows of one width are no text, even if there are words in them: the
	// wide alphabets have all letters.
	lines := 0
	ofWidth := map[int]int{}
	for _, l := range strings.Split(text, "\n") {
		if w := countWritten(l); w > 0 {
			lines++
			ofWidth[w]++
		}
	}
	for w, n := range ofWidth {
		if w >= 8 && n >= 8 && 2*n > lines {
			return hasValue(text)
		}
	}
	return false
}

// hasValue reports whether a cell of the text is not empty.
func hasValue(text string) bool {
	return strings.ContainsAny(stripComments(text), "0123456789abcdefABCDEF")
}

// isTitle reports whether a line is text and no row of a grid.
func isTitle(line string) bool { return isDate(line) || isLabel(line) }

// isLabel reports whether a line has words in it and is no row of a grid.
func isLabel(line string) bool {
	// a label may stand before a puzzle written on one line
	cells := countTokens(line)
	return hasWord(line) && (cells <= 40 || 2*cells <= countWritten(line))
}

// hasWord looks for letters in a row, two different ones of which are not
// hexadecimal. A single one may stand for the empty cells: "3xxAxx".
func hasWord(line string) bool {
	seen := rune(0)
	for _, ch := range line {
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		switch {
		case ch >= 'a' && ch <= 'f':
		case ch < 'a' || ch > 'z' && ch < 0xC0 || ch >= 0x2000 && ch < 0x2C00: // no letter
			seen = 0
		case seen == 0:
			seen = ch
		case ch != seen:
			return true
		}
	}
	return false
}

// isDate reports whether a line is a date, like 12.12.2026 or 2026-12-12.
func isDate(line string) bool {
	for _, sep := range []string{".", "-", "/"} {
		parts := strings.Split(strings.TrimSpace(line), sep)
		if len(parts) != 3 {
			continue
		}
		day, year := parts[0], parts[2]
		if len(day) > 2 {
			day, year = year, day
		}
		// "1.23.4567" and "3.45.1967" are rows of a sudoku
		if isDayAndMonth(day, parts[1]) && (isNumber(year) ||
			len(year) == 4 && (year[:2] == "19" || year[:2] == "20") && isNumber(year[2:])) {
			return true
		}
	}
	return false
}

// isDayAndMonth reports whether two numbers can be a day and a month, in
// either order.
func isDayAndMonth(a, b string) bool {
	if !isNumber(a) || !isNumber(b) {
		return false
	}
	lo, hi := min(atoi(a), atoi(b)), max(atoi(a), atoi(b))
	return lo >= 1 && lo <= 12 && hi <= 31
}

// isNumber reports whether a text is a number of one or two digits.
func isNumber(s string) bool {
	return len(s) > 0 && len(s) <= 2 && strings.Trim(s, "0123456789") == ""
}

// withoutTitles removes the titles from a text, but no row of a wide layout.
func withoutTitles(text string, width int) string {
	return withoutLines(text, func(l string) bool { return !isRow(l, width) && isTitle(l) })
}

// withoutLines removes the lines that drop reports, but no comments.
func withoutLines(text string, drop func(string) bool) string {
	return strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool {
		return !isComment(l) && drop(l)
	}), "\n")
}

// withoutEnds removes the lines above and below a grid that are too short
// for a row of it: those with fewer than least cells, or those that are no
// row of a wide layout.
func withoutEnds(text string, least, width int) string {
	lines := strings.Split(text, "\n")
	first, last := len(lines), -1 // rows
	for i, l := range lines {
		if !isComment(l) && (width > 0 && isRow(l, width) || width == 0 && countTokens(l) >= least) {
			first, last = min(first, i), i
		}
	}
	for i, l := range lines {
		if !isComment(l) && (i < first || i > last) {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// rowsOf returns the text a layout of the given height is read from, whose
// rows have at least so many cells: if it has more lines than that, without
// the titles, and if that is not enough, without the short lines above and
// below the grid.
func rowsOf(text string, height, least, width int) string {
	if countLines(text) <= height {
		return text
	}
	bare := withoutTitles(text, width)
	if countLines(bare) > height {
		if t := withoutEnds(bare, least, width); countLines(t) == height {
			return t
		}
	}
	return bare
}

// countLines counts the lines of a text apart from blank ones and comments.
func countLines(text string) int {
	n := 0
	for _, l := range strings.Split(stripComments(text), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// part is a piece of a file with a header of its own or without any.
type part struct {
	text string
	// above is the layout of the puzzle before this one, if there is no
	// header here and the number of cells does not tell whether one was
	// forgotten: the layout has the cells of another and more rules.
	above *variant
}

// splitLayouts splits a text into one part per "# variant:" header, as
// -gen writes several puzzles of a layout into one file. A part begins
// with the comments that hold its header. Above the first one there may be
// puzzles without a header; if there are only titles, they are blanked.
func splitLayouts(text string) []part {
	var parts []string
	start := 0         // of the current part
	hasGrid := false   // the current part has lines other than comments
	comments := -1     // where the comments after them begin
	hasHeader := false // these comments name a layout
	first := true      // no header so far
	titles := ""
	pos := 0
	for l := range strings.Lines(text) {
		if isComment(l) {
			if comments < 0 {
				comments = pos
			}
			hasHeader = hasHeader || variantName(l) != ""
		} else if strings.TrimSpace(l) != "" {
			if hasHeader {
				if part := text[start:comments]; hasGrid && first && len(findPuzzles(part, 1)) == 0 {
					titles = blankTitles(part)
					start = comments
				} else if hasGrid {
					parts = append(parts, part)
					start = comments
				}
				first = false
			}
			hasGrid, comments, hasHeader = true, -1, false
		}
		pos += len(l)
	}
	parts = append(parts, text[start:])
	parts[0] = titles + parts[0]
	var all []part
	for _, p := range parts {
		all = append(all, splitBelow(p)...)
	}
	return all
}

// splitBelow parts a layout with a header from puzzles without one that
// follow it: the header belongs to the first puzzle below it. A layout may
// have blank lines in it, so its height tells where it ends.
func splitBelow(text string) []part {
	height, width := 0, 0
	var above *variant
	if !strings.Contains(text, "#") || len(findPuzzles(text, 1)) < 2 {
		return []part{{text: text}}
	} else if wv := wideVariantForText(text); wv != nil {
		height, width = wv.n, wv.n
	} else if v := variantForText(text); v != nil && v.builderr == nil {
		height = v.height
		if len(v.blocks) > 0 || v.allow[0] != v.all {
			above = v
		}
	} else {
		return []part{{text: text}}
	}
	rows, pos := 0, 0
	for l := range strings.Lines(text) {
		if strings.TrimSpace(l) == "" {
			if rows >= height {
				break
			}
		} else if !isComment(l) && (isRow(l, width) || !isTitle(l)) {
			rows++
		}
		pos += len(l)
	}
	if rows != height || len(findPuzzles(text[pos:], 1)) == 0 {
		return []part{{text: text}}
	}
	return []part{{text: text[:pos]}, {text[pos:], above}}
}

// isRow reports whether a line is a row of a wide layout, whose alphabet
// has all letters but no blank. For the other layouts width is 0.
func isRow(line string, width int) bool {
	line = strings.TrimRight(line, " \t\r\n")
	return len(line) == width && !strings.Contains(line, " ")
}

// blankTitles empties all lines but the comments, so that the lines after
// them keep their numbers.
func blankTitles(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if !isComment(l) {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// filePuzzle is one puzzle of a file, with the comments that belong to it:
// those before it, and after the last one those at the end. They may hold a
// "# grey:" header.
type filePuzzle struct {
	text     string
	line     int  // its number in the file, if the puzzle is written on one
	oneLine  bool // it is
	complete bool // else it is damaged
}

// findPuzzles returns the puzzles of a text that begins at the given line
// of its file.
func findPuzzles(text string, line int) []filePuzzle {
	var found []filePuzzle
	var comments []string // that wait for their puzzle
	add := func(p filePuzzle) {
		p.text = strings.Join(append(comments, p.text), "\n")
		found = append(found, p)
		comments = nil
	}
	var block []string // the lines since the last blank one
	// the empty line after the text closes the last block
	for i, l := range append(strings.Split(text, "\n"), "") {
		if strings.TrimSpace(l) != "" {
			block = append(block, l)
			continue
		}
		rows := 0
		oneLine := false
		for _, l := range block {
			if !isComment(l) {
				rows++
				oneLine = oneLine || isPuzzle(l)
			}
		}
		whole := strings.Join(block, "\n")
		switch {
		case oneLine || rows == 1:
			for j, l := range block {
				if isComment(l) {
					comments = append(comments, l)
				} else if complete := isPuzzle(l); complete || isDamaged(l) {
					add(filePuzzle{l, line + i - len(block) + j, true, complete})
				}
			}
		case puzzleIn(whole) != "":
			add(filePuzzle{text: puzzleIn(whole), complete: true})
		case isDamaged(whole):
			bare := withoutTitles(whole, 0)
			if countAllTokens(bare) == 0 {
				bare = whole
			}
			add(filePuzzle{text: bare})
		default:
			comments = append(comments, slices.DeleteFunc(block, func(l string) bool { return !isComment(l) })...)
		}
		block = nil
	}
	if n := len(found); n > 0 && len(comments) > 0 {
		found[n-1].text += "\n" + strings.Join(comments, "\n")
	}
	return found
}

// severalPuzzles reports whether a text with as many cells as the layout v
// holds complete puzzles beside others instead. Three hexadokus make the 768
// cells of the hexamurai plus, two of those the 1536 of the hexadocube, and
// four sudokus with a damaged one may make the 369 of a samurai. None of them
// is written on the raster of the layout.
func severalPuzzles(text string, v *variant) bool {
	found := findPuzzles(text, 1)
	if len(found) < 2 || !slices.ContainsFunc(found, func(p filePuzzle) bool { return p.complete }) {
		return false
	}
	_, err := v.parse(text)
	return err != nil
}
