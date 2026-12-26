// elektordl downloads Elektor magazine issues from archive.org.
//
// By default it fetches the Hexadoku era (2006 and later) from the
// known archive.org items into -dir, skipping files that are already
// present with the right size. Use -from/-to or -all to fetch other
// years, and -items to add further archive.org items.
//
// A download counts only once its size and checksum match the item's
// metadata. Files that cannot be stored under their name - in a
// subfolder of the item, or named like a different one of another item -
// are reported and left out, and the exit code is then 1.
package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// variables, so that the tests can use a server of their own
var (
	metadataURL  = "https://archive.org/metadata/"
	downloadURL  = "https://archive.org/download/"
	stallTimeout = time.Minute // without a single byte arriving
)

const (
	maxMetadata = 64 << 20
	maxDownload = 2 << 30 // for a file whose size the metadata leaves out
	minRate     = 10_000  // bytes per second; slower downloads are given up
)

type iaFile struct {
	Name string `json:"name"`
	Size string `json:"size"`
	SHA1 string `json:"sha1"`
}

type iaMetadata struct {
	Files []iaFile `json:"files"`
}

var yearRe = regexp.MustCompile(`(19|20)\d\d`)

func fileYear(name string) int {
	m := yearRe.FindString(name)
	if m == "" {
		return 0
	}
	y, _ := strconv.Atoi(m)
	return y
}

type job struct {
	item, name string
	size       int64  // 0 if unknown
	sha1       string // "" if unknown
}

