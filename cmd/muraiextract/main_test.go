package main

import "testing"

// A solver that does not start is an error, not a puzzle without a unique
// solution: that used to reject every arrangement.
func TestSolverThatDoesNotStart(t *testing.T) {
	if unique, err := uniquelySolvable("no-such-solver.exe", "x"); err == nil {
		t.Errorf("got %v and no error", unique)
	}
}
