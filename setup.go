package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// setup asks what to download. Nothing is downloaded before the final yes.
func (a *App) setup(ctx context.Context) error {
	fmt.Fprintln(a.out, "Loading the list of available downloads...")
	books, err := a.FetchCatalog(ctx)
	if err != nil {
		return fmt.Errorf("could not load the list of downloads (setup needs the internet): %w", err)
	}

	var chosen []Book
	for _, step := range []func(context.Context, []Book) ([]Book, error){a.askLanguages, a.askResources, a.askMaps} {
		picked, err := step(ctx, books)
		if err != nil {
			return err
		}
		chosen = append(chosen, picked...)
	}
	fmt.Fprintln(a.out, "\nCanada's Digital disruption checklist covers what a computer cannot: cash,")
	fmt.Fprintln(a.out, "paper records, a household plan and 72 hours of supplies.")
	wantChecklist, err := a.confirm(ctx, "Save the official PDF and a blank household plan to print?")
	if err != nil {
		return err
	}

	if len(chosen) > 0 {
		var total int64
		fmt.Fprintln(a.out, "\nTo download:")
		for _, b := range chosen {
			total += b.Size
			fmt.Fprintf(a.out, "  %-45s %10s\n", b.Key(), humanSize(b.Size))
		}
		dir, err := a.newDownloadsDir()
		if err != nil {
			return err
		}
		for _, b := range chosen {
			if err := a.checkFileSize(dir, b.Key(), b.Size); err != nil {
				return err
			}
		}
		fmt.Fprintf(a.out, "Total %s, into %s", humanSize(total), dir)
		if free, ok := a.freeSpace(existing(dir)); ok {
			fmt.Fprintf(a.out, " (%s free)", humanSize(free))
			if free < total {
				fmt.Fprintln(a.out)
				return fmt.Errorf("not enough space; choose less, or use another drive with --to")
			}
		}
		fmt.Fprintln(a.out)
		if ok, err := a.confirm(ctx, "Start downloading?"); err != nil {
			return err
		} else if !ok {
			chosen = nil
		}
	}
	if wantChecklist {
		if err := a.savePlan(); err != nil {
			fmt.Fprintln(a.out, err)
		}
		if err := a.saveChecklist(ctx); err != nil {
			fmt.Fprintln(a.out, err)
		}
	}
	return a.installAll(ctx, chosen)
}

// newDownloadsDir is where setup will save: the folder given with --to, or the
// one used last.
func (a *App) newDownloadsDir() (string, error) {
	if a.saveTo != "" {
		if sameFolder(a.saveTo, a.dir) {
			return a.dir, nil
		}
		return a.saveTo, checkFolder(a.saveTo)
	}
	l, err := a.LoadLibrary()
	if err != nil {
		return "", err
	}
	dir, ok := a.folder(l, l.LastFolder)
	if !ok {
		return "", fmt.Errorf("the folder you used last (%s) is not connected; connect it, or choose another with --to", l.Folders[l.LastFolder])
	}
	return dir, nil
}

func (a *App) askLanguages(ctx context.Context, books []Book) ([]Book, error) {
	for {
		answer, err := a.ask(ctx, "\nWhich Wikipedia languages? Type codes such as \"en fr\", ? for the list, or Enter for none: ")
		if err != nil {
			return nil, err
		}
		if answer == "?" {
			if err := a.printLanguages(ctx); err != nil {
				fmt.Fprintln(a.out, err)
			}
			continue
		}
		var chosen []Book
		ok := true
		for _, code := range splitAnswer(answer) {
			var editions []Book
			for _, b := range books {
				if strings.EqualFold(b.Code(), code) {
					editions = append(editions, b)
				}
			}
			if len(editions) == 0 {
				fmt.Fprintf(a.out, "There is no Wikipedia with the code %q.\n", code)
				ok = false
				break
			}
			picked, err := a.pick(ctx, "Wikipedia ("+code+"): which edition?", editions, func(b Book) string { return editionName(b.Edition) })
			if err != nil {
				return nil, err
			}
			chosen = append(chosen, picked...)
		}
		if ok {
			return chosen, nil
		}
	}
}

