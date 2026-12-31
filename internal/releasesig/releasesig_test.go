package releasesig

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSignAndVerify(t *testing.T) {
	public, file, err := NewKey("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenKey(file, "wrong"); err == nil {
		t.Fatal("a wrong passphrase opened the key")
	}
	private, err := OpenKey(file, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	other, _, _ := ed25519.GenerateKey(nil)
	sums := []byte(strings.Repeat("a", 64) + "  readyshelf-0.5.0-mac-apple.dmg\n")
	sig := Sign(private, sums)

	keys := PublicKeys("# spare\n" + base64.StdEncoding.EncodeToString(other) + "\n" + base64.StdEncoding.EncodeToString(public) + " # main\nnot a key\n")
	if len(keys) != 2 || !Verify(keys, sums, sig) {
		t.Fatal("a good signature was refused")
	}
	if Verify(keys[:1], sums, sig) || Verify(nil, sums, sig) {
		t.Error("accepted without the right key")
	}
	if Verify(keys, append(sums, ' '), sig) || Verify(keys, sums, []byte("nonsense")) || Verify(keys, sums, nil) {
		t.Error("accepted an altered list or signature")
	}
	if got := Sums(sums)["readyshelf-0.5.0-mac-apple.dmg"]; got != strings.Repeat("a", 64) {
		t.Errorf("checksum %q", got)
	}
}

func TestSumsAndKeyFileLimits(t *testing.T) {
	sum := strings.Repeat("a", 64)
	got := Sums([]byte(strings.Repeat("x", 70_000) + "\n" + sum + "  Ready Shelf.dmg\r\n" + sum + " *b.exe\n"))
	if len(got) != 2 || got["Ready Shelf.dmg"] != sum || got["b.exe"] != sum {
		t.Errorf("checksums %q", got)
	}
	_, err := OpenKey([]byte(`{"iterations":10000001,"sealed":"AAAA"}`), "x")
	if err == nil || !strings.Contains(err.Error(), "not a ReadyShelf signing key") {
		t.Errorf("too many iterations: %v", err)
	}
}
