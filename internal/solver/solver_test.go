package solver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for the solver.
func TestMain(m *testing.M) {
	switch os.Getenv("SOLVER_FAKE") {
	case "":
		os.Exit(m.Run())
	case "ok":
		fmt.Print(strings.Repeat("0123456789ABCDEF\n", 16))
	case "unsolvable":
		fmt.Println("no solution")
		os.Exit(1)
	case "usage":
		os.Exit(2)
	case "hang":
		time.Sleep(time.Minute)
	}
}

func TestRun(t *testing.T) {
	t.Setenv("SOLVER_FAKE", "ok")
	if err := Check(os.Args[0]); err != nil {
		t.Error(err)
	}
	t.Setenv("SOLVER_FAKE", "unsolvable")
	if out, err := Run(os.Args[0], time.Minute); err != nil || out != "no solution\n" {
		t.Error(out, err)
	}
	if Check(os.Args[0]) == nil {
		t.Error("a solver that cannot solve the built-in puzzle was accepted")
	}
	t.Setenv("SOLVER_FAKE", "usage")
	if _, err := Run(os.Args[0], time.Minute); err == nil {
		t.Error("exit code 2 was taken for an answer")
	}
	if _, err := Run("no such solver", time.Minute); err == nil {
		t.Error("a missing solver was not reported")
	}
	t.Setenv("SOLVER_FAKE", "hang")
	if _, err := Run(os.Args[0], 200*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Error(err)
	}
}

// A bare file name means the current directory, where os/exec refuses to
// look.
func TestRunBareName(t *testing.T) {
	exe, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	const name = "hexadoku_test.exe"
	if err := os.WriteFile(filepath.Join(dir, name), exe, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("SOLVER_FAKE", "ok")
	if err := Check(name); err != nil {
		t.Error(err)
	}
}
