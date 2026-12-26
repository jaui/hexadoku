// What the three runners - run, runVariant and runWide - have in common:
// the time limit, and the report on a solution once it is printed.
package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"
)

// outcome of a puzzle or a file; the worst one decides the exit code.
type outcome int

const (
	solved  outcome = iota
	expired         // -timeout stopped the search before the answer was complete
	failed          // unreadable, unsolvable or contradicting its header
)

func (o outcome) exitCode() int {
	return [...]int{solved: 0, expired: 3, failed: 1}[o]
}

// ---------------- the time limit ----------------

var (
	timeLimit time.Duration                  // -timeout: per puzzle, 0 = none
	deadline  time.Time                      // of the current puzzle
	timeUp    bool                           // the limit was hit, the search gives up
	nextCheck uint64        = math.MaxUint64 // branch-node count at which to look at the clock
)

// startClock resets the branch counter and the time limit for a puzzle.
func startClock() {
	nodes = 0
	timeUp = false
	nextCheck = math.MaxUint64
	if timeLimit > 0 {
		deadline = time.Now().Add(timeLimit)
		nextCheck = 0
	}
}

// outOfTime tells the searches to give up. They ask before every branch
// node, so it has to cost next to nothing.
func outOfTime() bool {
	return nodes >= nextCheck && checkClock()
}

func checkClock() bool {
	if !timeUp && time.Now().Before(deadline) {
		nextCheck = nodes + 64
		return false
	}
	timeUp = true
	nextCheck = 0
	return true
}

// ---------------- the output ----------------

// stdout is the standard output. Nobody looks at the result of every print,
// so it remembers the first error and writes nothing after it.
var stdout output

type output struct{ err error }

func (o *output) Write(p []byte) (int, error) {
	if o.err != nil {
		return 0, o.err
	}
	n, err := os.Stdout.Write(p)
	o.err = err
	return n, err
}

// failure says why the output is incomplete. It is no failure if nobody
// reads it any more ("hexadoku ... | head") or if there is no standard
// output at all.
func (o *output) failure() error {
	var errno syscall.Errno
	if errors.As(o.err, &errno) {
		switch {
		case runtime.GOOS == "windows" && (errno == 109 || errno == 232 || errno == 6): // ERROR_BROKEN_PIPE, _NO_DATA, _INVALID_HANDLE
			return nil
		case errno == syscall.EPIPE, errno == syscall.EBADF:
			return nil
		}
		return errno
	}
	return o.err
}

// exit ends the program with the given code, or with 1 if the output could
// not be written.
func exit(code int) {
	if err := stdout.failure(); err != nil {
		fmt.Fprintf(os.Stderr, "cannot write the output: %v\n", err)
		code = failed.exitCode()
	}
	os.Exit(code)
}

// ---------------- the report ----------------

// warn prints a finding the caller asked for, such as a second solution.
// With -compact the standard output holds the grid alone, so the finding
// goes to standard error there instead of being left out.
func warn(name, msg string) {
	if compact {
		fmt.Fprintf(os.Stderr, "%s: %s\n", name, msg)
	} else {
		fmt.Fprintln(&stdout, msg)
	}
}

var solutions int // printed so far with -compact

// printCompact prints a solution for -compact. A blank line keeps it apart
// from the one before, so that the output can be read in again. Only the
// wide layouts cannot do without their "# variant:" line, which is not in it.
func printCompact(grid string) {
	if solutions > 0 {
		fmt.Fprintln(&stdout)
	}
	solutions++
	fmt.Fprint(&stdout, grid)
}

// reportUnsolved says why there is no solution to print.
func reportUnsolved(name string, elapsed time.Duration) outcome {
	result := failed
	if timeUp {
		result = expired
		warn(name, fmt.Sprintf("no solution found within the time limit of %v (%d branch nodes)", timeLimit, nodes))
	} else {
		warn(name, fmt.Sprintf("no solution (%v, %d branch nodes)", elapsed, nodes))
	}
	if !compact {
		fmt.Fprintln(&stdout)
	}
	return result
}

// greyCells is what a puzzle says about its grey answer cells and what the
// solution has there.
type greyCells struct {
	ranges, code, got string
	// pinned reports whether they are the same in every solution; nil if
	// that is not looked into
	pinned func() bool
}

// reportSolution follows the printed solution: the grey cells, what
// -unique found out (nsol solutions, at most 2) and the -bench runs.
func reportSolution(name string, grey greyCells, checkUnique bool, nsol, bench int, solveAgain func()) outcome {
	result := solved
	proofCut := timeUp // the search for a second solution was given up
	pinned := false
	if nsol > 1 && grey.ranges != "" && grey.pinned != nil {
		pinned = grey.pinned()
	}

	switch {
	case grey.ranges == "":
	case grey.code != "" && grey.got != grey.code:
		result = failed
		if checkUnique && (proofCut || nsol > 1 && !pinned) {
			first := "in the first of several solutions"
			if proofCut {
				first = "in the first solution found"
			}
			fmt.Fprintf(os.Stderr, "%s: grey cells %s give %s %s, but the header claims "+
				"the announced code is %s, which another solution may give\n", name, grey.ranges, grey.got, first, grey.code)
			break
		}
		fmt.Fprintf(os.Stderr, "%s: grey cells %s give %s, but the header claims "+
			"the announced code is %s\n", name, grey.ranges, grey.got, grey.code)
	case compact:
	case grey.code == "":
		fmt.Fprintf(&stdout, "grey cells %s give %s\n", grey.ranges, grey.got)
	default:
		fmt.Fprintf(&stdout, "grey cells %s give %s, the code the magazine announced\n", grey.ranges, grey.got)
	}

	switch {
	case !checkUnique:
	case proofCut:
		warn(name, fmt.Sprintf("time limit of %v reached before the solution was proven unique", timeLimit))
		result = max(result, expired)
	case nsol > 1:
		warn(name, "warning: solution is not unique")
		if pinned {
			warn(name, "the grey cells are the same in every solution, so the answer is unambiguous")
		} else if timeUp {
			warn(name, fmt.Sprintf("time limit of %v reached before the grey cells were compared in all solutions", timeLimit))
			result = max(result, expired)
		}
	case !compact:
		fmt.Fprintln(&stdout, "solution is unique")
	}
	if compact {
		return result
	}

	if bench > 0 {
		nextCheck = math.MaxUint64 // no limit here
		start := time.Now()
		for i := 0; i < bench; i++ {
			solveAgain()
		}
		elapsed := time.Since(start)
		fmt.Fprintf(&stdout, "bench: %d runs, %v total, %v per solve\n", bench, elapsed, elapsed/time.Duration(bench))
	}
	fmt.Fprintln(&stdout)
	return result
}
