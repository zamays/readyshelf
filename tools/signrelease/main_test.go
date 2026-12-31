package main

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestFailedKeygenLeavesNoKey(t *testing.T) {
	t.Chdir(t.TempDir())
	keys := t.TempDir()
	spare := filepath.Join(keys, "spare.key")
	for path, text := range map[string]string{publicKeys: "# none\n", spare: "kept"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in := bufio.NewReader(strings.NewReader("a long passphrase\na long passphrase\n"))
	if keygen(in, keys) == nil {
		t.Fatal("an existing key was replaced")
	}
	if _, err := os.Stat(filepath.Join(keys, "main.key")); !os.IsNotExist(err) {
		t.Error("main.key was left behind")
	}
	if text, _ := os.ReadFile(spare); string(text) != "kept" {
		t.Error("the old spare.key was touched")
	}
}
