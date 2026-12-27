// ReadyShelf keeps Wikipedia and other references available offline, so they
// can still be read when online services are down.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

var version = "0.1.0-dev"

const defaultEdition = "nopic"

const usage = `ReadyShelf: Wikipedia and emergency references that work offline

Usage: readyshelf [command]

  (no command)        Open your library. The first time, choose what to download.
                      Checks for newer versions and asks before updating.
  setup               Choose Wikipedia languages, maps and emergency resources
  languages           List Wikipedia languages with sizes
  search WORDS        Search everything Kiwix offers
  install NAME...     Download by language code or name: install fr maps_en_canada
  check               Show which installed items have newer versions
  update [NAME...]    Update everything, or only the named items
  remove NAME...      Delete installed items
  verify [NAME...]    Check installed files for damage
  installed           List installed items
  plan                Save a blank household plan to print and fill in
  checklist           Show a summary of Canada's digital disruption advice
                      (add --save to keep the official PDF offline)

Options:
  --dir PATH          Library folder (or set READYSHELF_DIR)
  --edition NAME      maxi (images), nopic (no images) or mini (introductions)
  --port N            Port for reading, default 8090
  --lan               Let other devices on your network read the library
  --no-browser        Do not open a browser
  --save              With checklist: download the official PDF
`

// App holds settings and everything tests need to replace.
type App struct {
	dir           string
	catalogURL    string
	checklistURL  string
	client        *http.Client
	in            *input
	out           io.Writer
	retryDelay    time.Duration
	deleteRetries int
	freeSpace     func(dir string) (int64, bool)
	isFAT32       func(dir string) bool
}

// input reads lines without blocking cancellation.
type input struct{ lines chan string }

func newInput(r io.Reader) *input {
	in := &input{lines: make(chan string)}
	go func() {
		s := bufio.NewScanner(r)
		for s.Scan() {
			in.lines <- strings.TrimSpace(s.Text())
		}
		close(in.lines)
	}()
	return in
}

var errNoInput = errors.New("no answer given")

func (a *App) ask(ctx context.Context, question string) (string, error) {
	fmt.Fprint(a.out, question)
	select {
	case line, ok := <-a.in.lines:
		if !ok {
			fmt.Fprintln(a.out)
			return "", errNoInput
		}
		return line, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (a *App) confirm(ctx context.Context, question string) (bool, error) {
	s, err := a.ask(ctx, question+" [y/n] ")
	return strings.HasPrefix(strings.ToLower(s), "y"), err
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "readyshelf:", err)
		os.Exit(1)
	}
}

func defaultDir() string {
	if d := os.Getenv("READYSHELF_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "ReadyShelf"
	}
	return filepath.Join(home, "ReadyShelf")
}

func run(ctx context.Context, argv []string) error {
	flags := flag.NewFlagSet("readyshelf", flag.ContinueOnError)
	flags.Usage = func() { fmt.Print(usage) }
	dir := flags.String("dir", defaultDir(), "")
	edition := flags.String("edition", "", "")
	port := flags.Int("port", 8090, "")
	lan := flags.Bool("lan", false, "")
	noBrowser := flags.Bool("no-browser", false, "")
	save := flags.Bool("save", false, "")
	showVersion := flags.Bool("version", false, "")

	// Allow options before and after the command.
	var args []string
	for rest := argv; ; {
		if err := flags.Parse(rest); err != nil {
			return err
		}
		if rest = flags.Args(); len(rest) == 0 {
			break
		}
		args, rest = append(args, rest[0]), rest[1:]
	}
	if *showVersion {
		fmt.Println("readyshelf", version)
		return nil
	}

	a := &App{
		dir: *dir, catalogURL: defaultCatalogURL,
		checklistURL: checklistPDF,
		client:       http.DefaultClient, out: os.Stdout,
		retryDelay: 5 * time.Second, deleteRetries: 20,
		freeSpace: freeSpace, isFAT32: isFAT32,
	}
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "", "setup", "install", "update", "verify":
		a.in = newInput(os.Stdin)
	}
	needNames := func() error {
		if len(args) == 0 {
			return fmt.Errorf("say what to %s, for example: readyshelf %s en", command, command)
		}
		return nil
	}

	switch command {
	case "":
		err := a.open(ctx, *port, *lan, !*noBrowser)
		if err != nil && ctx.Err() == nil && runtime.GOOS == "windows" {
			// Started by double-click, the window would close before anyone
			// could read the message.
			a.ask(ctx, fmt.Sprintf("\n%v\n\nPress Enter to close.", err))
		}
		return err
	case "setup":
		return a.setup(ctx)
	case "languages":
		return a.printLanguages(ctx)
	case "search":
		return a.search(ctx, args)
	case "install":
		if err := needNames(); err != nil {
			return err
		}
		return a.installNames(ctx, args, *edition)
	case "check":
		_, err := a.check(ctx)
		return err
	case "update":
		return a.updateNames(ctx, args)
	case "verify":
		return a.verify(ctx, args)
	case "remove":
		if err := needNames(); err != nil {
			return err
		}
		return a.remove(args)
	case "installed":
		return a.printInstalled()
	case "checklist":
		if *save {
			return a.saveChecklist(ctx)
		}
		fmt.Fprint(a.out, checklistSummary)
		return nil
	case "plan":
		return a.savePlan()
	case "help":
		fmt.Fprint(a.out, usage)
		return nil
	}
	return fmt.Errorf("unknown command %q; run \"readyshelf help\"", command)
}

