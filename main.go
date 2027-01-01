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
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

// version is set by packaging/build.sh for releases.
var version = "dev"

// releaseAPI and extraReleaseKey are changed only by the tests that update a
// built program for real.
var (
	releaseAPI      = defaultReleaseURL
	extraReleaseKey string
)

const defaultEdition = "nopic"

const usage = `ReadyShelf: Wikipedia and emergency references that work offline

Usage: readyshelf [command]

  (no command)        Open ReadyShelf in your web browser, to read and to add,
                      update or remove items. Nothing changes without a yes.
  setup               Choose Wikipedia languages, maps and emergency resources
  languages           List Wikipedia languages with sizes
  search WORDS        Search everything Kiwix offers
  install NAME...     Download by language code or name: install fr maps_en_canada
  check               Show which installed items have newer versions
  self-update         Download a newer ReadyShelf package on Linux, and show
                      how to install it
  update [NAME...]    Update everything, or only the named items
  remove NAME...      Delete installed items
  verify [NAME...]    Check installed files for damage
  installed           List installed items
  plan                Save a blank household plan to print and fill in
  radio               Save the radio guide to print
  password [off]      Set or remove the password for managing this library
                      from other devices (used with --lan)
  checklist           Show a summary of Canada's digital disruption advice
                      (add --save to keep the official PDF offline)

Options:
  --dir PATH          Library folder (or set READYSHELF_DIR)
  --to PATH           With setup or install: folder for new downloads, such as
                      one on an external drive. It is remembered.
  --edition NAME      maxi (images), nopic (no images) or mini (introductions)
  --port N            Port for ReadyShelf, default 8090 (content uses N+1)
  --lan               Let other devices on your network read the library
  --no-browser        Do not open a browser
  --save              With checklist: download the official PDF
`

