package pdftext

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"crypto/rc4"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// file makes a PDF of the given objects, numbered from 1. The first is the
// catalog.
func file(extra string, objects ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	for i, o := range objects {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R %s >>\n%%%%EOF\n", extra)
	return b.Bytes()
}

func packed(entries, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", entries, len(data), data)
}

func deflated(entries, data string) string {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write([]byte(data))
	w.Close()
	return packed("/Filter /FlateDecode "+entries, b.String())
}

const (
	catalog = "<< /Type /Catalog /Pages 2 0 R >>"
	arial   = "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding >>"
)

// document has one page for each content stream.
func document(contents ...string) []byte {
	objects := []string{catalog, "", arial}
	var kids strings.Builder
	for _, c := range contents {
		fmt.Fprintf(&kids, "%d 0 R ", len(objects)+1)
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>", len(objects)+2), c)
	}
	objects[1] = "<< /Type /Pages /Resources << /Font << /F1 3 0 R >> >> /Kids [ " + kids.String() + "] >>"
	return file("", objects...)
}

func read(t *testing.T, b []byte) ([]string, error) {
	t.Helper()
	var pages []string
	began := time.Now()
	err := Read(bytes.NewReader(b), int64(len(b)), began.Add(5*time.Second), func(s string) error {
		pages = append(pages, s)
		return nil
	})
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("took %v", took)
	}
	return pages, err
}

func line(s string) string { return "BT /F1 12 Tf 72 700 Td (" + s + ") Tj ET" }