// open is what a plain "readyshelf" does.
func (a *App) open(ctx context.Context, port int, lan, browser bool) error {
	reader, err := findReader()
	if err != nil {
		return err
	}
	if w := readerWarning(ctx, reader); w != "" {
		fmt.Fprintln(a.out, w)
	}
	l, err := a.LoadLibrary()
	if err != nil {
		return err
	}
	if len(l.Pending) > 0 {
		if err := a.offerPending(ctx, l.Pending); err != nil && ctx.Err() != nil {
			return err
		} else if err != nil {
			fmt.Fprintln(a.out, err)
		}
		if l, err = a.LoadLibrary(); err != nil {
			return err
		}
	}
	if len(l.Books) == 0 {
		if err := a.setup(ctx); err != nil {
			if errors.Is(err, errNoInput) {
				return errors.New("the library is empty; run \"readyshelf setup\" first")
			}
			return err
		}
		if l, err = a.LoadLibrary(); err != nil {
			return err
		}
		if len(l.Books) == 0 {
			return nil
		}
	}
	for _, b := range l.Books {
		if _, err := os.Stat(a.path(filepath.Base(b.File))); err != nil {
			fmt.Fprintf(a.out, "Warning: %s is missing from %s\n", b.File, a.dir)
		}
	}
	if err := checkPortFree(port, lan); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- a.serve(ctx, reader, port, lan); cancel() }()

	if waitUntilUp(ctx, port) {
		url := fmt.Sprintf("http://localhost:%d/", port)
		fmt.Fprintf(a.out, "Your library is open at %s\n", url)
		if lan {
			for _, u := range lanAddresses(port) {
				fmt.Fprintf(a.out, "On other devices: %s\n", u)
			}
		}
		if browser {
			openBrowser(url)
		}
		a.offerUpdates(ctx)
		if ctx.Err() == nil {
			fmt.Fprintln(a.out, "Press Ctrl+C to close the library.")
		}
	} else {
		cancel()
	}
	return <-served
}

// offerPending asks about downloads that were chosen but interrupted.
func (a *App) offerPending(ctx context.Context, keys []string) error {
	fmt.Fprintf(a.out, "These downloads did not finish:\n  %s\n", strings.Join(keys, "\n  "))
	answer, err := a.ask(ctx, "[c]ontinue them, [n]ot now, [f]orget them: ")
	if errors.Is(err, errNoInput) {
		return nil
	} else if err != nil {
		return err
	}
	switch strings.ToLower(answer) {
	case "c", "continue":
		books, err := a.FetchCatalog(ctx)
		if err != nil {
			return fmt.Errorf("could not continue the downloads now: %w", err)
		}
		var found []Book
		for _, b := range books {
			if slices.Contains(keys, b.Key()) {
				found = append(found, b)
			}
		}
		if len(found) < len(keys) {
			fmt.Fprintln(a.out, "Kiwix no longer offers some of them; those are skipped.")
		}
		return a.installAll(ctx, found)
	case "f", "forget":
		return a.changeLibrary(func(l *Library) {
			for _, k := range keys {
				l.dropPending(k)
				a.removeParts(k)
			}
		})
	}
	return nil
}

// offerUpdates checks at launch and changes nothing without a clear yes. Being
// offline is normal for this app, so failures are only mentioned.
func (a *App) offerUpdates(ctx context.Context) {
	updates, err := a.check(ctx)
	if err != nil {
		return
	}
	for _, u := range updates {
		if u.Skipped {
			continue
		}
		answer, err := a.ask(ctx, fmt.Sprintf("Update %s to %s? This downloads %s. [u]pdate, [n]ot now, [s]kip this version: ",
			u.Old.Key(), u.New.Version, humanSize(u.New.Size)))
		if err != nil {
			return
		}
		switch strings.ToLower(answer) {
		case "u", "update":
			if err := a.install(ctx, u.New); err != nil {
				fmt.Fprintln(a.out, "Not updated:", err)
			}
		case "s", "skip":
			if err := a.skip(u); err != nil {
				fmt.Fprintln(a.out, "Could not save that choice:", err)
			}
		}
	}
}

