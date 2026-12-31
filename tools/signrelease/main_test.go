package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.exe", "program")
	write("SHA256SUMS", fmt.Sprintf("%x  a.exe\n", sha256.Sum256([]byte("program"))))
	if _, err := checkFiles(dir); err != nil {
		t.Fatal(err)
	}
	write("extra", "x")
	if _, err := checkFiles(dir); err == nil {
		t.Error("a file that is not listed was accepted")
	}
	os.Remove(filepath.Join(dir, "extra"))
	write("a.exe", "altered")
	if _, err := checkFiles(dir); err == nil {
		t.Error("an altered file was accepted")
	}
	os.Remove(filepath.Join(dir, "a.exe"))
	if _, err := checkFiles(dir); err == nil {
		t.Error("a missing file was accepted")
	}
}
