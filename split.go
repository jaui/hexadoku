// Taking a file apart into its puzzles.
//
// There is one rule. Puzzles are separated by blank lines or stand one per
// line, and a "# variant:" header begins a new one. A title - a line with
// words in it, or a date - is no part of a puzzle and is skipped, wherever
// it stands. Everything else that looks like a grid is a puzzle: complete if
// its number of cells is right, damaged if not. A damaged one is reported
// like any other that cannot be solved, and the rest is solved all the same.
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
	}
	return n == 81 || n == maxCells
}

// isComplete reports whether a text holds a complete puzzle, be it a plain
// one or a multi-grid layout.
func isComplete(text string) bool {
	return isPuzzle(text) || !isLetterFormat(text) && layoutFor(countAllTokens(text)) != nil
}

// isDamaged reports whether a text without a complete puzzle was meant to
// hold one. Either most of its characters are cells, or it has the shape of
// a puzzle, with some other character for the empty cells.
func isDamaged(text string) bool {
	if isComplete(text) {
		return false
	}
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
func isTitle(line string) bool {
	if isDate(line) {
		return true
	}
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
		// "1.23.4567" is a row of a sudoku
		if isNumber(day) && isNumber(parts[1]) && (isNumber(year) ||
			len(year) == 4 && (year[:2] == "19" || year[:2] == "20") && isNumber(year[2:])) {
			return true
		}
	}
	return false
}

// isNumber reports whether a text is a number of one or two digits.
func isNumber(s string) bool {
	return len(s) > 0 && len(s) <= 2 && strings.Trim(s, "0123456789") == ""
}

// withoutTitles removes the titles from a text, but no row of a wide layout.
func withoutTitles(text string, width int) string {
	return strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool {
		return !isComment(l) && !isRow(l, width) && isTitle(l)
	}), "\n")
}

// rowsOf returns the text a layout of the given height is read from:
// without the titles, if it has more lines than that.
func rowsOf(text string, height, width int) string {
	n := 0
	for _, l := range strings.Split(stripComments(text), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	if n > height {
		return withoutTitles(text, width)
	}
	return text
}

// splitLayouts splits a text into one part per "# variant:" header, as
// -gen writes several puzzles of a layout into one file. A part begins
// with the comments that hold its header. Above the first one there may be
// puzzles without a header; if there are only titles, they are blanked.
func splitLayouts(text string) []string {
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
	var all []string
	for _, part := range parts {
		all = append(all, splitBelow(part)...)
	}
	return all
}

// splitBelow parts a layout with a header from puzzles without one that
// follow it: the header belongs to the first puzzle below it. A layout may
// have blank lines in it, so its height tells where it ends.
func splitBelow(part string) []string {
	height, width := 0, 0
	if !strings.Contains(part, "#") || len(findPuzzles(part, 1)) < 2 {
		return []string{part}
	} else if wv := wideVariantForText(part); wv != nil {
		height, width = wv.n, wv.n
	} else if v := variantForText(part); v != nil && v.builderr == nil {
		height = v.height
	} else {
		return []string{part}
	}
	rows, pos := 0, 0
	for l := range strings.Lines(part) {
		if strings.TrimSpace(l) == "" {
			if rows >= height {
				break
			}
		} else if !isComment(l) && (isRow(l, width) || !isTitle(l)) {
			rows++
		}
		pos += len(l)
	}
	if rows != height || len(findPuzzles(part[pos:], 1)) == 0 {
		return []string{part}
	}
	return []string{part[:pos], part[pos:]}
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
		bare := withoutTitles(whole, 0)
		switch {
		case oneLine || rows == 1:
			for j, l := range block {
				if isComment(l) {
					comments = append(comments, l)
				} else if complete := isPuzzle(l); complete || isDamaged(l) {
					add(filePuzzle{l, line + i - len(block) + j, true, complete})
				}
			}
		case isComplete(whole):
			add(filePuzzle{text: whole, complete: true})
		case isComplete(bare):
			add(filePuzzle{text: bare, complete: true})
		case isDamaged(whole):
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

// severalPuzzles reports whether a text holds two or more complete puzzles
// and nothing else but titles. Their cells can add up to the count of a
// layout - three hexadokus make the 768 of the hexamurai plus, six the 1536
// of the hexadocube, as do two of the former - so for them the count of the
// whole text must not decide.
func severalPuzzles(text string) bool {
	complete, cells := 0, 0
	for _, p := range findPuzzles(text, 1) {
		if p.complete {
			complete++
			cells += countAllTokens(p.text)
		}
	}
	return complete > 1 && (cells == countAllTokens(text) || cells == countAllTokens(withoutTitles(text, 0)))
}
