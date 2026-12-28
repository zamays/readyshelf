package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
)

// ctxReader lets Ctrl+C stop the hashing of a very large file.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func hashFile(ctx context.Context, name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, ctxReader{ctx, f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// verify re-checks installed files against the checksum recorded when they
// were downloaded. It works offline; only repairing needs the internet.
func (a *App) verify(ctx context.Context, names []string) error {
	damaged, unchecked, err := a.findDamaged(ctx, names)
	if err != nil {
		return err
	}
	if len(damaged) == 0 {
		if unchecked == 0 {
			fmt.Fprintln(a.out, "All files are intact.")
		}
		return nil
	}
	return a.repair(ctx, damaged)
}

func (a *App) findDamaged(ctx context.Context, names []string) (damaged []Installed, unchecked int, err error) {
	l, err := a.LoadLibrary()
	if err != nil {
		return nil, 0, err
	}
	items := l.Books
	if len(names) > 0 {
		items = nil
		for _, n := range names {
			b, err := findInstalled(l, n)
			if err != nil {
				return nil, 0, err
			}
			items = append(items, b)
		}
	}
	for _, b := range items {
		name, connected := a.locate(l, b)
		if !connected {
			fmt.Fprintf(a.out, "%s: not checked, its drive is not connected\n", b.Key())
			unchecked++
			continue
		}
		if b.SHA256 == "" {
			fmt.Fprintf(a.out, "%s: cannot check, it has no saved checksum\n", b.Key())
			unchecked++
			continue
		}
		fmt.Fprintf(a.out, "Checking %s (%s)...\n", b.Key(), humanSize(b.Size))
		got, err := hashFile(ctx, name)
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		switch {
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintf(a.out, "%s: MISSING\n", b.Key())
		case err != nil:
			fmt.Fprintf(a.out, "%s: DAMAGED, it cannot be read: %v\n", b.Key(), err)
		case got != b.SHA256:
			fmt.Fprintf(a.out, "%s: DAMAGED\n", b.Key())
		default:
			fmt.Fprintf(a.out, "%s: OK\n", b.Key())
			continue
		}
		damaged = append(damaged, b)
	}
	return damaged, unchecked, nil
}

// repair downloads damaged items again, after asking.
func (a *App) repair(ctx context.Context, damaged []Installed) error {
	problem := fmt.Errorf("%d item(s) are damaged or missing", len(damaged))
	books, err := a.FetchCatalog(ctx)
	if err != nil {
		return fmt.Errorf("%w; run this again with the internet to repair them", problem)
	}
	var found []Book
	var total int64
	for _, d := range damaged {
		i := slices.IndexFunc(books, func(b Book) bool { return b.Key() == d.Key() })
		if i < 0 {
			fmt.Fprintf(a.out, "%s: Kiwix no longer offers it\n", d.Key())
			continue
		}
		found = append(found, books[i])
		total += books[i].Size
	}
	if len(found) == 0 {
		return problem
	}
	yes, err := a.confirm(ctx, fmt.Sprintf("Download %d item(s) again (%s)?", len(found), humanSize(total)))
	if errors.Is(err, errNoInput) || err == nil && !yes {
		return problem
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, b := range found {
		errs = append(errs, a.installBook(ctx, b, true))
	}
	if len(found) < len(damaged) {
		errs = append(errs, problem)
	}
	return errors.Join(errs...)
}