// App holds settings and everything tests need to replace.
type App struct {
	dir           string
	catalogURL    string
	releaseURL    string // GitHub's releases; empty to never ask
	version       string // of this program
	checklistURL  string
	client        *http.Client
	in            *input
	out           io.Writer
	retryDelay    time.Duration
	deleteRetries int
	onProgress    func(done, total int64)
	// deleteFirst lists items whose old copy the user agreed, on a web page,
	// to delete before downloading.
	deleteFirst map[string]bool
	// saveTo is the folder chosen for new downloads; empty means the last one.
	saveTo    string
	rename    func(from, to string) error
	freeSpace func(dir string) (int64, bool)
	isFAT32   func(dir string) bool
	drives    func() []string // the extra drives now connected
	guides    []Book          // PDFs offered beside the Kiwix catalog

	// For updating ReadyShelf itself. The zero values are the usual ones,
	// apart from releaseKeys: without a key nothing is installed.
	releaseKeys string
	argv        []string // the options this program was started with
	exe         string   // the program, if not the one running
	runSetup    func(installer, dir string) error
	startLimit  time.Duration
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
	if len(os.Args) == 3 && os.Args[1] == readPDFCommand {
		os.Exit(readPDFChild(os.Args[2], os.Stdout))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "readyshelf:", err)
		if !startedByUpdate { // the program that started it says what happened
			showError(err)
		}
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

// fullPath adds what a path leaves out. Kiwix's reader cannot open a Windows
// path that lacks a drive letter, such as \library.
func fullPath(dir string) string {
	if full, err := filepath.Abs(dir); err == nil {
		return full
	}
	return dir
}

func run(ctx context.Context, argv []string) error {
	flags := flag.NewFlagSet("readyshelf", flag.ContinueOnError)
	flags.Usage = func() { fmt.Print(usage) }
	dir := flags.String("dir", defaultDir(), "")
	to := flags.String("to", "", "")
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

	// Opened with a double-click, ReadyShelf needs no window on Windows: its icon
	// shows that it is running. Everything else talks in one.
	if len(args) == 0 && !*noBrowser {
		dropConsole()
	} else {
		needConsole()
	}

	a := &App{
		dir: fullPath(*dir), catalogURL: defaultCatalogURL,
		releaseURL: releaseAPI, version: version,
		releaseKeys: releaseKeys + "\n" + extraReleaseKey, argv: argv,
		checklistURL: checklistPDF,
		client:       http.DefaultClient, out: os.Stdout,
		retryDelay: 5 * time.Second, deleteRetries: 20, rename: os.Rename,
		freeSpace: freeSpace, isFAT32: isFAT32, drives: drives, guides: builtinGuides,
	}
	if path := cleanPath(*to); path != "" {
		a.saveTo = fullPath(path)
	}
	a.reconnect()
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "", "setup", "install", "update", "verify", "password":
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
		if !*noBrowser && !startedByUpdate && runApart() {
			return nil
		}
		err := a.open(ctx, *port, *lan, !*noBrowser)
		if err != nil && ctx.Err() == nil && *noBrowser && runtime.GOOS == "windows" && !startedByUpdate {
			// Started from a shortcut, the window would close before anyone could
			// read the message. Without --no-browser, showError shows it.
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
		a.reportRelease(ctx)
		_, err := a.check(ctx)
		return err
	case "update":
		return a.updateNames(ctx, args)
	case "self-update":
		return a.selfUpdate(ctx)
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
	case "radio":
		return a.saveRadioGuide()
	case "password":
		return a.passwordCommand(ctx, args)
	case "help":
		fmt.Fprint(a.out, usage)
		return nil
	}
	return fmt.Errorf("unknown command %q; run \"readyshelf help\"", command)
}

// open is what a plain "readyshelf" does: serve the pages and the library.
// Every question is asked in the browser; nothing changes without a yes there.
func (a *App) open(ctx context.Context, port int, lan, browser bool) error {
	reader, err := findReader()
	if err != nil {
		return err
	}
	warning := readerWarning(ctx, reader)
	if warning != "" {
		fmt.Fprintln(a.out, warning)
	}
	l, err := a.LoadLibrary()
	if err != nil {
		return err
	}
	for _, b := range l.Books {
		name, connected := a.locate(l, b)
		if !connected {
			fmt.Fprintf(a.out, "Note: %s is on a drive that is not connected (%s)\n", b.Key(), l.Folders[b.Folder])
		} else if _, err := os.Stat(name); err != nil {
			fmt.Fprintf(a.out, "Warning: %s is missing from %s\n", b.File, filepath.Dir(name))
		}
	}

	// A second double-click should show ReadyShelf, not an error.
	if running, theirs := a.alreadyRunning(ctx, port); running {
		url := fmt.Sprintf("http://localhost:%d/", port)
		if browser && !startedByUpdate {
			openBrowser(url) // also where its Close button is
		}
		if theirs != a.version {
			return otherCopy(theirs)
		}
		fmt.Fprintf(a.out, "ReadyShelf is already open at %s\n", url)
		return nil
	}

	outer := ctx // ends only when this program is told to stop
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	s := newWeb(a, port, port+1, lan)
	s.warning = warning
	if browser {
		s.quit = quit // a service run with --no-browser has no Close button
	}
	stopTray := func() {}
	err = s.run(ctx, reader, func(url string) {
		fmt.Fprintf(a.out, "Your library is open at %s\n", url)
		if lan {
			for _, u := range lanAddresses(port) {
				fmt.Fprintf(a.out, "On other devices: %s\n", u)
			}
			if _, ok := a.loadPassword(); !ok {
				fmt.Fprintln(a.out, "Other devices can read only. To manage from them, run \"readyshelf password\".")
			}
		}
		if browser && !startedByUpdate { // the page that asked is still open
			openBrowser(url)
		}
		if browser {
			fmt.Fprintln(a.out, "To close ReadyShelf, press Ctrl+C or use the button on its pages.")
			stopTray = s.startTray(newTray)
		} else {
			fmt.Fprintln(a.out, "To close ReadyShelf, press Ctrl+C.")
		}
	})
	// Everything has ended. A version started below shows an icon of its own.
	stopTray()
	if p := s.pendingRestart(); p != nil {
		if err != nil || outer.Err() != nil {
			p.lock.Close()
			return err
		}
		return a.restart(outer, p, port)
	}
	return err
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
		fmt.Fprintln(a.out, offlineNote)
		return nil, err
	}
	return a.reportUpdates(l, books), nil
}

const offlineNote = "Could not check for newer versions. Your library still works offline."

