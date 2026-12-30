package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	catalogTimeout = 60 * time.Second
	stallTimeout   = 60 * time.Second
	mirrorRounds   = 3 // times to try every mirror without receiving any data
)

// metalink is Kiwix's description of a file: its checksum and its mirrors.
type metalink struct {
	File struct {
		Size   int64 `xml:"size"`
		Hashes []struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"hash"`
		URLs []string `xml:"url"`
	} `xml:"file"`
}

func (a *App) fetchMetalink(ctx context.Context, b Book) (size int64, sha string, mirrors []string, err error) {
	if b.SHA256 != "" { // a guide: ReadyShelf already knows what to expect
		return b.Size, b.SHA256, []string{b.URL}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	resp, err := a.get(ctx, b.URL+".meta4")
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	var m metalink
	if err := xml.NewDecoder(resp.Body).Decode(&m); err != nil {
		return 0, "", nil, fmt.Errorf("could not read the download details: %w", err)
	}
	for _, h := range m.File.Hashes {
		if h.Type == "sha-256" {
			sha = strings.ToLower(strings.TrimSpace(h.Value))
		}
	}
	if len(sha) != sha256.Size*2 || m.File.Size <= 0 {
		return 0, "", nil, errors.New("Kiwix gave no checksum for this file, so it cannot be verified")
	}
	for _, s := range m.File.URLs {
		s = strings.TrimSpace(s)
		if u, err := url.Parse(s); err == nil && u.Scheme == "https" {
			mirrors = append(mirrors, s)
		}
	}
	return m.File.Size, sha, append(mirrors, b.URL), nil
}

// fat32Limit is the largest file a FAT32 drive can hold.
const fat32Limit = 1<<32 - 1

// checkFileSize explains a FAT32 drive before hours are spent downloading.
func (a *App) checkFileSize(dir, name string, size int64) error {
	if size > fat32Limit && a.isFAT32(existing(dir)) {
		return fmt.Errorf("%s is %s, but %s is on a FAT32 drive, which cannot hold files over 4 GB; use a drive formatted as exFAT, NTFS or ext4 (reformatting erases it)", name, humanSize(size), dir)
	}
	return nil
}

// download fetches and verifies a file, leaving it in dir under its final name.
// An interrupted download stays in a .part file and continues next time.
// release is called if the file it replaces is in use.
func (a *App) download(ctx context.Context, dir string, b Book, size int64, want string, mirrors []string, release func() error) error {
	if err := a.checkFileSize(dir, b.File, size); err != nil {
		return err
	}
	final := filepath.Join(dir, b.File)
	part := final + ".part"
	f, err := openPlain(part)
	if err != nil {
		return err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() > size {
		if err := f.Truncate(0); err != nil {
			return err
		}
	} else if st.Size() > 0 {
		fmt.Fprintf(a.out, "Resuming at %s of %s. Checking the part already here...\n", humanSize(st.Size()), humanSize(size))
	}
	sum := sha256.New()
	done, err := io.Copy(sum, ctxReader{ctx, f})
	if ctx.Err() != nil {
		return stopped(ctx)
	}
	if err != nil {
		return err
	}
	if free, ok := a.freeSpace(dir); ok && free < size-done {
		if done == 0 {
			f.Close() // Windows cannot delete an open file
			os.Remove(part)
		}
		return fmt.Errorf("not enough space in %s: %s needed, %s free", dir, humanSize(size-done), humanSize(free))
	}

	p := &progress{out: a.out, report: a.onProgress, total: size, started: time.Now(), first: done}
	failures := 0
	for turn := 0; done < size; turn++ {
		mirror := mirrors[turn%len(mirrors)]
		before := done
		done, err = a.fetchFrom(ctx, mirror, f, sum, done, size, p)
		if ctx.Err() != nil {
			p.end()
			return stopped(ctx)
		}
		var disk *diskError
		if errors.As(err, &disk) {
			p.end()
			return err
		}
		if done > before {
			failures = 0
		}
		if done == size {
			break
		}
		if failures++; failures >= mirrorRounds*len(mirrors) {
			p.end()
			if b.SHA256 != "" {
				return fmt.Errorf("download failed; run the same command again to continue. If it keeps failing, the publisher may have changed the file: %w", err)
			}
			return fmt.Errorf("download failed; run the same command again to continue: %w", err)
		}
		if turn%len(mirrors) == len(mirrors)-1 { // every mirror tried once
			select {
			case <-ctx.Done():
			case <-time.After(a.retryDelay):
			}
		}
	}
	p.end()

	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != want {
		os.Remove(part)
		if b.SHA256 != "" {
			return errors.New("the file does not match the copy ReadyShelf expects, so it was discarded; it was damaged on the way, or the publisher has changed it")
		}
		return errors.New("the downloaded file is damaged (wrong checksum), so it was discarded; please try again")
	}
	if err := a.replace(part, final, release); err != nil {
		return fmt.Errorf("could not replace %s; close ReadyShelf in other windows and run this again (nothing needs downloading twice): %w", b.File, err)
	}
	return nil
}

func stopped(ctx context.Context) error {
	return fmt.Errorf("stopped; run the same command again to continue: %w", ctx.Err())
}

// replace puts part in the place of final. Windows refuses while the reader has
// final open, so then the reader is asked to let go of it and given a moment.
func (a *App) replace(part, final string, release func() error) error {
	err := a.rename(part, final)
	if err == nil || release == nil {
		return err
	}
	if err := release(); err != nil {
		return err
	}
	for try := 0; try < a.deleteRetries; try++ {
		time.Sleep(500 * time.Millisecond)
		if err = a.rename(part, final); err == nil {
			return nil
		}
	}
	return err
}

// diskError marks failures that another mirror cannot fix.
type diskError struct{ err error }

func (e *diskError) Error() string { return "could not write the file: " + e.err.Error() }
func (e *diskError) Unwrap() error { return e.err }

// fetchFrom appends to f from one mirror and returns the new length.
func (a *App) fetchFrom(ctx context.Context, mirror string, f *os.File, sum hash.Hash, done, size int64, p *progress) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(stallTimeout, cancel)
	defer stall.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mirror, nil)
	if err != nil {
		return done, err
	}
	req.Header.Set("User-Agent", "readyshelf/"+version)
	if done > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", done))
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return done, err
	}
	defer resp.Body.Close()
	switch {
	case done == 0 && resp.StatusCode == http.StatusOK:
	case done > 0 && resp.StatusCode == http.StatusPartialContent &&
		strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", done)):
	default:
		return done, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}

	buf := make([]byte, 256<<10)
	for done < size {
		n, readErr := resp.Body.Read(buf[:min(int64(len(buf)), size-done)])
		if n > 0 {
			stall.Reset(stallTimeout)
			if _, err := f.WriteAt(buf[:n], done); err != nil {
				return done, &diskError{err}
			}
			sum.Write(buf[:n])
			done += int64(n)
			p.show(done)
		}
		if readErr != nil && done < size {
			return done, readErr
		}
	}
	return done, nil
}

type progress struct {
	out          io.Writer
	report       func(done, total int64) // replaces printing when set
	total, first int64
	started      time.Time
	last         time.Time
}

func (p *progress) show(done int64) {
	if p.report != nil {
		p.report(done, p.total)
		return
	}
	if done < p.total && time.Since(p.last) < time.Second {
		return
	}
	p.last = time.Now()
	line := fmt.Sprintf("%5.1f%%  %s of %s", 100*float64(done)/float64(p.total), humanSize(done), humanSize(p.total))
	if secs := time.Since(p.started).Seconds(); secs > 2 && done > p.first {
		rate := float64(done-p.first) / secs
		left := time.Duration(float64(p.total-done)/rate) * time.Second
		line += fmt.Sprintf("  %s/s  %s left", humanSize(int64(rate)), left)
	}
	fmt.Fprintf(p.out, "\r%-70s", line)
}

func (p *progress) end() {
	if !p.last.IsZero() {
		fmt.Fprintln(p.out)
	}
}

func humanSize(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	default:
		return fmt.Sprintf("%.0f kB", float64(n)/1e3)
	}
}
