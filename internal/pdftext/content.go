package pdftext

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type font struct {
	two    bool // two bytes for each character
	uni    map[int]string
	enc    [256]string
	widths map[int]float64
	dw     float64
	scale  float64
}

// Names that are not simply the character they stand for.
var glyphs = func() map[string]string {
	m := map[string]string{}
	f := strings.Fields(`space   period . comma , colon : semicolon ; hyphen - minus - sfthyphen - endash – emdash — quotesingle ' quoteright ’ quoteleft ‘ quotedblleft “ quotedblright ” quotedbl " parenleft ( parenright ) bracketleft [ bracketright ] braceleft { braceright } slash / backslash \ fraction / bar | exclam ! question ? ampersand & at @ numbersign # dollar $ percent % asterisk * plus + equal = less < greater > underscore _ asciitilde ~ asciicircum ^ grave ` + "`" + ` zero 0 one 1 two 2 three 3 four 4 five 5 six 6 seven 7 eight 8 nine 9 bullet • degree ° copyright © registered ® trademark ™ fi fi fl fl ff ff ffi ffi ffl ffl f_i fi f_l fl f_f ff f_f_i ffi f_f_l ffl T_h Th ellipsis … onehalf ½ onequarter ¼ threequarters ¾ multiply × divide ÷ plusminus ± section § paragraph ¶ germandbls ß ae æ AE Æ oe œ OE Œ oslash ø Oslash Ø dotlessi ı mu µ cent ¢ sterling £ yen ¥ Euro € dagger † daggerdbl ‡ questiondown ¿ exclamdown ¡ guillemotleft « guillemotright » guilsinglleft ‹ guilsinglright › nbspace _`)
	if f[0] == "space" { // Fields swallowed the space itself
		m["space"] = " "
		f = f[1:]
	}
	for i := 0; i+1 < len(f); i += 2 {
		m[f[i]] = f[i+1]
	}
	m["nbspace"] = " "
	for mark, set := range map[string]string{"acute": "aáeéiíoóuúyýAÁEÉIÍOÓUÚYÝ", "grave": "aàeèiìoòuùAÀEÈIÌOÒUÙ", "circumflex": "aâeêiîoôuûAÂEÊIÎOÔUÛ", "dieresis": "aäeëiïoöuüyÿAÄEËIÏOÖUÜ", "tilde": "aãnñoõAÃNÑOÕ", "cedilla": "cçCÇ", "caron": "sšzžSŠZŽ", "ring": "aåAÅ"} {
		r := []rune(set)
		for i := 0; i < len(r); i += 2 {
			m[string(r[i])+mark] = string(r[i+1])
		}
	}
	return m
}()

var high1252 = []rune("€\u0000‚ƒ„…†‡ˆ‰Š‹Œ\u0000Ž\u0000\u0000‘’“”•–—˜™š›œ\u0000žŸ")
var macHigh = []rune("ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø¿¡¬√ƒ≈∆«»… ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ")

func glyph(n string) string {
	if v, ok := glyphs[n]; ok {
		return v
	}
	if len([]rune(n)) == 1 {
		return n
	}
	if base, _, ok := strings.Cut(n, "."); ok && base != "" {
		return glyph(base)
	}
	for _, p := range []string{"uni", "u"} {
		if h, ok := strings.CutPrefix(n, p); ok && len(h) >= 4 {
			if v, err := strconv.ParseUint(h, 16, 21); err == nil {
				return string(rune(v))
			}
		}
	}
	return ""
}

