package main

// The list of what is in a Kiwix download. The pages themselves are packed in
// a way that only the reader can open, but the list is not.

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
)

type zimItem struct{ Path, Title, Type string }

var errZIM = errors.New("this download cannot be listed")

const zimMost = 20_000_000 // items; the largest downloads have fewer

// zimItems lists the PDFs, web pages, videos and data files.
func zimItems(name string) ([]zimItem, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	le := binary.LittleEndian
	head := make([]byte, 80)
	if _, err := io.ReadFull(f, head); err != nil || le.Uint32(head) != 72173914 {
		return nil, errZIM
	}
	oldNames := le.Uint16(head[6:]) == 0 // then paths begin with their kind, such as A/
	count, listAt, typesAt := int(le.Uint32(head[24:])), int64(le.Uint64(head[32:])), int64(le.Uint64(head[56:]))
	if count > zimMost {
		return nil, errZIM
	}
	raw := make([]byte, 16<<10)
	n, _ := f.ReadAt(raw, typesAt)
	raw, _, _ = bytes.Cut(raw[:n], []byte{0, 0})
	types := strings.Split(string(raw), "\x00")

	st, err := f.Stat()
	if err != nil || int64(count)*8 > st.Size() {
		return nil, errZIM
	}
	list := make([]byte, count*8)
	if _, err := f.ReadAt(list, listAt); err != nil {
		return nil, errZIM
	}
	places := make([]int64, count)
	for i := range places {
		places[i] = int64(le.Uint64(list[i*8:]))
	}
	slices.Sort(places) // reading in order is much faster from a disk

	var out []zimItem
	window, from := make([]byte, 0, 256<<10), int64(0)
	for _, at := range places {
		const longest = 4 << 10
		if at < from || at+longest > from+int64(len(window)) {
			n, _ := f.ReadAt(window[:cap(window)], at)
			window, from = window[:n], at
		}
		b := window[min(at-from, int64(len(window))):]
		if len(b) < 17 {
			continue
		}
		kind, space := int(le.Uint16(b)), b[3]
		if kind >= len(types) || space != 'C' && space != 'A' && space != 'I' && space != '-' { // also skips links to other items
			continue
		}
		what, _, _ := strings.Cut(types[kind], ";")
		if what != "text/html" && what != "application/pdf" && what != "application/json" && !strings.HasPrefix(what, "video/") {
			continue
		}
		path, rest, ok := bytes.Cut(b[16:min(len(b), longest)], []byte{0})
		title, _, ok2 := bytes.Cut(rest, []byte{0})
		if !ok || !ok2 {
			continue
		}
		p := string(path)
		if oldNames {
			p = string(space) + "/" + p
		}
		out = append(out, zimItem{p, string(title), what})
	}
	slices.SortFunc(out, func(x, y zimItem) int { return cmp.Compare(x.Path, y.Path) })
	return out, nil
}
