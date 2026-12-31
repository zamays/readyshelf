package pdftext

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
)

// RC4 and MD5 are weak, and are here only because older PDFs were locked with
// them. They are used only to read the text of such a PDF for the search index:
// nothing is ever encrypted, protected or sent with them. Only files that open
// without a password are read. Do not use them for anything else.

// pad stands in for an empty password.
var pad = []byte("\x28\xBF\x4E\x5E\x4E\x75\x8A\x41\x64\x00\x4E\x56\xFF\xFA\x01\x08\x2E\x2E\x00\xB6\xD0\x68\x3E\x80\x2F\x0C\xA9\xFE\x64\x53\x69\x7A")

// unlock handles files that open without a password but forbid copying or printing.
func (d *doc) unlock() error {
	if d.trailer["Encrypt"] == nil {
		return nil
	}
	e := d.dict(d.trailer["Encrypt"])
	s := func(k string) []byte { v, _ := d.get(e[k]).(str); return v }
	v, r, bits := int(d.num(e["V"])), int(d.num(e["R"])), int(d.num(e["Length"]))
	if v >= 4 {
		cf := d.dict(d.dict(e["CF"])["StdCF"])
		m, _ := cf["CFM"].(name)
		d.aes = m == "AESV2" || m == "AESV3"
		bits = 128
	}
	if v >= 5 {
		u, ue := s("U"), s("UE")
		if len(u) < 48 || len(ue) < 32 {
			return errDamaged
		}
		if !bytes.Equal(hash5(u[32:40], r), u[:32]) {
			return ErrPassword
		}
		c, _ := aes.NewCipher(hash5(u[40:48], r))
		d.key, d.v5 = make([]byte, 32), true
		cipher.NewCBCDecrypter(c, make([]byte, 16)).CryptBlocks(d.key, ue[:32])
		return nil
	}
	if bits < 40 || bits > 128 || v == 1 {
		bits = 40
	}
	h := md5.New()
	h.Write(pad)
	h.Write(s("O")[:min(32, len(s("O")))])
	binary.Write(h, binary.LittleEndian, uint32(int32(int64(d.num(e["P"])))))
	if ids := d.list(d.trailer["ID"]); len(ids) > 0 {
		id, _ := ids[0].(str)
		h.Write(id)
	}
	if m, ok := e["EncryptMetadata"].(op); r >= 4 && ok && m == "false" {
		h.Write([]byte{255, 255, 255, 255})
	}
	key := h.Sum(nil)[:bits/8]
	if r >= 3 {
		for range 50 {
			k := md5.Sum(key)
			copy(key, k[:])
		}
	}
	d.key = key
	// Check that the empty password is the right one.
	u := s("U")
	var want []byte
	if r == 2 {
		// Only to read an older PDF for the search index; see the top of this file.
		c, _ := rc4.NewCipher(key)
		want = make([]byte, 32)
		c.XORKeyStream(want, pad)
	} else {
		h := md5.New()
		h.Write(pad)
		if ids := d.list(d.trailer["ID"]); len(ids) > 0 {
			id, _ := ids[0].(str)
			h.Write(id)
		}
		want = h.Sum(nil)
		for i := range 20 {
			k := bytes.Clone(key)
			for j := range k {
				k[j] ^= byte(i)
			}
			// Only to read an older PDF for the search index; see the top of this file.
			c, _ := rc4.NewCipher(k)
			c.XORKeyStream(want, want)
		}
	}
	if !bytes.HasPrefix(u, want) {
		d.key = nil
		return ErrPassword
	}
	return nil
}

func hash5(salt []byte, r int) []byte {
	k := sha256.Sum256(salt)
	key := k[:]
	if r < 6 {
		return key
	}
	for i := 0; ; i++ {
		c, _ := aes.NewCipher(key[:16])
		e := bytes.Repeat(key, 64)
		cipher.NewCBCEncrypter(c, key[16:32]).CryptBlocks(e, e)
		sum := 0
		for _, x := range e[:16] {
			sum += int(x)
		}
		switch sum % 3 {
		case 0:
			h := sha256.Sum256(e)
			key = h[:]
		case 1:
			h := sha512.Sum384(e)
			key = h[:]
		default:
			h := sha512.Sum512(e)
			key = h[:]
		}
		if i >= 63 && int(e[len(e)-1]) <= i-31 {
			return key[:32]
		}
	}
}

func (d *doc) decrypt(b []byte, num int) []byte {
	if d.key == nil {
		return b
	}
	key := d.key
	if !d.v5 {
		k := append(bytes.Clone(key), byte(num), byte(num>>8), byte(num>>16), 0, 0)
		if d.aes {
			k = append(k, "sAlT"...)
		}
		h := md5.Sum(k)
		key = h[:min(16, len(d.key)+5)]
	}
	if !d.aes {
		// Only to read an older PDF for the search index; see the top of this file.
		c, _ := rc4.NewCipher(key)
		out := make([]byte, len(b))
		c.XORKeyStream(out, b)
		return out
	}
	if len(b) < 32 {
		return nil
	}
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	n := (len(b) - 16) / 16 * 16
	out := make([]byte, n)
	cipher.NewCBCDecrypter(c, b[:16]).CryptBlocks(out, b[16:16+n])
	if p := int(out[n-1]); p <= 16 && p <= n {
		out = out[:n-p]
	}
	return out
}