func (a *App) skip(u Update) error {
	return a.changeLibrary(func(l *Library) {
		if b := l.Find(u.Old.Key()); b != nil {
			b.Skipped = u.New.Version
		}
	})
}

func (a *App) check(ctx context.Context) ([]Update, error) {
	l, err := a.LoadLibrary()
	if err != nil {
		return nil, err
	}
	books, err := a.FetchCatalog(ctx)
	if err != nil {
		fmt.Fprintln(a.out, "Could not check for newer versions. Your library still works offline.")
		return nil, err
	}
	updates, missing := findUpdates(l, books)
	for _, u := range updates {
		note := ""
		if u.Skipped {
			note = " (skipped)"
		}
		fmt.Fprintf(a.out, "%s: you have %s, %s is available (%s)%s\n", u.Old.Key(), u.Old.Version, u.New.Version, humanSize(u.New.Size), note)
	}
	for _, m := range missing {
		fmt.Fprintf(a.out, "%s: no longer offered by Kiwix, so it cannot be updated. Your copy still works.\n", m.Key())
	}
	if len(updates) == 0 {
		fmt.Fprintln(a.out, "No newer versions available.")
	}
	return updates, nil
}

// install downloads a book, then replaces any older version of it. The old
// version stays in place and readable until the new one has been verified,
// unless the drive cannot hold both and the user agrees to delete it first.
func (a *App) install(ctx context.Context, b Book) error {
	return a.installBook(ctx, b, false)
}

// installBook with again set downloads even a version that is already there,
// to repair a damaged file.
func (a *App) installBook(ctx context.Context, b Book, again bool) error {
	return a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		a.cleanObsolete(l)
		old := l.Find(b.Key())
		if !again && old != nil && old.Version >= b.Version {
			if _, err := os.Stat(a.path(old.File)); err == nil {
				fmt.Fprintf(a.out, "%s %s is already installed.\n", b.Key(), old.Version)
				l.dropPending(b.Key())
				return a.saveLibrary(l)
			}
		}
		fmt.Fprintf(a.out, "Downloading %s %s (%s)\n", b.Key(), b.Version, humanSize(b.Size))
		size, sum, mirrors, err := a.fetchMetalink(ctx, b)
		if err != nil {
			return err
		}
		if err := a.checkFileSize(b.File, size); err != nil {
			return err
		}
		if old != nil {
			deleted, err := a.makeRoom(ctx, l, *old, b, size)
			if err != nil {
				return err
			}
			if deleted {
				old = nil
			}
		}
		if err := a.download(ctx, b, size, sum, mirrors); err != nil {
			return err
		}
		now := Installed{Name: b.Name, Edition: b.Edition, Version: b.Version, File: b.File, Size: size, SHA256: sum}
		oldFile := ""
		if old != nil {
			oldFile, *old = old.File, now
		} else {
			l.Books = append(l.Books, now)
		}
		l.dropPending(b.Key())
		a.removeParts(b.Key())
		fmt.Fprintf(a.out, "Verified and installed %s %s.\n", b.Key(), b.Version)
		if oldFile != "" && oldFile != b.File {
			return a.retire(l, oldFile)
		}
		return a.saveLibrary(l)
	})
}

// makeRoom offers to delete the old copy when the drive cannot hold both. It
// does nothing, and asks nothing, when there is room.
func (a *App) makeRoom(ctx context.Context, l *Library, old Installed, b Book, size int64) (bool, error) {
	free, ok := a.freeSpace(a.dir)
	if !ok {
		return false, nil
	}
	var have, oldSize int64
	if st, err := os.Stat(a.path(b.File + ".part")); err == nil {
		have = st.Size()
	}
	if st, err := os.Stat(a.path(old.File)); err == nil {
		oldSize = st.Size()
	}
	need := size - have
	if free >= need || free+oldSize < need || a.in == nil {
		return false, nil // enough room, or deleting would not help
	}
	fmt.Fprintf(a.out, "\nThere is not room to keep both copies of %s.\nWARNING: if you delete the old copy (%s) first and the download fails or you\nlose the internet, you will NOT have %s until a download finishes.\n", b.Key(), old.Version, b.Key())
	yes, err := a.confirm(ctx, "Delete the old copy first?")
	if errors.Is(err, errNoInput) {
		return false, nil
	}
	if err != nil || !yes {
		return false, err
	}
	// Remember the download before deleting, so it is offered again if it fails.
	l.Books = slices.DeleteFunc(l.Books, func(x Installed) bool { return x.Key() == old.Key() })
	if !slices.Contains(l.Pending, b.Key()) {
		l.Pending = append(l.Pending, b.Key())
	}
	return true, a.retire(l, old.File)
}

