package main

import (
	"bytes"
	"os"
	"testing"
)

func TestResourceFileIsUpToDate(t *testing.T) {
	t.Chdir("../..")
	read := func(name string) []byte {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		// Git may have changed the line ends on Windows.
		if name == manifestFile {
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
		return data
	}
	want, err := build(read(iconFile), read(manifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(outputFile), want) {
		t.Error("run: go run ./tools/winresource")
	}
}