func (d *doc) font(v any) *font {
	r, isRef := v.(ref)
	if f := d.fonts[int(r)]; isRef && f != nil {
		return f
	}
	fd := d.dict(v)
	f := &font{widths: map[int]float64{}, dw: 500, scale: .001}
	if isRef {
		d.fonts[int(r)] = f
	}
	if s, ok := d.get(fd["ToUnicode"]).(*stream); ok {
		f.uni = map[int]string{}
		cmap(d.unpack(s), f.uni)
	}
	if fd["Subtype"] == name("Type0") {
		f.two, f.dw = true, 1000
		if ds := d.list(fd["DescendantFonts"]); len(ds) > 0 {
			c := d.dict(ds[0])
			if w := d.num(c["DW"]); w > 0 {
				f.dw = w
			}
			w := d.list(c["W"])
			for i := 0; i+1 < len(w); {
				a := int(d.num(w[i]))
				if l := d.list(w[i+1]); l != nil {
					for j, x := range l {
						f.widths[a+j] = d.num(x)
					}
					i += 2
				} else if i+2 < len(w) {
					for j := a; j <= int(d.num(w[i+1])) && j < a+70000; j++ {
						f.widths[j] = d.num(w[i+2])
					}
					i += 3
				} else {
					break
				}
			}
		}
		return f
	}
	if fd["Subtype"] == name("Type3") {
		if m := d.list(fd["FontMatrix"]); len(m) > 0 && d.num(m[0]) != 0 {
			f.scale = math.Abs(d.num(m[0]))
		}
	}
	first := int(d.num(fd["FirstChar"]))
	for i, w := range d.list(fd["Widths"]) {
		f.widths[first+i] = d.num(w)
	}
	if w := d.num(d.dict(fd["FontDescriptor"])["MissingWidth"]); w > 0 {
		f.dw = w
	}
	base, _ := d.get(fd["Encoding"]).(name)
	ed := d.dict(fd["Encoding"])
	if ed != nil {
		base, _ = d.get(ed["BaseEncoding"]).(name)
	}
	for i := 32; i < 256; i++ {
		c := rune(i)
		if i >= 128 && base == "MacRomanEncoding" {
			if i-128 < len(macHigh) {
				c = macHigh[i-128]
			}
		} else if i >= 128 && i < 160 {
			c = high1252[i-128]
		}
		if c > 0 && i != 127 {
			f.enc[i] = strings.NewReplacer("ﬁ", "fi", "ﬂ", "fl").Replace(string(c))
		}
	}
	at := 0
	for _, x := range d.list(ed["Differences"]) {
		switch x := d.get(x).(type) {
		case float64:
			at = int(x)
		case name:
			if at >= 0 && at < 256 {
				f.enc[at] = glyph(string(x))
			}
			at++
		}
	}
	return f
}

func utf(b str) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(u))
}
func code(b str) int {
	n := 0
	for _, c := range b[:min(len(b), 4)] {
		n = n<<8 | int(c)
	}
	return n
}

func cmap(b []byte, out map[int]string) {
	l := &lexer{b: b}
	var args []any
	for {
		v, ok := l.next()
		if !ok || len(out) > 70000 {
			return
		}
		o, is := v.(op)
		if !is {
			args = append(args, v)
			continue
		}
		switch o {
		case "endbfchar":
			for i := 0; i+1 < len(args); i += 2 {
				a, ok1 := args[i].(str)
				u, ok2 := args[i+1].(str)
				if ok1 && ok2 {
					out[code(a)] = utf(u)
				}
			}
		case "endbfrange":
			for i := 0; i+2 < len(args); i += 3 {
				a, ok1 := args[i].(str)
				z, ok2 := args[i+1].(str)
				if !ok1 || !ok2 {
					continue
				}
				from, to := code(a), min(code(z), code(a)+65535)
				switch u := args[i+2].(type) {
				case str:
					r := []rune(utf(u))
					if len(r) == 0 {
						continue
					}
					for c := from; c <= to; c++ {
						out[c] = string(r)
						r[len(r)-1]++
					}
				case []any:
					for j, x := range u {
						if s, ok := x.(str); ok {
							out[from+j] = utf(s)
						}
					}
				}
			}
		}
		args = args[:0]
	}
}

type matrix [6]float64

func (m matrix) mul(n matrix) matrix {
	return matrix{m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3], m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3], m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5]}
}

type state struct {
	ctm                        matrix
	f                          *font
	size, tc, tw, tz, tl, rise float64
}
type page struct {
	d      *doc
	out    strings.Builder
	x, y   float64 // where the last character ended
	dx, dy float64 // its direction
	any    bool
	ops    int
}

func (p *page) show(s *state, tm *matrix, b str) {
	f := s.f
	if f == nil {
		return
	}
	for i := 0; i < len(b); i++ {
		c := int(b[i])
		if f.two {
			if i++; i >= len(b) {
				return
			}
			c = c<<8 | int(b[i])
		}
		t, ok := f.uni[c]
		if !ok && !f.two {
			t = f.enc[c]
		}
		w, ok := f.widths[c]
		if !ok {
			w = f.dw
		}
		adv := (w*f.scale*s.size + s.tc)
		if c == 32 && !f.two {
			adv += s.tw
		}
		adv *= s.tz
		m := matrix{s.size * s.tz, 0, 0, s.size, 0, s.rise}.mul(*tm).mul(s.ctm)
		em := math.Hypot(m[2], m[3])
		dx, dy := m[0], m[1]
		if n := math.Hypot(dx, dy); n > 0 {
			dx, dy = dx/n, dy/n
		}
		if p.any && em > 0 && t != "" {
			gx, gy := m[4]-p.x, m[5]-p.y
			along, off := gx*p.dx+gy*p.dy, math.Abs(-gx*p.dy+gy*p.dx)
			if turned := dx*p.dx+dy*p.dy < .9; turned || off > .6*em || along < -1.5*em {
				p.out.WriteByte('\n')
			} else if along > .17*em || along < -.6*em {
				p.out.WriteByte(' ')
			}
		}
		if t != "" {
			p.out.WriteString(t)
			p.any = true
		}
		*tm = matrix{1, 0, 0, 1, adv, 0}.mul(*tm)
		e := tm.mul(s.ctm)
		if t != "" {
			p.x, p.y = e[4]+s.rise*tm.mul(s.ctm)[2], e[5]+s.rise*tm.mul(s.ctm)[3]
			p.dx, p.dy = dx, dy
			p.x -= s.tc * s.tz * math.Hypot(e[0], e[1]) * dx // the gap is measured from the letter itself
			p.y -= s.tc * s.tz * math.Hypot(e[0], e[1]) * dy
			if s.tc != 0 { // letters spaced out evenly are still one word
				p.x += math.Min(s.tc, .5*s.size) * s.tz * math.Hypot(e[0], e[1]) * dx
				p.y += math.Min(s.tc, .5*s.size) * s.tz * math.Hypot(e[0], e[1]) * dy
			}
		}
	}
}