func (a *App) reportUpdates(l *Library, books []Book) []Update {
	updates, missing := findUpdates(l, books)
	for _, u := range updates {
		note := ""
		if u.Skipped {
			note = " (skipped)"
		}
		fmt.Fprintf(a.out, "%s: you have %s, %s is available (%s)%s\n", u.Old.Key(), u.Old.Version, u.New.Version, humanSize(u.New.Size), note)
	}
	for _, m := range missing {
		fmt.Fprintf(a.out, "%s: no longer offered, so it cannot be updated. Your copy still works.\n", m.Key())
	}
	if len(updates) == 0 {
		fmt.Fprintln(a.out, "No newer versions available.")
	}
	return updates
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
		a.relocate(l)
		a.cleanObsolete(l)
		// An update goes where the item already is, and nowhere else.
		old := l.Find(b.Key())
		id := l.PendingFolders[b.Key()]
		if old != nil {
			id = old.Folder
		}
		dir, connected := a.folder(l, id)
		if !again && old != nil && old.Version >= b.Version {
			note := ""
			if !connected {
				note = " on a drive that is not connected"
			}
			if !connected || a.present(l, *old) {
				fmt.Fprintf(a.out, "%s %s is already installed%s.\n", b.Key(), old.Version, note)
				l.dropPending(b.Key())
				return a.saveLibrary(l)
			}
		}
		if !connected {
			return a.notConnected(l, b.Key(), id)
		}
		fmt.Fprintf(a.out, "Downloading %s %s (%s)\n", b.Key(), b.Version, humanSize(b.Size))
		size, sum, mirrors, err := a.fetchMetalink(ctx, b)
		if err != nil {
			return err
		}
		if err := a.checkFileSize(dir, b.File, size); err != nil {
			return err
		}
		if old != nil {
			deleted, err := a.makeRoom(ctx, l, dir, *old, b, size)
			if err != nil {
				return err
			}
			if deleted {
				old = nil
			}
		}
		var release func() error
		var books []Installed // as they were before release
		unfinished := slices.Contains(l.Pending, b.Key())
		if old != nil && old.File == b.File {
			// Taking the item off the list makes the running reader close it.
			// It is noted as unfinished in case ReadyShelf stops just then.
			release = func() error {
				a.describeFolders(l) // so the folder is still recognised once emptied
				books = slices.Clone(l.Books)
				l.Books = slices.DeleteFunc(l.Books, func(x Installed) bool { return x.Key() == b.Key() })
				l.addPending(b.Key(), id)
				return a.saveLibrary(l)
			}
		}
		err = a.download(ctx, dir, b, size, sum, mirrors, release)
		if books != nil {
			l.Books = books
			old = l.Find(b.Key())
		}
		if err != nil {
			if books != nil {
				if !unfinished {
					l.dropPending(b.Key())
				}
				err = errors.Join(err, a.saveLibrary(l))
			}
			return err
		}
		now := Installed{Name: b.Name, Title: b.Title, Edition: b.Edition, Version: b.Version, File: b.File, Size: size, SHA256: sum, Folder: id}
		oldFile := ""
		if old != nil {
			oldFile, *old = old.File, now
		} else {
			l.Books = append(l.Books, now)
		}
		// A deletion still waiting must not take the file just downloaded.
		l.Obsolete = slices.DeleteFunc(l.Obsolete, func(f string) bool { return f == entry(id, b.File) })
		l.dropPending(b.Key())
		a.removeAllParts(l, b.Key())
		fmt.Fprintf(a.out, "Verified and installed %s %s.\n", b.Key(), b.Version)
		if oldFile != "" && oldFile != b.File {
			return a.retire(l, entry(id, oldFile))
		}
		return a.saveLibrary(l)
	})
}

