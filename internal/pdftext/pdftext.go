// Package pdftext reads the text in PDF files, for searching. It knows enough
// for manuals in English and other languages written with separate letters from
// left to right. It does not read pictures of text.
//
// A PDF can come from anywhere, so nothing in one is trusted: damaged parts are
// passed over, and there are limits on time and memory. A mistake here could
// still take too long, so callers run it in a process of its own.
package pdftext

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

const (
	maxObject  = 16 << 20 // bytes read for one object that is not a stream
	maxRaw     = 64 << 20 // one stream, packed
	maxStream  = 32 << 20 // one stream, unpacked
	maxTotal   = 1 << 30  // everything unpacked from one file, over time
	maxObjects = 2_000_000
	maxPages   = 10_000
	maxPage    = 1 << 20 // text on one page
	maxKept    = 3000    // objects remembered
)

var (
	ErrLimit    = errors.New("it is too large or took too long")
	ErrPassword = errors.New("it needs a password")
	errDamaged  = errors.New("it is damaged or not a PDF")
)

// Read calls page with the text of each page, in order. Whatever was read
// before an error is still good.
func Read(r io.ReaderAt, size int64, until time.Time, page func(text string) error) (err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case error:
			if err = errDamaged; errors.Is(r, ErrLimit) {
				err = ErrLimit
			}
		default:
			err = errDamaged
		}
	}()
	d, err := open(r, size, until)
	if err != nil {
		return err
	}
	for _, p := range d.pages() {
		text, stop := d.text(p)
		if err := page(text); err != nil {
			return err
		}
		if stop {
			return ErrLimit
		}
	}
	return nil
}

type place struct {
	off    int64
	packed []byte // or where it starts in an unpacked object stream
}

type doc struct {
	r        io.ReaderAt
	size     int64
	at       map[int]place
	last     int // the highest object number
	kept     map[int]any
	trailer  dict
	key      []byte
	aes, v5  bool
	unpacked int
	until    time.Time
	fonts    map[int]*font
}

func (d *doc) hurry() {
	if time.Now().After(d.until) {
		panic(ErrLimit)
	}
}

