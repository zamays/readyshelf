package pdftext

import (
	"bytes"
	"compress/flate"
	"encoding/ascii85"
	"io"
)

// unpack gives what is in a stream, or nothing if it is a picture.
func (d *doc) unpack(s *stream) []byte {
	filters, parms := d.list(s.d["Filter"]), d.list(s.d["DecodeParms"])
	if f, ok := d.get(s.d["Filter"]).(name); ok {
		filters, parms = []any{f}, []any{s.d["DecodeParms"]}
	}
	if len(filters) > 8 {
		return nil
	}
	names := make([]name, len(filters))
	for i, f := range filters {
		switch names[i], _ = d.get(f).(name); names[i] {
		case "FlateDecode", "Fl", "LZWDecode", "LZW", "ASCII85Decode", "A85", "ASCIIHexDecode", "AHx", "Crypt":
		default:
			return nil // a picture: do not even read it
		}
	}
	data := d.raw(s)
	for i, f := range names {
		var r io.Reader
		switch f {
		case "FlateDecode", "Fl":
			if len(data) < 3 {
				return nil
			}
			r = flate.NewReader(bytes.NewReader(data[2:]))
		case "LZWDecode", "LZW":
			data = unlzw(data)
		case "ASCII85Decode", "A85":
			data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("<~"))
			if j := bytes.IndexByte(data, '~'); j >= 0 {
				data = data[:j]
			}
			r = ascii85.NewDecoder(bytes.NewReader(data))
		case "ASCIIHexDecode", "AHx":
			v, _ := (&lexer{b: append([]byte("<"), data...)}).next()
			h, _ := v.(str)
			data = h
		}
		if r != nil {
			// What came out before an error is kept.
			data, _ = io.ReadAll(io.LimitReader(r, maxStream))
		}
		if d.unpacked += len(data); d.unpacked > maxTotal {
			panic(ErrLimit)
		}
		d.hurry()
		if i < len(parms) {
			data = d.predict(data, d.dict(parms[i]))
		}
	}
	return data
}

// predict undoes the step that some files use to pack tables more tightly.
func (d *doc) predict(b []byte, p dict) []byte {
	if d.num(p["Predictor"]) < 10 {
		return b
	}
	or := func(k string, v int) int {
		if n := int(d.num(p[k])); n > 0 && n < 1<<16 {
			return n
		}
		return v
	}
	bpp := max(1, or("Colors", 1)*or("BitsPerComponent", 8)/8)
	w := (or("Colors", 1)*or("BitsPerComponent", 8)*or("Columns", 1) + 7) / 8
	out, prev := make([]byte, 0, len(b)), make([]byte, w)
	for ; len(b) > 1; b = b[min(len(b), w+1):] {
		row := make([]byte, w)
		copy(row, b[1:min(len(b), w+1)])
		for i := range row {
			var a, c byte
			if i >= bpp {
				a, c = row[i-bpp], prev[i-bpp]
			}
			switch b[0] {
			case 1:
				row[i] += a
			case 2:
				row[i] += prev[i]
			case 3:
				row[i] += byte((int(a) + int(prev[i])) / 2)
			case 4:
				x, y, z := int(a), int(prev[i]), int(c)
				abs := func(n int) int { return max(n, -n) }
				pa, pb, pc := abs(y-z), abs(x-z), abs(x+y-2*z)
				if pa <= pb && pa <= pc {
					row[i] += a
				} else if pb <= pc {
					row[i] += prev[i]
				} else {
					row[i] += c
				}
			}
		}
		out, prev = append(out, row...), row
	}
	return out
}

// unlzw is needed because PDF widens its codes one step earlier than
// compress/lzw does.
func unlzw(b []byte) []byte {
	var out []byte
	type e struct{ at, n int }
	var tab []e
	bits, nb, width, i := 0, 0, 9, 0
	last := e{-1, 0}
	for len(out) < maxStream {
		for nb < width {
			if i >= len(b) {
				return out
			}
			bits = bits<<8&0xffffff | int(b[i])
			i++
			nb += 8
		}
		c := bits >> (nb - width) & (1<<width - 1)
		nb -= width
		if c == 257 {
			return out
		}
		if c == 256 {
			tab, width, last = tab[:0], 9, e{-1, 0}
			continue
		}
		start := len(out)
		switch {
		case c < 256:
			out = append(out, byte(c))
		case c-258 < len(tab):
			t := tab[c-258]
			out = append(out, out[t.at:t.at+t.n]...)
		case last.at >= 0:
			out = append(out, out[last.at:last.at+last.n]...)
			out = append(out, out[last.at])
		default:
			return out
		}
		if last.at >= 0 && len(tab) < 4096-258 {
			tab = append(tab, e{last.at, last.n + 1})
		}
		last = e{start, len(out) - start}
		switch n := len(tab) + 258 + 1; {
		case n >= 2048:
			width = 12
		case n >= 1024:
			width = 11
		case n >= 512:
			width = 10
		}
	}
	return out
}