func (p *page) run(b []byte, res dict, st state, depth int) {
	if depth > 8 {
		return
	}
	l := &lexer{b: b}
	var args []any
	var saved []state
	id := matrix{1, 0, 0, 1, 0, 0}
	tm, lm := id, id
	n := func(i int) float64 {
		if i < len(args) {
			f, _ := args[i].(float64)
			return f
		}
		return 0
	}
	six := func() matrix { return matrix{n(0), n(1), n(2), n(3), n(4), n(5)} }
	move := func(x, y float64) { lm = matrix{1, 0, 0, 1, x, y}.mul(lm); tm = lm }
	fonts, forms := p.d.dict(res["Font"]), p.d.dict(res["XObject"])
	for {
		v, ok := l.next()
		if !ok {
			return
		}
		o, is := v.(op)
		if !is {
			if len(args) < 40 {
				args = append(args, v)
			}
			continue
		}
		if p.ops++; p.ops%1024 == 0 && time.Now().After(p.d.until) || p.out.Len() > maxPage {
			panic(ErrLimit)
		}
		switch o {
		case "q":
			if len(saved) < 500 {
				saved = append(saved, st)
			}
		case "Q":
			if k := len(saved); k > 0 {
				st, saved = saved[k-1], saved[:k-1]
			}
		case "cm":
			st.ctm = six().mul(st.ctm)
		case "BT":
			tm, lm = id, id
		case "Tf":
			if len(args) > 1 {
				f, _ := args[0].(name)
				st.f, st.size = nil, n(1)
				if fv, ok := fonts[string(f)]; ok {
					st.f = p.d.font(fv)
				}
			}
		case "Tc":
			st.tc = n(0)
		case "Tw":
			st.tw = n(0)
		case "Tz":
			st.tz = n(0) / 100
		case "TL":
			st.tl = n(0)
		case "Ts":
			st.rise = n(0)
		case "Td":
			move(n(0), n(1))
		case "TD":
			st.tl = -n(1)
			move(n(0), n(1))
		case "Tm":
			tm = six()
			lm = tm
		case "T*":
			move(0, -st.tl)
		case "Tj", "'", "\"":
			if o != "Tj" {
				move(0, -st.tl)
			}
			if o == "\"" {
				st.tw, st.tc = n(0), n(1)
			}
			if len(args) > 0 {
				s, _ := args[len(args)-1].(str)
				p.show(&st, &tm, s)
			}
		case "TJ":
			if len(args) > 0 {
				list, _ := args[0].([]any)
				for _, x := range list {
					switch x := x.(type) {
					case float64:
						tm = matrix{1, 0, 0, 1, -x / 1000 * st.size * st.tz, 0}.mul(tm)
					case str:
						p.show(&st, &tm, x)
					}
				}
			}
		case "Do":
			if len(args) > 0 {
				k, _ := args[0].(name)
				if s, ok := p.d.get(forms[string(k)]).(*stream); ok && s.d["Subtype"] == name("Form") {
					in := st
					if m := p.d.list(s.d["Matrix"]); len(m) == 6 {
						var mm matrix
						for i := range mm {
							mm[i] = p.d.num(m[i])
						}
						in.ctm = mm.mul(st.ctm)
					}
					r := p.d.dict(s.d["Resources"])
					if r == nil {
						r = res
					}
					p.run(p.d.unpack(s), r, in, depth+1)
				}
			}
		case "ID": // a small picture in the middle of the page
			for l.i < len(l.b) {
				if l.b[l.i] == 'E' && l.i > 0 && space(l.b[l.i-1]) && l.i+2 < len(l.b) && l.b[l.i+1] == 'I' && space(l.b[l.i+2]) {
					l.i += 2
					break
				}
				l.i++
			}
		}
		args = args[:0]
	}
}
