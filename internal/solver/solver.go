// Package solver runs the hexadoku binary for the extraction tools, which
// let it decide whether a reading is a uniquely solvable puzzle.
package solver

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrTimeout is returned when the solver was stopped. Proving a wrong grid
// unsolvable or not unique can take arbitrarily long, so this says nothing
// about the puzzle.
var ErrTimeout = errors.New("solver timed out")

// Run returns what the solver prints on standard output. It exits with 1
// on an unsolvable or contradictory puzzle, which is an answer and not a
// failure; everything else that goes wrong - the binary is missing, it
// crashes, it does not know an option - is an error.
//
// A bare name like hexadoku.exe means the file in the current directory if
// there is one, as in the Windows command prompt. os/exec would only look
// for it in PATH.
func Run(path string, limit time.Duration, args ...string) (string, error) {
	if abs, err := filepath.Abs(path); err == nil {
		if local, err := exec.LookPath(abs); err == nil {
			path = local
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).Output()
	if ctx.Err() != nil {
		return "", fmt.Errorf("%w after %v", ErrTimeout, limit)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = nil
	}
	if err != nil {
		return "", fmt.Errorf("solver %s: %w", path, err)
	}
	return string(out), nil
}

// Check makes sure that path is a working solver by letting it solve its
// built-in puzzle.
func Check(path string) error {
	out, err := Run(path, time.Minute, "-compact")
	if err != nil {
		return err
	}
	if n := strings.Count(out, "\n"); n != 16 {
		return fmt.Errorf("solver %s: %d lines for the built-in puzzle, want 16", path, n)
	}
	return nil
}