func (d *doc) read(off int64, n int) []byte {
	if off < 0 || off >= d.size {
		return nil
	}
	b := make([]byte, min(int64(n), d.size-off))
	n, _ = d.r.ReadAt(b, off)
	return b[:n]
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

// open finds every object by looking for it, not from the file's own table, so
// a damaged or cut-off file still gives what it has.
func open(r io.ReaderAt, size int64, until time.Time) (*doc, error) {
	d := &doc{r: r, size: size, at: map[int]place{}, kept: map[int]any{}, trailer: dict{}, until: until, fonts: map[int]*font{}}
	const step, before, after = 1 << 20, 64, 700
	var packs []int
	var trailers []int64
	for pos := int64(0); pos < size; pos += step {
		d.hurry()
		from := max(0, pos-before)
		b := d.read(from, int(pos-from)+step+after)
		end := int(pos-from) + step
		for i := int(pos - from); i < min(end, len(b)); {
			j := bytes.Index(b[i:], []byte("obj"))
			if j < 0 || i+j >= end {
				break
			}
			j += i
			i = j + 3
			num, ok := objectNumber(b[:j])
			if !ok {
				continue
			}
			if len(d.at) >= maxObjects {
				return nil, ErrLimit
			}
			d.at[num] = place{off: from + int64(j) + 3}
			d.last = max(d.last, num)
			head := b[j+3 : min(len(b), j+600)]
			if k := bytes.Index(head, []byte("endobj")); k >= 0 {
				head = head[:k]
			}
			if bytes.Contains(head, []byte("ObjStm")) {
				packs = append(packs, num)
			}
			if bytes.Contains(head, []byte("XRef")) {
				if s, ok := d.get(ref(num)).(*stream); ok {
					d.merge(s.d)
				}
				delete(d.kept, num)
			}
		}
		for i := int(pos - from); i < min(end, len(b)); {
			j := bytes.Index(b[i:], []byte("trailer"))
			if j < 0 || i+j >= end {
				break
			}
			i += j + 7
			trailers = append(trailers, from+int64(i))
		}
	}
	for _, off := range trailers[max(0, len(trailers)-100):] {
		if t, ok := d.object(place{off: off}, 0).(dict); ok {
			d.merge(t)
		}
	}
	if err := d.unlock(); err != nil {
		return nil, err
	}
	clear(d.kept)
	for _, num := range packs {
		s, ok := d.get(ref(num)).(*stream)
		if !ok || s.d["Type"] != name("ObjStm") {
			continue
		}
		data := d.unpack(s)
		first, ok := whole(d.num(s.d["First"]), len(data))
		if !ok {
			continue
		}
		l := &lexer{b: data[:first]}
		for {
			a, _ := l.next()
			o, more := l.next()
			if !more {
				break
			}
			id, ok1 := a.(float64)
			off, ok2 := o.(float64)
			n, ok3 := whole(id, 1e8)
			at, ok4 := whole(off, len(data)-first)
			if !ok1 || !ok2 || !ok3 || !ok4 {
				continue
			}
			if old, ok := d.at[n]; (!ok || old.packed != nil) && len(d.at) < maxObjects {
				d.at[n] = place{packed: data[first+at:]}
				d.last = max(d.last, n)
			}
		}
	}
	clear(d.kept)
	if len(d.at) == 0 {
		return nil, errDamaged
	}
	return d, nil
}

// whole turns a number from the file into one that is safe to use as a place.
func whole(f float64, limit int) (int, bool) {
	if !(f >= 0 && f < float64(limit)) {
		return 0, false
	}
	return int(f), true
}

// objectNumber reads the "12 0" that ends b.
func objectNumber(b []byte) (int, bool) {
	if bytes.HasSuffix(b, []byte("end")) {
		return 0, false
	}
	k := len(b)
	back := func(ok func(byte) bool) int {
		was := k
		for k > 0 && was-k < 30 && ok(b[k-1]) {
			k--
		}
		return was - k
	}
	back(space)
	if back(digit) == 0 || back(space) == 0 {
		return 0, false
	}
	end := k
	if n := back(digit); n == 0 || n > 8 {
		return 0, false
	}
	num := 0
	for _, c := range b[k:end] {
		num = num*10 + int(c-'0')
	}
	return num, num > 0
}

func (d *doc) merge(t dict) {
	for _, k := range []string{"Root", "Encrypt", "ID"} {
		if v, ok := t[k]; ok {
			d.trailer[k] = v
		}
	}
}

// get follows references to the thing itself.
func (d *doc) get(v any) any {
	for range 10 {
		r, ok := v.(ref)
		if !ok {
			return v
		}
		n := int(r)
		if v, ok = d.kept[n]; ok {
			continue
		}
		p, ok := d.at[n]
		if !ok {
			return nil
		}
		if v = d.object(p, n); len(d.kept) < maxKept {
			d.kept[n] = v
		}
	}
	return nil
}

func (d *doc) object(p place, num int) any {
	b, all := p.packed, true
	if b == nil {
		b = d.read(p.off, 4<<10)
		all = false
	}
	for n := 4 << 10; ; {
		l := &lexer{b: b}
		v, _ := l.value()
		l.skip()
		// Read more if this one goes on past what was read.
		if !all && l.i+8 >= len(b) && len(b) == n && n < maxObject {
			d.hurry()
			n *= 8
			b = d.read(p.off, n)
			continue
		}
		switch v := v.(type) {
		case str:
			if p.packed == nil {
				return str(d.decrypt(v, num))
			}
		case dict:
			if p.packed != nil || !bytes.HasPrefix(b[l.i:], []byte("stream")) {
				return v
			}
			i := l.i + len("stream")
			if i < len(b) && b[i] == '\r' {
				i++
			}
			if i < len(b) && b[i] == '\n' {
				i++
			}
			return &stream{d: v, off: p.off + int64(i), num: num}
		}
		return v
	}
}

// raw reads a stream as it is in the file. The length the file gives is only
// believed if the stream does end there.
func (d *doc) raw(s *stream) []byte {
	mark := []byte("endstream")
	n := -1
	if r, ok := s.d["Length"].(ref); !ok || int(r) != s.num {
		if v, ok := whole(d.num(s.d["Length"]), maxRaw); ok && v > 0 {
			if bytes.HasPrefix(bytes.TrimLeft(d.read(s.off+int64(v), 20), "\r\n \t"), mark) {
				n = v
			}
		}
	}
	const step = 256 << 10
	for at := 0; n < 0; at += step {
		if at >= maxRaw {
			return nil
		}
		d.hurry()
		b := d.read(s.off+int64(at), step+len(mark))
		if j := bytes.Index(b, mark); j >= 0 {
			n = at + j
		} else if len(b) < step+len(mark) {
			n = at + len(b)
		}
	}
	b := d.read(s.off, n)
	if s.d["Type"] == name("XRef") {
		return b
	}
	return d.decrypt(b, s.num)
}

func (d *doc) num(v any) float64 { f, _ := d.get(v).(float64); return f }
func (d *doc) list(v any) []any  { l, _ := d.get(v).([]any); return l }
func (d *doc) dict(v any) dict {
	switch v := d.get(v).(type) {
	case dict:
		return v
	case *stream:
		return v.d
	}
	return nil
}

type sheet struct{ page, resources dict }

// pages lists the pages in order. If the file has lost its list, every page
// that can be found is taken.
func (d *doc) pages() []sheet {
	var out []sheet
	seen := map[int]bool{} // a list of pages can contain itself
	var walk func(v any, res dict, depth int)
	walk = func(v any, res dict, depth int) {
		r, ok := v.(ref)
		if !ok || seen[int(r)] || len(out) >= maxPages || depth > 100 {
			return
		}
		seen[int(r)] = true
		n := d.dict(v)
		if own := d.dict(n["Resources"]); own != nil {
			res = own
		}
		if kids := d.list(n["Kids"]); kids != nil {
			for _, k := range kids {
				walk(k, res, depth+1)
			}
		} else if n != nil {
			out = append(out, sheet{n, res})
		}
	}
	walk(d.dict(d.trailer["Root"])["Pages"], nil, 0)
	if len(out) > 0 {
		return out
	}
	// A file that was cut off has lost its end, which says where the list is.
	each := func(kind name, use func(dict)) {
		for i := 1; i <= d.last && len(out) < maxPages; i++ {
			if i%1024 == 0 {
				d.hurry()
			}
			if _, ok := d.at[i]; ok {
				if n, _ := d.get(ref(i)).(dict); n["Type"] == kind {
					use(n)
				}
			}
		}
	}
	each("Catalog", func(n dict) { walk(n["Pages"], nil, 0) })
	if len(out) == 0 {
		each("Page", func(n dict) {
			res := d.dict(n["Resources"])
			if res == nil {
				res = d.dict(d.dict(n["Parent"])["Resources"])
			}
			out = append(out, sheet{n, res})
		})
	}
	return out
}

// text reads one page. Damage loses the rest of that page only; stop is set
// when a limit was reached.
func (d *doc) text(s sheet) (text string, stop bool) {
	p := &page{d: d}
	defer func() {
		if r := recover(); r != nil {
			err, _ := r.(error)
			stop = errors.Is(err, ErrLimit)
		}
		text = tidy(p.out.String())
	}()
	list := d.list(s.page["Contents"])
	if list == nil {
		list = []any{s.page["Contents"]}
	}
	var b []byte
	for _, c := range list {
		if c, ok := d.get(c).(*stream); ok {
			if b = append(append(b, d.unpack(c)...), '\n'); len(b) > maxStream {
				break
			}
		}
	}
	p.run(b, s.resources, state{ctm: matrix{1, 0, 0, 1, 0, 0}, tz: 1}, 0)
	return
}

var splitWord = regexp.MustCompile(`(\pL)-\n(\p{Ll})`)

// tidy joins words that were split over two lines.
func tidy(s string) string {
	return strings.ToValidUTF8(splitWord.ReplaceAllString(s, "$1$2"), "")
}