// installAll keeps going after a failure, so one bad item does not cost the
// rest. It first notes every choice, so an interruption loses none of them.
func (a *App) installAll(ctx context.Context, books []Book) error {
	if len(books) == 0 {
		return nil
	}
	err := a.changeLibrary(func(l *Library) {
		for _, b := range books {
			if !slices.Contains(l.Pending, b.Key()) {
				l.Pending = append(l.Pending, b.Key())
			}
		}
	})
	if err != nil {
		return err
	}
	failed := 0
	for _, b := range books {
		if err := a.install(ctx, b); err != nil {
			if ctx.Err() != nil {
				return err
			}
			failed++
			fmt.Fprintf(a.out, "%s: %v\n", b.Key(), err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d downloads did not finish", failed, len(books))
	}
	return nil
}

func (a *App) installNames(ctx context.Context, names []string, edition string) error {
	books, err := a.FetchCatalog(ctx)
	if err != nil {
		return err
	}
	var chosen []Book
	for _, n := range names {
		b, err := findBook(books, n, edition)
		if err != nil {
			return err
		}
		chosen = append(chosen, b)
	}
	return a.installAll(ctx, chosen)
}

// findInstalled accepts the same names as install.
func findInstalled(l *Library, name string) (Installed, error) {
	var found []Installed
	for _, b := range l.Books {
		if strings.EqualFold(b.Key(), name) {
			return b, nil
		}
		if strings.EqualFold(b.Name, name) || strings.EqualFold(Book{Name: b.Name}.Code(), name) {
			found = append(found, b)
		}
	}
	switch len(found) {
	case 0:
		return Installed{}, fmt.Errorf("%q is not installed; see \"readyshelf installed\"", name)
	case 1:
		return found[0], nil
	}
	return Installed{}, fmt.Errorf("%q matches several items; use a full name from \"readyshelf installed\"", name)
}

func (a *App) updateNames(ctx context.Context, names []string) error {
	l, err := a.LoadLibrary()
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, n := range names {
		b, err := findInstalled(l, n)
		if err != nil {
			return err
		}
		wanted[b.Key()] = true
	}
	updates, err := a.check(ctx)
	if err != nil {
		return err
	}
	var books []Book
	for _, u := range updates {
		if len(names) == 0 && !u.Skipped || wanted[u.Old.Key()] {
			books = append(books, u.New)
		}
	}
	return a.installAll(ctx, books)
}

func (a *App) remove(names []string) error {
	return a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		for _, n := range names {
			b, err := findInstalled(l, n)
			if err != nil {
				return err
			}
			var keep []Installed
			for _, x := range l.Books {
				if x.Key() != b.Key() {
					keep = append(keep, x)
				}
			}
			l.Books = keep
			if err := a.retire(l, b.File); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Removed %s.\n", b.Key())
		}
		return nil
	})
}

func (a *App) printInstalled() error {
	l, err := a.LoadLibrary()
	if err != nil {
		return err
	}
	if len(l.Books) == 0 {
		fmt.Fprintln(a.out, "Nothing installed yet. Run \"readyshelf setup\".")
	}
	for _, b := range l.Books {
		fmt.Fprintf(a.out, "%-45s %-9s %9s\n", b.Key(), b.Version, humanSize(b.Size))
	}
	return nil
}

func (a *App) printLanguages(ctx context.Context) error {
	books, err := a.FetchCatalog(ctx)
	if err != nil {
		return err
	}
	names, _ := a.FetchLanguageNames(ctx)
	fmt.Fprintf(a.out, "%-14s %-26s %10s %10s %10s\n", "CODE", "LANGUAGE", "IMAGES", "NO IMAGES", "INTROS")
	sizes, lang := map[string]map[string]string{}, map[string]string{}
	for _, b := range books {
		if c := b.Code(); c != "" {
			if sizes[c] == nil {
				sizes[c] = map[string]string{}
			}
			sizes[c][b.Edition], lang[c] = humanSize(b.Size), names[b.Language]
		}
	}
	codes := make([]string, 0, len(sizes))
	for c := range sizes {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		fmt.Fprintf(a.out, "%-14s %-26s %10s %10s %10s\n", c, lang[c], sizes[c]["maxi"], sizes[c]["nopic"], sizes[c]["mini"])
	}
	return nil
}

func (a *App) search(ctx context.Context, words []string) error {
	books, err := a.FetchCatalog(ctx)
	if err != nil {
		return err
	}
	for _, b := range books {
		text, match := strings.ToLower(b.Key()+" "+b.Title), true
		for _, w := range words {
			match = match && strings.Contains(text, strings.ToLower(w))
		}
		if match {
			fmt.Fprintf(a.out, "%-50s %10s  %s\n", b.Key(), humanSize(b.Size), b.Title)
		}
	}
	return nil
}
