package main

import "testing"

func TestSafeName(t *testing.T) {
	for _, name := range []string{"issue 2020.pdf", "a.pdf"} {
		if !safeName(name) {
			t.Errorf("rejected %q", name)
		}
	}
	for _, name := range []string{"", ".", "..", "../outside.pdf", `..\outside.pdf`, `/tmp/outside.pdf`, `C:outside.pdf`} {
		if safeName(name) {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestDownloadRejectsUnsafeNameBeforeNetwork(t *testing.T) {
	if err := download(t.TempDir(), job{name: "../outside.pdf"}); err == nil {
		t.Fatal("unsafe filename accepted")
	}
}