func TestReadsPages(t *testing.T) {
	for name, tc := range map[string]struct {
		pdf  []byte
		want string
	}{
		"plain and packed": {document(packed("", line("Turn the valve")), deflated("", line("Page two"))), "Turn the valve|Page two"},
		"escapes":          {document(packed("", line(`Press \(A\) \101\102 at 5\260`))), "Press (A) AB at 5°"},
		"hexadecimal":      {document(packed("", "BT /F1 12 Tf <48 65 6C6C 6F> Tj ET")), "Hello"},
		"moved letters":    {document(packed("", "BT /F1 12 Tf [(Wa) 20 (ter) -600 (pump)] TJ ET")), "Water pump"},
		"lines":            {document(packed("", "BT /F1 12 Tf 14 TL (Shut-) Tj T* (off) Tj T* (Valve) Tj ET")), "Shutoff\nValve"},
		"picture between":  {document(packed("", "BI /W 1 ID \x00(junk) EI "+line("After"))), "After"},
		"a scan":           {document(packed("", "q 600 0 0 800 0 0 cm /Im1 Do Q")), ""},
		"no list of pages": {file("", "<< /Type /Catalog >>", "<< /Type /Page /Contents 3 0 R /Resources << /Font << /F1 4 0 R >> >> >>", packed("", line("Found")), arial), "Found"},
		"wrong length":     {bytes.Replace(document(packed("", line("Still read"))), []byte("/Length 4"), []byte("/Length 9"), 1), "Still read"},
		"cut off":          {bytes.SplitAfter(document(packed("", line("First")), packed("", line("Second"))), []byte("(Sec"))[0], "First"},
	} {
		pages, err := read(t, tc.pdf)
		if got := strings.Join(pages, "|"); err != nil || strings.TrimRight(got, "|") != tc.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestReadsFontsWithTheirOwnCodes(t *testing.T) {
	cmap := "1 beginbfchar <0001> <0057> endbfchar 1 beginbfrange <0002> <0003> <0061> endbfrange"
	pages, err := read(t, file("", catalog, "<< /Kids [3 0 R] >>",
		"<< /Type /Page /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		packed("", "BT /F1 12 Tf <000100020003> Tj ET"),
		"<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /DescendantFonts [<< /DW 600 >>] /ToUnicode 6 0 R >>",
		deflated("", cmap)))
	if err != nil || len(pages) != 1 || pages[0] != "Wab" {
		t.Errorf("%q %v", pages, err)
	}
}

func TestReadsPackedObjects(t *testing.T) {
	inside := []string{catalog, "<< /Kids [3 0 R] >>", "<< /Type /Page /Contents 11 0 R /Resources << /Font << /F1 4 0 R >> >> >>", arial}
	var head, body string
	for i, o := range inside {
		head += fmt.Sprintf("%d %d ", i+1, len(body))
		body += o + " "
	}
	pdf := func(head string) []byte {
		return []byte(fmt.Sprintf("%%PDF-1.5\n10 0 obj\n%s\nendobj\n11 0 obj\n%s\nendobj\ntrailer << /Root 1 0 R >>",
			deflated(fmt.Sprintf("/Type /ObjStm /N 4 /First %d", len(head)), head+body), packed("", line("Unpacked"))))
	}
	if pages, err := read(t, pdf(head)); err != nil || len(pages) != 1 || pages[0] != "Unpacked" {
		t.Errorf("%q %v", pages, err)
	}
	// Places far outside the file must not matter.
	for _, bad := range []string{"1 9223372036854775807 ", "1 -5 ", "1 1e999 ", "99999999999999999999 0 "} {
		if pages, err := read(t, pdf(bad+head)); err != nil || len(pages) != 1 {
			t.Errorf("%s: %q %v", bad, pages, err)
		}
	}
}

// Many manuals are locked against changes but can be read by anyone.
func TestReadsLockedFiles(t *testing.T) {
	id, owner := "0123456789abcdef", strings.Repeat("o", 32)
	crypt := func(key []byte, s string) string {
		c, _ := rc4.NewCipher(key)
		out := make([]byte, len(s))
		c.XORKeyStream(out, []byte(s))
		return string(out)
	}
	pdf := func(password string) []byte {
		sum := md5.Sum([]byte((password + string(pad))[:32] + owner + "\xfc\xff\xff\xff" + id))
		key := sum[:5]
		one := md5.Sum(append(bytes.Clone(key), 4, 0, 0, 0, 0))
		return file(fmt.Sprintf("/ID [<%x> <%x>] /Encrypt << /Filter /Standard /V 1 /R 2 /P -4 /O <%x> /U <%x> >>", id, id, owner, crypt(key, string(pad))),
			catalog, "<< /Kids [3 0 R] >>", "<< /Type /Page /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
			packed("", crypt(one[:10], line("Not secret"))), arial)
	}
	if pages, err := read(t, pdf("")); err != nil || len(pages) != 1 || pages[0] != "Not secret" {
		t.Errorf("%q %v", pages, err)
	}
	if _, err := read(t, pdf("hunter2")); !errors.Is(err, ErrPassword) {
		t.Errorf("a password is needed, but got %v", err)
	}
}

// Files that are made, or damaged, so that reading them would never end or
// would take all memory.
func TestHostileFiles(t *testing.T) {
	long := strings.Repeat
	for _, pdf := range map[string][]byte{
		"empty":                  nil,
		"not a PDF":              []byte("<html>not a PDF</html>"),
		"pages in a circle":      file("", catalog, "<< /Kids [2 0 R 2 0 R 3 0 R] >>", "<< /Kids [2 0 R 3 0 R] >>"),
		"a thing that is itself": file("", "1 0 R", "2 0 R"),
		"deep lists":             document(packed("", long("[ 1 ", 50_000)+"Tj")),
		"lists of references":    file("", long("[ 1 [ 2 ", 40)+long("]", 80)),
		"unfinished text":        document(packed("", "BT /F1 12 Tf <4")),
		"form inside itself":     file("", catalog, "<< /Kids [3 0 R] >>", "<< /Type /Page /Contents 4 0 R /Resources 5 0 R >>", packed("", "/X Do /X Do"), "<< /XObject << /X 6 0 R >> >>", packed("/Subtype /Form", "/X Do /X Do /X Do /X Do /X Do /X Do")),
		"length that is itself":  bytes.Replace(document(packed("", line("a"))), []byte("/Length 3"), []byte("/Length 5 0 R /X 3"), 1),
		"large numbers":          file("", catalog, "<< /Kids [3 0 R] >>", "<< /Type /Page /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>", packed("", line("a")), "<< /Subtype /Type0 /DescendantFonts [<< /W [1e300 [5] 0 1e300 5 -1e300 1e300 5] >>] >>"),
	} {
		read(t, pdf) // the time is checked there
	}
	bomb := deflated("", long(" ", 40<<20))
	var many []string
	for range 60 {
		many = append(many, bomb)
	}
	if _, err := read(t, document(many...)); !errors.Is(err, ErrLimit) {
		t.Errorf("a file that unpacks to 2.4 GB gave %v", err)
	}
}

func TestDamagedFiles(t *testing.T) {
	seed := time.Now().UnixNano()
	r := rand.New(rand.NewSource(seed))
	pdf := document(packed("", line("One")), deflated("", line("Two")), packed("", "BT /F1 9 Tf [(a) -9 <41>] TJ ET"))
	for range 3000 {
		b := bytes.Clone(pdf)
		for range 1 + r.Intn(20) {
			i, j := r.Intn(len(b)), r.Intn(len(b))
			switch r.Intn(3) {
			case 0:
				b[i] = byte(r.Intn(256))
			case 1:
				b[i] = "0123456789<>[]()/ "[r.Intn(18)]
			case 2:
				copy(b[i:min(len(b), i+r.Intn(60))], b[j:])
			}
		}
		if _, err := read(t, b); t.Failed() {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}
