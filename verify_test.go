package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestVerifyAndRepair(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		repaired     bool
	}{{"yes", "y\n", true}, {"no", "n\n", false}, {"no input", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			v := version2()
			_, a, out := newFake(t, v)
			must(t, a.installNames(ctx, []string{"en"}, ""))
			must(t, a.verify(ctx, nil))
			must(t, os.WriteFile(a.path(v.file()), []byte("rot"), 0o644))
			a.in = newInput(strings.NewReader(tc.answer))
			err := a.verify(ctx, nil)
			if (err == nil) != tc.repaired {
				t.Fatalf("err = %v\n%s", err, out)
			}
			got, _ := os.ReadFile(a.path(v.file()))
			if bytes.Equal(got, v.data) != tc.repaired {
				t.Errorf("repaired = %v", !tc.repaired)
			}
		})
	}
}

func TestLowSpace(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		updated      bool
	}{{"agrees", "y\n", true}, {"refuses", "n\n", false}, {"nobody there", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f, a, out := newFake(t, version1())
			must(t, a.installNames(ctx, []string{"en"}, ""))
			f.items = []item{version2()}
			// Room for the new file only once the old one is gone.
			a.freeSpace = func(string) (int64, bool) {
				if _, err := os.Stat(a.path(version1().file())); err == nil {
					return int64(len(version2().data)) - 1, true
				}
				return 1 << 40, true
			}
			a.in = newInput(strings.NewReader(tc.answer))
			err := a.updateNames(ctx, nil)
			want := version1()
			if tc.updated {
				want = version2()
			}
			if (err == nil) != tc.updated {
				t.Fatalf("err = %v\n%s", err, out)
			}
			wantFiles(t, a, map[string][]byte{want.file(): want.data})
		})
	}
}

func TestLowSpaceFailedDownloadIsRemembered(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	f.items, f.badHash = []item{version2()}, true
	a.freeSpace = func(string) (int64, bool) {
		if _, err := os.Stat(a.path(version1().file())); err == nil {
			return int64(len(version2().data)) - 1, true
		}
		return 1 << 40, true
	}
	a.in = newInput(strings.NewReader("y\n"))
	if a.updateNames(ctx, nil) == nil {
		t.Fatal("expected failure")
	}
	l, err := a.LoadLibrary()
	must(t, err)
	if len(l.Books) != 0 || len(l.Pending) != 1 {
		t.Errorf("library = %+v", l)
	}
}

func TestFAT32RefusesLargeFiles(t *testing.T) {
	_, a, _ := newFake(t, version1())
	a.isFAT32 = func(string) bool { return true }
	if err := a.checkFileSize(a.dir, "big", fat32Limit+1); err == nil || !strings.Contains(err.Error(), "FAT32") {
		t.Errorf("err = %v", err)
	}
	must(t, a.checkFileSize(a.dir, "small", fat32Limit))
}

func TestOldReader(t *testing.T) {
	for in, want := range map[string]bool{
		"kiwix-tools 3.3.0\n\nlibkiwix 12": true,
		"kiwix-tools 3.4.0":                false, "kiwix-tools 4.0.0": false, "kiwix-tools 10.0.0": false, "": false,
	} {
		if _, old := oldReader(in); old != want {
			t.Errorf("%q: old = %v", in, old)
		}
	}
}