func (a *App) askResources(ctx context.Context, books []Book) ([]Book, error) {
	fmt.Fprintln(a.out, "\nWould you like other resources for an emergency? Choose any, or press Enter to skip.")
	byKey := map[string]Book{}
	for _, b := range books {
		byKey[b.Key()] = b
	}
	var chosen []Book
	for _, t := range topics {
		var available []Book
		about := map[string]string{}
		for _, r := range t.Resources {
			key := bookKey(r.Name, r.Edition)
			if b, ok := byKey[key]; ok {
				available = append(available, b)
				about[key] = r.About
			}
		}
		title := t.Title
		if t.Note != "" && len(available) > 0 {
			title += "\n" + t.Note
		}
		picked, err := a.pick(ctx, title, available, func(b Book) string { return about[b.Key()] })
		if err != nil {
			return nil, err
		}
		chosen = append(chosen, picked...)
	}
	return chosen, nil
}

// askMaps offers the whole world first, then single countries or regions.
func (a *App) askMaps(ctx context.Context, books []Book) ([]Book, error) {
	for _, b := range books {
		if b.Name != worldMap {
			continue
		}
		yes, err := a.confirm(ctx, fmt.Sprintf("\nDownload an offline map of the whole world, with roads and landmarks? It is %s.", humanSize(b.Size)))
		if err != nil {
			return nil, err
		}
		if yes {
			return []Book{b}, nil
		}
	}
	return a.askRegionMap(ctx, books)
}

func (a *App) askRegionMap(ctx context.Context, books []Book) ([]Book, error) {
	for {
		answer, err := a.ask(ctx, "\nOffline map of one area: type a country or region such as Canada, or Enter for none: ")
		if err != nil || answer == "" {
			return nil, err
		}
		var found []Book
		for _, b := range books {
			if strings.HasPrefix(b.Name, mapPrefix) && b.Name != worldMap &&
				(strings.Contains(strings.ToLower(b.Title), strings.ToLower(answer)) ||
					strings.Contains(b.Name, strings.ReplaceAll(strings.ToLower(answer), " ", "-"))) {
				found = append(found, b)
			}
		}
		if len(found) == 0 {
			fmt.Fprintf(a.out, "No map matches %q.\n", answer)
			continue
		}
		return a.pick(ctx, "Maps", found, func(b Book) string { return b.Title })
	}
}

// pick shows a numbered menu and returns the chosen books.
func (a *App) pick(ctx context.Context, title string, books []Book, label func(Book) string) ([]Book, error) {
	if len(books) == 0 {
		return nil, nil
	}
	fmt.Fprintf(a.out, "\n%s\n", title)
	for i, b := range books {
		fmt.Fprintf(a.out, "  %d. %s (%s, %s)\n", i+1, label(b), humanSize(b.Size), b.Version)
	}
	for {
		answer, err := a.ask(ctx, "Numbers to download, or Enter for none: ")
		if err != nil {
			return nil, err
		}
		picked, ok := parseChoice(answer, len(books))
		if !ok {
			fmt.Fprintf(a.out, "Please type numbers from 1 to %d, for example: 1 2\n", len(books))
			continue
		}
		var out []Book
		for _, i := range picked {
			out = append(out, books[i])
		}
		return out, nil
	}
}

func splitAnswer(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' })
}

func parseChoice(s string, n int) ([]int, bool) {
	var out []int
	seen := map[int]bool{}
	for _, f := range splitAnswer(s) {
		i, err := strconv.Atoi(f)
		if err != nil || i < 1 || i > n {
			return nil, false
		}
		if !seen[i] {
			seen[i] = true
			out = append(out, i-1)
		}
	}
	return out, true
}

func editionName(e string) string {
	switch e {
	case "maxi":
		return "Full articles with images"
	case "nopic":
		return "Full articles without images"
	case "mini":
		return "Introductions only"
	}
	return "Standard"
}
