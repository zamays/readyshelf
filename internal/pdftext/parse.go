package pdftext

import (
	"bytes"
	"strconv"
)

type (
	name string
	dict map[string]any
	ref  int
	str  []byte
	op   string
)

// stream is a dict with data after it, which is read only when needed.
type stream struct {
	d   dict
	off int64
	num int
}

func space(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}
func delim(c byte) bool { return bytes.IndexByte([]byte("()<>[]{}/%"), c) >= 0 }

type lexer struct {
	b     []byte
	i     int
	depth int
}

func (l *lexer) skip() {
	for l.i < len(l.b) {
		if space(l.b[l.i]) {
			l.i++
		} else if l.b[l.i] == '%' {
			for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
				l.i++
			}
		} else {
			return
		}
	}
}

// end is a closing bracket.
type end byte

// next reads one value or operator. nil, false at the end.
func (l *lexer) next() (any, bool) {
	l.skip()
	if l.i >= len(l.b) {
		return nil, false
	}
	c := l.b[l.i]
	switch {
	case c == '/':
		l.i++
		var out []byte
		for l.i < len(l.b) && !space(l.b[l.i]) && !delim(l.b[l.i]) {
			if l.b[l.i] == '#' && l.i+2 < len(l.b) {
				if v, err := strconv.ParseUint(string(l.b[l.i+1:l.i+3]), 16, 8); err == nil {
					out = append(out, byte(v))
					l.i += 3
					continue
				}
			}
			out = append(out, l.b[l.i])
			l.i++
		}
		return name(out), true
	case c == '(':
		return l.literal(), true
	case c == '<' && l.i+1 < len(l.b) && l.b[l.i+1] == '<':
		l.i += 2
		d := dict{}
		if l.depth > 60 {
			return d, true
		}
		l.depth++
		defer func() { l.depth-- }()
		for {
			k, ok := l.next()
			if e, is := k.(end); !ok || is && e == '>' {
				return d, true
			}
			key, is := k.(name)
			if !is {
				continue
			}
			v, ok := l.value()
			if e, is := v.(end); !ok || is && e == '>' {
				return d, true
			}
			d[string(key)] = v
		}
	case c == '<':
		l.i++
		var out []byte
		hi := -1
		for l.i < len(l.b) && l.b[l.i] != '>' {
			v := hex(l.b[l.i])
			l.i++
			if v < 0 {
				continue
			}
			if hi < 0 {
				hi = v
			} else {
				out = append(out, byte(hi<<4|v))
				hi = -1
			}
		}
		l.i = min(l.i+1, len(l.b))
		if hi >= 0 {
			out = append(out, byte(hi<<4))
		}
		return str(out), true
	case c == '>':
		l.i++
		if l.i < len(l.b) && l.b[l.i] == '>' {
			l.i++
		}
		return end('>'), true
	case c == '[':
		l.i++
		var out []any
		if l.depth > 60 {
			return out, true
		}
		l.depth++
		defer func() { l.depth-- }()
		for {
			v, ok := l.value()
			if e, is := v.(end); !ok || is && e == ']' {
				return out, true
			} else if is {
				return out, true
			}
			out = append(out, v)
		}
	case c == ']':
		l.i++
		return end(']'), true
	case c == ')' || c == '{' || c == '}':
		l.i++
		return op(c), true
	}
	s := l.i
	for l.i < len(l.b) && !space(l.b[l.i]) && !delim(l.b[l.i]) {
		l.i++
	}
	w := l.b[s:l.i]
	if c == '-' || c == '+' || c == '.' || c >= '0' && c <= '9' {
		if n, ok := number(w); ok {
			return n, true
		}
	}
	return op(w), true
}

func number(w []byte) (float64, bool) {
	neg, v, scale, digits := false, 0.0, 0.0, 0
	for i, c := range w {
		switch {
		case c == '-':
			if i > 0 && digits > 0 {
				i = len(w)
				continue
			}
			neg = true
		case c == '+' && i == 0:
		case c == '.' && scale == 0:
			scale = 1
		case c >= '0' && c <= '9':
			digits++
			v = v*10 + float64(c-'0')
			scale *= 10
		default:
			return 0, false
		}
	}
	if scale > 1 {
		v /= scale
	}
	if neg {
		v = -v
	}
	return v, true
}

// value is next, with "12 0 R" read as a reference.
func (l *lexer) value() (any, bool) {
	v, ok := l.next()
	n, is := v.(float64)
	if !is || n < 1 || n != float64(int(n)) {
		return v, ok
	}
	at := l.i
	// Look at single characters only: reading a whole nested value here, and
	// again afterwards, doubles the work at every level.
	peek := func(ok func(byte) bool) bool { l.skip(); return l.i < len(l.b) && ok(l.b[l.i]) }
	if peek(func(c byte) bool { return c >= '0' && c <= '9' }) {
		if g, _ := l.next(); g != nil && peek(func(c byte) bool { return c == 'R' }) {
			if r, _ := l.next(); r == op("R") {
				return ref(n), true
			}
		}
	}
	l.i = at
	return v, ok
}

func hex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func (l *lexer) literal() str {
	l.i++
	var out []byte
	for depth := 1; l.i < len(l.b); l.i++ {
		c := l.b[l.i]
		switch c {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				l.i++
				return out
			}
		case '\\':
			l.i++
			if l.i >= len(l.b) {
				return out
			}
			c = l.b[l.i]
			switch c {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b':
				c = 8
			case 'f':
				c = 12
			case '\r':
				if l.i+1 < len(l.b) && l.b[l.i+1] == '\n' {
					l.i++
				}
				continue
			case '\n':
				continue
			default:
				if c >= '0' && c <= '7' {
					v := 0
					n := 0
					for ; n < 3 && l.i+n < len(l.b) && l.b[l.i+n] >= '0' && l.b[l.i+n] <= '7'; n++ {
						v = v*8 + int(l.b[l.i+n]-'0')
					}
					l.i += n - 1
					c = byte(v)
				}
			}
		}
		out = append(out, c)
	}
	return out
}