// makeRoom offers to delete the old copy when the drive cannot hold both. It
// does nothing, and asks nothing, when there is room.
func (a *App) makeRoom(ctx context.Context, l *Library, dir string, old Installed, b Book, size int64) (bool, error) {
	free, ok := a.freeSpace(dir)
	if !ok {
		return false, nil
	}
	var have, oldSize int64
	if st, err := os.Stat(filepath.Join(dir, b.File+".part")); err == nil {
		have = st.Size()
	}
	if st, err := os.Stat(filepath.Join(dir, old.File)); err == nil {
		oldSize = st.Size()
	}
	need := size - have
	agreed := a.deleteFirst[b.Key()]
	if free >= need || free+oldSize < need || a.in == nil && !agreed {
		return false, nil // enough room, or deleting would not help
	}
	fmt.Fprintf(a.out, "\nThere is not room to keep both copies of %s.\nWARNING: if you delete the old copy (%s) first and the download fails or you\nlose the internet, you will NOT have %s until a download finishes.\n", b.Key(), old.Version, b.Key())
	if !agreed {
		yes, err := a.confirm(ctx, "Delete the old copy first?")
		if errors.Is(err, errNoInput) {
			return false, nil
		}
		if err != nil || !yes {
			return false, err
		}
	}
	// Remember the download before deleting, so it is offered again if it fails.
	a.describeFolders(l) // so the folder is still recognised once emptied
	l.Books = slices.DeleteFunc(l.Books, func(x Installed) bool { return x.Key() == old.Key() })
	l.addPending(b.Key(), old.Folder)
	return true, a.retire(l, entry(old.Folder, old.File))
}

// noteChoices records every chosen download, and the folder each is for, before
// any starts, so an interruption loses none of them.
func (a *App) noteChoices(books []Book) error {
	return a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		a.relocate(l)
		var chosen *string
		for _, b := range books {
			key := b.Key()
			folder, unfinished := l.PendingFolders[key], slices.Contains(l.Pending, key)
			switch {
			case l.Find(key) != nil:
				folder = "" // it stays where it is
			case a.saveTo != "":
				if chosen == nil {
					id, err := a.useFolder(l, a.saveTo)
					if err != nil {
						return err
					}
					chosen, l.LastFolder = &id, id
				}
				folder = *chosen
			case !unfinished:
				folder = l.LastFolder
			}
			l.addPending(key, folder)
		}
		return a.saveLibrary(l)
	})
}

// installAll keeps going after a failure, so one bad item does not cost the
// rest.
func (a *App) installAll(ctx context.Context, books []Book) error {
	if len(books) == 0 {
		return nil
	}
	if err := a.noteChoices(books); err != nil {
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
			if _, ok := a.folder(l, u.Old.Folder); !ok {
				fmt.Fprintf(a.out, "%s was not updated: its drive is not connected.\n", u.Old.Key())
				continue
			}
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
		a.relocate(l)
		for _, n := range names {
			b, err := findInstalled(l, n)
			if err != nil {
				return err
			}
			_, connected := a.folder(l, b.Folder)
			a.describeFolders(l) // so the folder is still recognised once emptied
			l.Books = slices.DeleteFunc(l.Books, func(x Installed) bool { return x.Key() == b.Key() })
			if err := a.retire(l, entry(b.Folder, b.File)); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Removed %s.\n", b.Key())
			if !connected {
				fmt.Fprintln(a.out, "Its drive is not connected. The file will be deleted the next time it is.")
			}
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
		where := ""
		if b.Folder != "" {
			where = "  " + l.Folders[b.Folder]
			if _, ok := a.folder(l, b.Folder); !ok {
				where += " (not connected)"
			}
		}
		fmt.Fprintf(a.out, "%-45s %-9s %9s%s\n", b.Key(), b.Version, humanSize(b.Size), where)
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

func (a *App) passwordCommand(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "off" {
		if err := a.removePassword(); err != nil {
			return err
		}
		fmt.Fprintln(a.out, "Password removed. Other devices can now only read.")
		return nil
	}
	if len(args) > 0 {
		return errors.New("run \"readyshelf password\" and type the password when asked, or \"readyshelf password off\"")
	}
	restore := hideTyping()
	defer restore()
	first, err := a.ask(ctx, "New password (8 characters or more): ")
	if err != nil {
		return err
	}
	again, err := a.ask(ctx, "\nType it again: ")
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out)
	if first != again {
		return errors.New("the two did not match; nothing changed")
	}
	if err := a.setPassword(first); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "Password saved. It protects managing from other devices; this computer does not need it.")
	return nil
}

// hideTyping stops the terminal showing a password, where "stty" exists. On
// Windows the password stays visible while typed.
func hideTyping() (restore func()) {
	stty := func(arg string) error {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		return c.Run()
	}
	if runtime.GOOS == "windows" || stty("-echo") != nil {
		return func() {}
	}
	return func() { stty("echo") }
}
