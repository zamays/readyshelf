package main

// Putting a new version in place while keeping the one before it, and going
// back. Every step is a rename beside the program.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	previousFolder = "previous" // inside the program folder
	previousFile   = "previous.json"
)

// previousDir holds the version before this one. On a Mac it is the old app
// itself, under a hidden name that macOS does not treat as an app.
func (in installation) previousDir() string {
	if in.kind == macApp {
		return filepath.Join(filepath.Dir(in.root), ".ReadyShelf-previous")
	}
	return filepath.Join(in.root, previousFolder)
}

// kept records which version is in previousDir. It lives in the library folder.
type kept struct {
	Version string `json:"version"`
	Root    string `json:"root"`
}

func (a *App) previousVersion(in installation) string {
	var k kept
	data, err := os.ReadFile(a.path(previousFile))
	if err != nil || json.Unmarshal(data, &k) != nil || k.Root != in.root {
		return ""
	}
	if _, err := os.Stat(in.previousDir()); err != nil {
		return ""
	}
	return k.Version
}

func (a *App) keepPrevious(in installation, version string) error {
	return a.writeJSON(previousFile, kept{version, in.root})
}

func (a *App) writeJSON(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	tmp := a.path(name) + ".tmp"
	if err := writeSynced(tmp, data); err != nil {
		return err
	}
	return move(tmp, a.path(name))
}

// move is os.Rename, tried again for a while: virus scanners on Windows hold
// on to a file that has just been written or run, and a file that is being
// read cannot be replaced there.
func move(from, to string) error {
	var err error
	for range 20 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func names(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, err
}

// moves is a set of renames that can all be undone.
type moves [][2]string

func (m *moves) move(from, to string) error {
	if err := move(from, to); err != nil {
		return err
	}
	*m = append(*m, [2]string{from, to})
	return nil
}

func (m moves) undo() error {
	var errs []error
	for _, step := range slices.Backward(m) {
		errs = append(errs, move(step[1], step[0]))
	}
	return errors.Join(errs...)
}

// programFile reports whether the Windows setup program puts such a file in
// its folder. It matches what its uninstaller removes.
func programFile(name string) bool {
	lower := strings.ToLower(name)
	switch filepath.Ext(lower) {
	case ".exe", ".dll", ".txt":
		return true
	}
	return lower == "readyshelf.ico" || lower == "license"
}

// swap puts the staged version in place. undo brings the old one back; it is
// safe to call once, whether the new one was started or not. If swap fails,
// nothing has changed.
func swap(s stagedUpdate, setup func(installer, dir string) error) (undo func() error, err error) {
	in := s.in
	prev := in.previousDir()
	// The version kept until now is set aside, and put back if this fails.
	aside := prev + "-old"
	if err := os.RemoveAll(aside); err != nil {
		return nil, err
	}
	if _, statErr := os.Lstat(prev); statErr == nil {
		if err := move(prev, aside); err != nil {
			return nil, err
		}
	}
	defer func() {
		if err == nil {
			os.RemoveAll(aside)
			return
		}
		os.Remove(prev) // only if empty
		if _, statErr := os.Lstat(aside); statErr == nil {
			err = errors.Join(err, move(aside, prev))
		}
	}()
	var done moves
	fail := func(err error) (func() error, error) { return nil, errors.Join(err, done.undo()) }
	switch in.kind {
	case macApp:
		if err := done.move(in.root, prev); err != nil {
			return fail(err)
		}
		if err := done.move(s.path, in.root); err != nil {
			return fail(err)
		}
		return done.undo, nil
	case unpacked:
		files, err := names(s.path)
		if err != nil {
			return nil, err
		}
		if err := os.Mkdir(prev, 0o755); err != nil {
			return nil, err
		}
		for _, name := range files {
			at := filepath.Join(in.root, name)
			if _, err := os.Lstat(at); err == nil {
				if err := done.move(at, filepath.Join(prev, name)); err != nil {
					return fail(err)
				}
			}
			if err := done.move(filepath.Join(s.path, name), at); err != nil {
				return fail(err)
			}
		}
		return done.undo, nil
	case winSetup:
		files, err := names(in.root)
		if err != nil {
			return nil, err
		}
		if err := os.Mkdir(prev, 0o755); err != nil {
			return nil, err
		}
		for _, name := range files {
			if programFile(name) {
				if err := done.move(filepath.Join(in.root, name), filepath.Join(prev, name)); err != nil {
					return fail(err)
				}
			}
		}
		undo := func() error {
			added, err := names(in.root)
			for _, name := range added {
				if programFile(name) {
					err = errors.Join(err, os.Remove(filepath.Join(in.root, name)))
				}
			}
			return errors.Join(err, done.undo())
		}
		err = setup(s.path, in.root)
		if _, statErr := os.Stat(in.exe); err == nil && statErr != nil {
			err = errors.New("the setup program did not install ReadyShelf")
		}
		if err != nil {
			return nil, errors.Join(err, undo())
		}
		return undo, nil
	}
	return nil, errors.New("this installation cannot be replaced")
}

// swapBack exchanges this version with the one kept before it.
func swapBack(in installation) (undo func() error, err error) {
	prev := in.previousDir()
	tmp := in.stagingDir() + "-swap" // not the folder a late clean-up removes
	if err := os.RemoveAll(tmp); err != nil {
		return nil, err
	}
	var done moves
	fail := func(err error) (func() error, error) { return nil, errors.Join(err, done.undo()) }
	if in.kind == macApp {
		for _, step := range [][2]string{{in.root, tmp}, {prev, in.root}, {tmp, prev}} {
			if err := done.move(step[0], step[1]); err != nil {
				return fail(err)
			}
		}
		return done.undo, nil
	}
	files, err := names(prev)
	if err != nil || len(files) == 0 {
		return nil, errors.New("the previous version is no longer there")
	}
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return nil, err
	}
	for _, name := range files {
		at := filepath.Join(in.root, name)
		_, missing := os.Lstat(at)
		if missing == nil {
			if err := done.move(at, filepath.Join(tmp, name)); err != nil {
				return fail(err)
			}
		}
		if err := done.move(filepath.Join(prev, name), at); err != nil {
			return fail(err)
		}
		if missing == nil {
			if err := done.move(filepath.Join(tmp, name), filepath.Join(prev, name)); err != nil {
				return fail(err)
			}
		}
	}
	return done.undo, nil
}
