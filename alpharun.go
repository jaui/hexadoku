// Reading and running the wide layouts of alpha.go from a puzzle file.
//
// Neither cell count can pick these two out on its own: countTokens knows
// only 0-9A-F, so it cannot even count the cells of a 36-value grid. A
// file therefore names its layout, the way the EUC penta-hexadoku has to
// because it shares its geometry with the hexamurai:
//
//	# variant: alphasudoku
//	# grey: r20c6-c11
//	# code: HKCEAO
//
// The grey cells are the ones the magazine printed shaded and asked its
// readers to send in; the code is what it announced two issues later.
// Where a file claims one, solving it checks the claim - six or seven
// named cells out of 625 or 1296 cannot agree by accident, so the code
// confirms the transcription, the rule model and the solver at once.
package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// wideVariants are the layouts a "# variant:" header can ask for.
var wideVariants = map[string]func() *wideVariant{
	"alphanumski": alphanumskiVariant,
	"alphasudoku": alphasudokuVariant,
	"alfadoku":    alfadokuVariant,
	"alphadoku":   alfadokuVariant, // how the 2007 article spells the 2006 puzzle
}

// wideVariantForText returns the wide layout a file asks for by name,
// with its grey cells read from the same header, or nil.
func wideVariantForText(text string) *wideVariant {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "#") {
			continue
		}
		_, rest, ok := strings.Cut(line, "variant:")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		build, ok := wideVariants[strings.ToLower(fields[0])]
		if !ok {
			return nil
		}
		v := build()
		v.readGrey(text)
		return v
	}
	return nil
}

// readGrey reads the answer cells and the claimed code; the header
// syntax and its parser are shared with the general core in grey.go.
func (v *wideVariant) readGrey(text string) {
	cells, ranges, code, err := greyHeader(text, v.n, v.n, func(r, c int) int { return r*v.n + c })
	if err != nil {
		v.builderr = fmt.Errorf("%s: %v", v.name, err)
		return
	}
	v.grey, v.greyText, v.greyCode = cells, ranges, code
}

// runWide is runVariant for the wide core: same report, plus the grey
// cells and the check against the announced code.
func runWide(name string, v *wideVariant, text string, bench int, checkUnique bool) bool {
	g, err := v.parse(text)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return false
	}
	if !compact {
		fmt.Printf("=== %s (%s, %dx%d over %d values, %d clues)\n%s\n",
			name, v.name, v.n, v.n, v.nvals, v.ncells-int(g.free), v.render(g))
	}

	// with -unique the uniqueness proof finds the solution on its way,
	// so the tree is searched once and not twice (see count)
	nodes = 0
	work := *g
	start := time.Now()
	var ok bool
	nsol := 0
	if checkUnique {
		check := *g
		nsol = v.count(&check, 2, &work)
		ok = nsol > 0
	} else {
		ok = v.solve(&work)
	}
	elapsed := time.Since(start)

	if !ok {
		fmt.Printf("no solution (%v, %d branch nodes)\n\n", elapsed, nodes)
		return false
	}
	fmt.Print(v.render(&work))
	if !compact {
		fmt.Printf("solved in %v, %d branch nodes\n", elapsed, nodes)
	}

	if len(v.grey) > 0 {
		got := v.greyString(&work)
		switch {
		case got != v.greyCode && v.greyCode != "":
			fmt.Fprintf(os.Stderr, "%s: grey cells %s give %s, but the header claims "+
				"the announced code is %s\n", name, v.greyText, got, v.greyCode)
			return false
		case compact:
		case v.greyCode == "":
			fmt.Printf("grey cells %s give %s\n", v.greyText, got)
		default:
			fmt.Printf("grey cells %s give %s, the code the magazine announced\n",
				v.greyText, got)
		}
	}

	if checkUnique {
		if nsol > 1 {
			warn(name, "warning: solution is not unique")
			if len(v.grey) > 0 && v.greyPinned(g, &work) {
				warn(name, "the grey cells are the same in every solution, "+
					"so the answer is unambiguous")
			}
		} else if !compact {
			fmt.Println("solution is unique")
		}
	}
	if compact {
		return true
	}

	if bench > 0 {
		start = time.Now()
		for i := 0; i < bench; i++ {
			work = *g
			v.solve(&work)
		}
		elapsed = time.Since(start)
		fmt.Printf("bench: %d runs, %v total, %v per solve\n", bench, elapsed, elapsed/time.Duration(bench))
	}
	fmt.Println()
	return true
}
