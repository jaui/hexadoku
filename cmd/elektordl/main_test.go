package main

import (
	"crypto/sha1"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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

// archiveServer serves the metadata and files of a few items instead of
// archive.org.
func archiveServer(t *testing.T, items map[string]string, files map[string]http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if item, ok := strings.CutPrefix(r.URL.Path, "/metadata/"); ok {
			if md, ok := items[item]; ok {
				fmt.Fprint(w, md)
				return
			}
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		if f, ok := files[strings.TrimPrefix(r.URL.Path, "/download/")]; ok {
			f(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	oldMeta, oldDown, oldStall := metadataURL, downloadURL, stallTimeout
	metadataURL, downloadURL = srv.URL+"/metadata/", srv.URL+"/download/"
	t.Cleanup(func() {
		metadataURL, downloadURL, stallTimeout = oldMeta, oldDown, oldStall
		srv.CloseClientConnections()
		srv.Close()
	})
}

func sha(s string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(s))) }

func TestDownload(t *testing.T) {
	text := func(s string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, s) }
	}
	archiveServer(t, nil, map[string]http.HandlerFunc{
		"item/a b.pdf": text("content"),
		"item/hangs.pdf": func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "con")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		},
		"item/silent.pdf": func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	})
	stallTimeout = 300 * time.Millisecond
	dir := t.TempDir()
	for _, c := range []struct {
		job  job
		want string // part of the error
	}{
		{job{"item", "a b.pdf", 7, sha("content")}, ""},
		{job{"item", "a b.pdf", 0, ""}, ""},
		{job{"item", "a b.pdf", 5, ""}, "more than the expected 5 bytes"},
		{job{"item", "a b.pdf", 9, ""}, "7 bytes instead of 9"},
		{job{"item", "a b.pdf", 7, sha("CONTENT")}, "wrong checksum"},
		{job{"item", "missing.pdf", 7, ""}, "404"},
		{job{"item", "hangs.pdf", 7, ""}, "nothing received for 300ms"},
		{job{"item", "silent.pdf", 7, ""}, "nothing received for 300ms"},
	} {
		os.Remove(filepath.Join(dir, c.job.name))
		err := download(dir, c.job)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.job, err, c.want)
		}
		if _, serr := os.Stat(filepath.Join(dir, c.job.name)); (serr == nil) != (c.want == "") {
			t.Errorf("%+v: file is there: %v", c.job, serr == nil)
		}
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) > 0 {
		t.Error(parts)
	}
}

func TestListJobs(t *testing.T) {
	archiveServer(t, map[string]string{
		"one": `{"files":[{"name":"Elektor 2010-01.pdf","size":"7","sha1":"aa"},{"name":"sub/Elektor 2010-02.pdf","size":"7"},
			{"name":"Elektor 2010-03.pdf","size":"3"},{"name":"Elektor 2010-01_text.pdf","size":"7"},{"name":"cover.jpg"}]}`,
		"same":  `{"files":[{"name":"elektor 2010-01.PDF","size":"7","sha1":"AA"}]}`,
		"other": `{"files":[{"name":"Elektor 2010-01.pdf","size":"8","sha1":"bb"}]}`,
		"empty": `{}`,
	}, nil)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Elektor 2010-03.pdf"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	all := func(string) bool { return true }
	jobs, skipped, err := listJobs([]string{"one", " same"}, dir, all)
	if err != nil || skipped != 1 || len(jobs) != 1 || jobs[0] != (job{"one", "Elektor 2010-01.pdf", 7, "aa"}) {
		t.Error(jobs, skipped, err)
	}
	jobs, skipped, err = listJobs([]string{"one", "other"}, dir, all)
	if err != nil || skipped != 2 || len(jobs) != 1 {
		t.Error(jobs, skipped, err)
	}
	for _, item := range []string{"empty", "down"} {
		if _, _, err := listJobs([]string{"one", item}, dir, all); err == nil {
			t.Errorf("%s: no error", item)
		}
	}
}
