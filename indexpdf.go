package main

// Reading the text of a PDF. PDFs come from anywhere and can be made to use up
// all time and memory, so each is read by a separate ReadyShelf process that
// is stopped when it takes too much.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"readyshelf/internal/pdftext"
)

const (
	readPDFCommand = "read-pdf" // used by ReadyShelf itself, so not in its help
	pdfPatience    = 5 * time.Minute
	pdfMemory      = 400 << 20
	pdfText        = 32 << 20 // characters kept from one PDF
	pdfPageEnd     = '\f'
)

// How a PDF that could not be read well is described.
const (
	pdfLocked  = "it needs a password"
	pdfPartly  = "only part of it could be read, because it is very large or damaged"
	pdfDamaged = "it could not be read, and may be damaged"
	pdfScan    = "its pages are pictures, with little or no text that can be searched"
)

const (
	exitLocked  = 3
	exitDamaged = 4
	exitLimit   = 5
)

// readPDFChild prints the text of each page. It is the separate process.
func readPDFChild(name string, out io.Writer) int {
	runtime.GOMAXPROCS(2)
	debug.SetMemoryLimit(pdfMemory / 2) // try to stay well below
	go func() {
		var m runtime.MemStats
		for range time.Tick(50 * time.Millisecond) {
			if runtime.ReadMemStats(&m); m.HeapAlloc > pdfMemory {
				os.Exit(exitLimit)
			}
		}
	}()
	time.AfterFunc(pdfPatience+5*time.Second, func() { os.Exit(exitLimit) })
	f, err := os.Open(name)
	if err != nil {
		return exitDamaged
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return exitDamaged
	}
	w := bufio.NewWriter(out)
	err = pdftext.Read(f, st.Size(), time.Now().Add(pdfPatience), func(text string) error {
		w.WriteString(strings.ReplaceAll(text, string(pdfPageEnd), " "))
		w.WriteByte(pdfPageEnd)
		return w.Flush() // so nothing read so far is lost
	})
	switch {
	case err == nil:
		return 0
	case errors.Is(err, pdftext.ErrPassword):
		return exitLocked
	case errors.Is(err, pdftext.ErrLimit):
		return exitLimit
	}
	return exitDamaged
}

// readPDF gives the text of each page, and what is wrong with the file, if
// anything. An error means it could not be tried.
func readPDF(ctx context.Context, name string) (pages []string, problem string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	patient, cancel := context.WithTimeout(ctx, pdfPatience+30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(patient, exe, readPDFCommand, name)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	if err := startLow(cmd); err != nil {
		return nil, "", err
	}
	text, _ := io.ReadAll(io.LimitReader(out, pdfText))
	if len(text) == pdfText {
		cancel()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	for len(text) > 0 {
		page, rest, _ := bytes.Cut(text, []byte{pdfPageEnd})
		pages, text = append(pages, string(page)), rest
	}
	words, full := 0, 0
	for _, p := range pages {
		n := len(strings.Fields(p))
		if words += n; n >= 20 {
			full++
		}
	}
	code := 0
	if err != nil {
		code = cmd.ProcessState.ExitCode()
	}
	switch {
	case code == exitLocked:
		return nil, pdfLocked, nil
	case code != 0 && words == 0:
		return nil, pdfDamaged, nil
	case code != 0:
		return pages, pdfPartly, nil
	case full*10 < len(pages) || words == 0:
		return pages, pdfScan, nil
	}
	return pages, "", nil
}
