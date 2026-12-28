package main

import (
	"os"
	"strings"
	"syscall"
)

// drives lists the drives plugged in, besides the one the system is on.
func drives() []string {
	entries, _ := os.ReadDir("/Volumes")
	var out []string
	for _, e := range entries {
		// The system drive appears here as a link, so it is not a directory.
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, "/Volumes/"+e.Name())
		}
	}
	return out
}

func isFAT32(dir string) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return false
	}
	var name []byte
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	return string(name) == "msdos"
}
