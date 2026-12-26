package pdftext

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOutputKeepsExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.txt")
	force := false
	out := Output{path: &path, force: &force}
	content := func() string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := out.Write("a longer text"); err != nil || content() != "a longer text" {
		t.Fatal(err, content())
	}
	if err := out.Write("new"); err == nil || content() != "a longer text" {
		t.Error("replaced without -force:", content())
	}
	force = true
	if err := out.Write("new"); err != nil || content() != "new" {
		t.Error(err, content())
	}
}