func main() {
	dir := flag.String("dir", "elektor_pdfs", "target directory")
	items := flag.String("items", "ElektorMagazine,elektorelectronics20160910",
		"comma-separated archive.org item identifiers")
	from := flag.Int("from", 2006, "first year to fetch")
	to := flag.Int("to", 2100, "last year to fetch")
	all := flag.Bool("all", false, "ignore the year filter and fetch everything")
	dry := flag.Bool("dry", false, "only list what would be downloaded")
	workers := flag.Int("j", 3, "parallel downloads")
	flag.Parse()
	if *workers < 1 {
		fmt.Fprintln(os.Stderr, "-j must be at least 1")
		os.Exit(2)
	}

	if err := os.MkdirAll(*dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	jobs, skipped, err := listJobs(strings.Split(*items, ","), *dir, func(name string) bool {
		y := fileYear(name)
		return *all || y >= *from && y <= *to
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var total int64
	for _, j := range jobs {
		total += j.size
	}

	fmt.Printf("%d files to download, %.1f MB total\n", len(jobs), float64(total)/1e6)
	if *dry {
		for _, j := range jobs {
			fmt.Printf("  %s/%s (%.1f MB)\n", j.item, j.name, float64(j.size)/1e6)
		}
		if skipped > 0 {
			os.Exit(1)
		}
		return
	}

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed int
		done   int
		ch     = make(chan job)
	)
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				err := download(*dir, j)
				mu.Lock()
				if err != nil {
					failed++
					fmt.Fprintf(os.Stderr, "FAIL %s: %v\n", j.name, err)
				} else {
					done++
					fmt.Printf("ok [%d/%d] %s (%.1f MB)\n", done, len(jobs), j.name, float64(j.size)/1e6)
				}
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	wg.Wait()
	fmt.Printf("done: %d ok, %d failed\n", done, failed)
	if skipped > 0 {
		fmt.Printf("%d files left out, see above\n", skipped)
	}
	if failed+skipped > 0 {
		os.Exit(1)
	}
}

// listJobs reads the metadata of the items and returns the PDFs that are
// wanted and not yet in dir. The second result counts the files that had
// to be left out.
func listJobs(items []string, dir string, wanted func(name string) bool) (jobs []job, skipped int, err error) {
	taken := map[string]job{} // by lower case name, as Windows sees it
	for _, item := range items {
		item = strings.TrimSpace(item)
		md, err := metadata(item)
		if err != nil {
			return nil, 0, fmt.Errorf("%s: %w", item, err)
		}
		for _, f := range md.Files {
			if !strings.HasSuffix(strings.ToLower(f.Name), ".pdf") ||
				strings.Contains(f.Name, "_text") || !wanted(f.Name) {
				continue
			}
			if !safeName(f.Name) {
				fmt.Fprintf(os.Stderr, "%s: skipped, unsafe file name %q\n", item, f.Name)
				skipped++
				continue
			}
			size, _ := strconv.ParseInt(f.Size, 10, 64)
			j := job{item, f.Name, size, f.SHA1}
			key := strings.ToLower(f.Name)
			if first, dup := taken[key]; dup {
				if j.sha1 == "" || !strings.EqualFold(j.sha1, first.sha1) {
					fmt.Fprintf(os.Stderr, "%s: skipped, %s may be a different file in %s; fetch this item into another -dir\n",
						item, f.Name, first.item)
					skipped++
				}
				continue
			}
			taken[key] = j
			if st, err := os.Stat(filepath.Join(dir, f.Name)); err == nil && st.Size() == size && size > 0 {
				continue // already complete
			}
			jobs = append(jobs, j)
		}
	}
	return jobs, skipped, nil
}

func metadata(item string) (md iaMetadata, err error) {
	body, err := get(metadataURL+url.PathEscape(item), 10*time.Minute)
	if err != nil {
		return md, err
	}
	defer body.Close()
	if err := json.NewDecoder(io.LimitReader(body, maxMetadata)).Decode(&md); err != nil {
		return md, err
	}
	if len(md.Files) == 0 {
		// archive.org answers an unknown name with an empty object
		return md, errors.New("no files - is the item name right?")
	}
	return md, nil
}

// get opens a URL. The transfer is broken off when nothing arrives for
// stallTimeout or when it takes longer than limit in all.
func get(u string, limit time.Duration) (io.ReadCloser, error) {
	ctx, cancel := context.WithTimeoutCause(context.Background(), limit, fmt.Errorf("not finished after %v", limit))
	ctx, stop := context.WithCancelCause(ctx)
	b := &body{ctx: ctx, cancel: cancel}
	b.timer = time.AfterFunc(stallTimeout, func() { stop(fmt.Errorf("nothing received for %v", stallTimeout)) })
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		b.Close()
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		err = b.cause(err)
		b.Close()
		return nil, err
	}
	b.ReadCloser = resp.Body
	if resp.StatusCode != http.StatusOK {
		b.Close()
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return b, nil
}

// body is a response body with the time limits of get.
type body struct {
	io.ReadCloser
	ctx    context.Context
	cancel context.CancelFunc
	timer  *time.Timer
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.timer.Reset(stallTimeout)
	}
	return n, b.cause(err)
}

// cause replaces "context canceled" by what broke the transfer off.
func (b *body) cause(err error) error {
	if err != nil && err != io.EOF && b.ctx.Err() != nil {
		return context.Cause(b.ctx)
	}
	return err
}

func (b *body) Close() error {
	b.timer.Stop()
	defer b.cancel()
	if b.ReadCloser == nil {
		return nil
	}
	return b.ReadCloser.Close()
}

func download(dir string, j job) error {
	if !safeName(j.name) {
		return fmt.Errorf("unsafe file name %q", j.name)
	}
	limit := j.size
	if limit <= 0 {
		limit = maxDownload
	}
	body, err := get(downloadURL+url.PathEscape(j.item)+"/"+url.PathEscape(j.name),
		10*time.Minute+time.Duration(limit/minRate)*time.Second)
	if err != nil {
		return err
	}
	defer body.Close()
	tmp := filepath.Join(dir, j.name+".part")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	sum := sha1.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(body, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case n > limit:
		err = fmt.Errorf("more than the expected %d bytes", limit)
	case j.size > 0 && n != j.size:
		err = fmt.Errorf("%d bytes instead of %d", n, j.size)
	case j.sha1 != "" && !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), j.sha1):
		err = errors.New("wrong checksum")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, j.name))
}

// Archive metadata is untrusted; only one ordinary filename may be written.
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsAny(name, `/\:`) && filepath.Base(name) == name
}
