// Signrelease makes the signing keys and signs a draft release, so that
// ReadyShelf's "Update now" button accepts it. Run it from the repository:
//
//	go run ./tools/signrelease keygen
//	go run ./tools/signrelease sign v0.5.0
//
// Signing needs the GitHub command line program, gh, signed in.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"readyshelf/internal/releasesig"
)

const (
	repo          = "zamays/readyshelf"
	publicKeys    = "releasekeys.txt"
	minPassphrase = 12
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "signrelease:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("signrelease", flag.ContinueOnError)
	keys := flags.String("keys", filepath.Join(home, "readyshelf-signing"), "folder for the private keys")
	key := flags.String("key", "", "private key to sign with (default: main.key in that folder)")
	if len(args) == 0 {
		return errors.New("say \"keygen\" or \"sign TAG\"")
	}
	command := args[0]
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	in := bufio.NewReader(os.Stdin)
	switch {
	case command == "keygen" && flags.NArg() == 0:
		return keygen(in, *keys)
	case command == "sign" && flags.NArg() == 1:
		if *key == "" {
			*key = filepath.Join(*keys, "main.key")
		}
		return sign(in, *key, flags.Arg(0))
	}
	return errors.New("say \"keygen\" or \"sign TAG\"")
}

// secret reads a line without showing it, where "stty" exists.
func secret(in *bufio.Reader, question string) (string, error) {
	fmt.Print(question)
	stty := func(arg string) error {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		return c.Run()
	}
	if runtime.GOOS != "windows" && stty("-echo") == nil {
		defer func() { stty("echo"); fmt.Println() }()
	}
	line, err := in.ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

// keygen makes the everyday key and a spare, and records their public halves.
func keygen(in *bufio.Reader, dir string) error {
	old, err := os.ReadFile(publicKeys)
	if err != nil {
		return fmt.Errorf("run this from the repository folder: %w", err)
	}
	if len(releasesig.PublicKeys(string(old))) > 0 {
		return errors.New(publicKeys + " already has keys; remove them first if you mean to replace them")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fmt.Printf("This makes two signing keys in %s: main.key and spare.key.\nChoose a passphrase of %d characters or more, and write it down.\n", dir, minPassphrase)
	first, err := secret(in, "Passphrase: ")
	if err != nil {
		return err
	}
	again, err := secret(in, "Type it again: ")
	if err != nil {
		return err
	}
	if len(first) < minPassphrase || first != again {
		return errors.New("too short, or the two did not match; nothing was made")
	}
	added := ""
	// Keys that were not recorded are of no use, and would stop the next try.
	var made []string
	recorded := false
	defer func() {
		if !recorded {
			for _, path := range made {
				os.Remove(path)
			}
		}
	}()
	for _, name := range []string{"main", "spare"} {
		public, file, err := releasesig.NewKey(first)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name+".key")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		made = append(made, path)
		_, err = f.Write(file)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		added += base64.StdEncoding.EncodeToString(public) + "  # " + name + "\n"
	}
	if err := os.WriteFile(publicKeys, append(old, added...), 0o644); err != nil {
		return err
	}
	recorded = true
	fmt.Printf(`
Done. Now:
 1. Commit %s. It holds only the public keys.
 2. Move %s onto a USB stick kept somewhere safe. Never put
    either key on GitHub.
 3. Keep a copy of main.key too. Without a key and the passphrase, people have
    to download the next version by hand.
`, publicKeys, filepath.Join(dir, "spare.key"))
	return nil
}

func gh(args ...string) (string, error) {
	c := exec.Command("gh", args...)
	c.Stderr = os.Stderr
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

// sign downloads the files of a release, checks them against SHA256SUMS, and
// uploads a signature of that list.
func sign(in *bufio.Reader, keyPath, tag string) error {
	file, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "readyshelf-sign")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	commit, err := gh("api", "repos/"+repo+"/commits/"+tag, "--jq", ".sha")
	if err != nil {
		return fmt.Errorf("could not find the tag %s: %w", tag, err)
	}
	fmt.Println("Downloading the files of", tag, "...")
	if _, err := gh("release", "download", tag, "--repo", repo, "--dir", dir, "--clobber"); err != nil {
		return err
	}
	sums, err := checkFiles(dir)
	if err != nil {
		return err
	}
	public, err := os.ReadFile(publicKeys)
	if err != nil {
		return fmt.Errorf("run this from the repository folder: %w", err)
	}
	fmt.Printf("\n%s\nTag %s is commit %s.\nSign only if that is the commit and these are the files you expect.\n", sums, tag, commit)
	passphrase, err := secret(in, "Passphrase to sign (Enter alone to stop): ")
	if err != nil || passphrase == "" {
		return errors.New("nothing was signed")
	}
	private, err := releasesig.OpenKey(file, passphrase)
	if err != nil {
		return err
	}
	sig := releasesig.Sign(private, sums)
	if !releasesig.Verify(releasesig.PublicKeys(string(public)), sums, sig) {
		return errors.New("this key is not in " + publicKeys + ", so ReadyShelf would refuse it; nothing was uploaded")
	}
	path := filepath.Join(dir, releasesig.SignatureName)
	if err := os.WriteFile(path, sig, 0o644); err != nil {
		return err
	}
	if _, err := gh("release", "upload", tag, path, "--repo", repo, "--clobber"); err != nil {
		return err
	}
	fmt.Println("Signed. You can publish the release now.")
	return nil
}

// checkFiles makes sure the downloaded files are exactly those listed.
func checkFiles(dir string) ([]byte, error) {
	sums, err := os.ReadFile(filepath.Join(dir, releasesig.SumsName))
	if err != nil {
		return nil, fmt.Errorf("the release has no %s: %w", releasesig.SumsName, err)
	}
	want := releasesig.Sums(sums)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if name == releasesig.SumsName || name == releasesig.SignatureName {
			continue
		}
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return nil, err
		}
		if want[name] != fmt.Sprintf("%x", h.Sum(nil)) {
			return nil, fmt.Errorf("%s does not match %s; do not sign this release", name, releasesig.SumsName)
		}
		delete(want, name)
	}
	for name := range want {
		return nil, fmt.Errorf("%s is listed but missing from the release", name)
	}
	return sums, nil
}
