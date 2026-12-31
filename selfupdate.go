package main

// Updating ReadyShelf itself: what kind of installation this is, and fetching a
// release that is signed. swap.go puts it in place and restart.go starts it.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"readyshelf/internal/releasesig"
)

const (
	maxInstaller = 500 << 20 // far more than any release file
	maxList      = 64 << 10  // SHA256SUMS and its signature
	updateFolder = "update"  // where a new version waits, inside the program folder
)

// The kinds of installation, by how they are updated.
const (
	macApp    = "mac"     // the .app is replaced
	winSetup  = "windows" // the setup program is run quietly
	unpacked  = "folder"  // the files of a .tar.gz are replaced
	linuxDeb  = "deb"     // only downloaded: installing needs sudo
	debBinary = "/usr/bin/readyshelf"
)

type installation struct {
	kind string
	exe  string // the program running
	root string // the .app, or the folder the program is in
}

// findInstallation works out how this copy was installed. The error is in
// words for the person.
func findInstallation(goos, exe string) (installation, error) {
	in := installation{exe: exe, root: filepath.Dir(exe)}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(in.root, name))
		return err == nil
	}
	switch goos {
	case "darwin":
		app, _, ok := strings.Cut(exe, ".app/Contents/MacOS/")
		if !ok {
			break
		}
		in.kind, in.root = macApp, app+".app"
		if strings.Contains(exe, "/AppTranslocation/") {
			return in, errors.New("macOS is running this copy from a temporary place. Drag ReadyShelf into Applications, then open it from there")
		}
	case "windows":
		if has("uninstall.exe") {
			in.kind = winSetup
		}
	case "linux":
		if filepath.ToSlash(exe) == debBinary {
			in.kind = linuxDeb
		} else if has("kiwix-serve") {
			in.kind = unpacked
		}
	}
	if in.kind == "" {
		return in, errors.New("this copy was not installed from a ReadyShelf download")
	}
	return in, nil
}

// thisInstallation is the running program's.
func (a *App) thisInstallation() (installation, error) {
	exe := a.exe
	if exe == "" {
		p, err := os.Executable()
		if err != nil {
			return installation{}, err
		}
		if exe, err = filepath.EvalSymlinks(p); err != nil {
			return installation{}, err
		}
	}
	return findInstallation(runtime.GOOS, exe)
}

// replaceable says why ReadyShelf cannot replace this installation itself.
func (in installation) replaceable() error {
	if in.kind == linuxDeb {
		return nil // nothing is replaced
	}
	dirs := []string{in.root}
	if in.kind == macApp {
		dirs = append(dirs, filepath.Dir(in.root))
	}
	for _, d := range dirs {
		if !writable(d) {
			return fmt.Errorf("you do not have permission to change %s", d)
		}
	}
	return nil
}

// releaseFile is the name of the file this installation needs from a release.
// The version is part of it, so a signed list from an older release never
// names the file of a newer one.
func releaseFile(kind, goarch, version string) (string, error) {
	switch {
	case kind == macApp && goarch == "arm64":
		return "readyshelf-" + version + "-mac-apple.dmg", nil
	case kind == macApp && goarch == "amd64":
		return "readyshelf-" + version + "-mac-intel.dmg", nil
	case kind == winSetup && goarch == "amd64":
		return "readyshelf-" + version + "-windows-setup.exe", nil
	}
	arch := map[string]string{"amd64": "amd64", "arm64": "arm64", "arm": "armhf"}[goarch]
	switch {
	case arch != "" && kind == unpacked:
		return "readyshelf-" + version + "-linux-" + arch + ".tar.gz", nil
	case arch != "" && kind == linuxDeb:
		return "readyshelf_" + version + "_" + arch + ".deb", nil
	}
	return "", errors.New("there is no download for this kind of computer")
}

// plainVersion is the version as the program and the file names have it.
func plainVersion(tag string) string { return strings.TrimPrefix(tag, "v") }

func (r *release) asset(name string) string {
	i := slices.IndexFunc(r.Assets, func(a releaseAsset) bool { return a.Name == name })
	if i < 0 {
		return ""
	}
	return r.Assets[i].URL
}

// signed reports whether the release has what is needed to check file. Whether
// the signature is right is only known once it is downloaded.
func (r *release) signed(file string) bool {
	return r.asset(releasesig.SumsName) != "" && r.asset(releasesig.SignatureName) != "" && r.asset(file) != ""
}

// canUpdate says why this copy cannot fetch release r itself, or nil.
func (a *App) canUpdate(r *release) (installation, string, error) {
	in, err := a.thisInstallation()
	if err != nil {
		return in, "", err
	}
	if len(releasesig.PublicKeys(a.releaseKeys)) == 0 {
		return in, "", errors.New("this copy has no key to check releases with")
	}
	if err := in.replaceable(); err != nil {
		return in, "", err
	}
	if r == nil {
		return in, "", nil
	}
	file, err := releaseFile(in.kind, runtime.GOARCH, plainVersion(r.Tag))
	if err != nil {
		return in, "", err
	}
	if !r.signed(file) {
		return in, "", errors.New("that release is not signed, so download it from the Releases page")
	}
	return in, file, nil
}

// getAsset starts one download from a release.
func (a *App) getAsset(ctx context.Context, url string) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "readyshelf/"+a.version)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, 0, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return resp.Body, resp.ContentLength, nil
}

func (a *App) getList(ctx context.Context, url string) ([]byte, error) {
	body, _, err := a.getAsset(ctx, url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, maxList))
}

type countedWriter struct {
	done, total int64
	report      func(done, total int64)
}

func (c *countedWriter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.report != nil && c.total > 0 {
		c.report(c.done, c.total)
	}
	return len(p), nil
}

// fetchRelease downloads file from release r into dir. Nothing is left there
// unless the release is signed with one of our keys and the file is the one
// signed.
func (a *App) fetchRelease(ctx context.Context, r *release, file, dir string) (string, error) {
	if !r.signed(file) {
		return "", errors.New("that release is not signed, so it was not downloaded")
	}
	sums, err := a.getList(ctx, r.asset(releasesig.SumsName))
	if err != nil {
		return "", err
	}
	sig, err := a.getList(ctx, r.asset(releasesig.SignatureName))
	if err != nil {
		return "", err
	}
	if !releasesig.Verify(releasesig.PublicKeys(a.releaseKeys), sums, sig) {
		return "", errors.New("the release is not signed by ReadyShelf, so it was not installed")
	}
	want := releasesig.Sums(sums)[file]
	if want == "" {
		return "", fmt.Errorf("the signed list of the release does not include %s", file)
	}
	body, size, err := a.getAsset(ctx, r.asset(file))
	if err != nil {
		return "", err
	}
	defer body.Close()
	if free, ok := a.freeSpace(dir); ok && size > 0 && free < 3*size {
		return "", fmt.Errorf("not enough room: updating needs about %s free", humanSize(3*size))
	}
	part := filepath.Join(dir, file+".part")
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	defer os.Remove(part) // gone already if all went well
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum, &countedWriter{total: size, report: a.onProgress}), io.LimitReader(body, maxInstaller+1))
	if err != nil {
		return "", err
	}
	if n > maxInstaller || fmt.Sprintf("%x", sum.Sum(nil)) != want {
		return "", errors.New("the download is damaged or has been changed, so it was thrown away")
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return "", err
	}
	final := filepath.Join(dir, file)
	return final, os.Rename(part, final)
}

// stagedUpdate is a new version, checked and ready to be put in place.
type stagedUpdate struct {
	in      installation
	path    string // the new .app, the folder of new files, or the setup program
	version string
}

// stagingDir is beside the program, so that moving into place cannot fail for
// being on another drive.
func (in installation) stagingDir() string {
	if in.kind == macApp {
		return filepath.Join(filepath.Dir(in.root), ".ReadyShelf-update")
	}
	return filepath.Join(in.root, updateFolder)
}

// prepare downloads release r and makes it ready for swap.
func (a *App) prepare(ctx context.Context, r *release) (stagedUpdate, error) {
	in, file, err := a.canUpdate(r)
	s := stagedUpdate{in: in, version: plainVersion(r.Tag)}
	if err != nil {
		return s, err
	}
	if in.kind == linuxDeb {
		return s, errors.New("this installation is updated with a command")
	}
	dir := in.stagingDir()
	if err := os.RemoveAll(dir); err != nil {
		return s, err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return s, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	switch in.kind {
	case winSetup:
		s.path, err = a.fetchRelease(ctx, r, file, dir)
	case unpacked:
		var archive string
		if archive, err = a.fetchRelease(ctx, r, file, dir); err != nil {
			break
		}
		s.path = dir
		if err = untar(archive, dir); err == nil {
			err = os.Remove(archive)
		}
	case macApp:
		s.path, err = a.prepareApp(ctx, r, file, dir)
	}
	ok = err == nil
	return s, err
}

// untar unpacks the files of a release archive, which are all in one folder.
func untar(archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	t := tar.NewReader(z)
	found := false
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		_, name := path.Split(h.Name)
		if !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) || name == updateFolder || name == previousFolder {
			return fmt.Errorf("the archive holds an unexpected file: %s", h.Name)
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, h.FileInfo().Mode().Perm()|0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(t, maxInstaller))
		if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
			return err
		}
		found = found || name == "readyshelf"
	}
	if !found {
		return errors.New("the archive does not hold ReadyShelf")
	}
	return nil
}

// prepareApp copies the app out of the disk image and checks its seal.
func (a *App) prepareApp(ctx context.Context, r *release, file, dir string) (string, error) {
	tmp, err := os.MkdirTemp("", "readyshelf-update")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	image, err := a.fetchRelease(ctx, r, file, tmp)
	if err != nil {
		return "", err
	}
	mount := filepath.Join(tmp, "disk")
	if out, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "attach", "-quiet", "-nobrowse", "-readonly", "-mountpoint", mount, image).CombinedOutput(); err != nil {
		return "", fmt.Errorf("could not open the download: %w %s", err, out)
	}
	defer exec.Command("/usr/bin/hdiutil", "detach", "-quiet", "-force", mount).Run()
	app := filepath.Join(dir, "ReadyShelf.app")
	if err := copyTree(filepath.Join(mount, "ReadyShelf.app"), app); err != nil {
		return "", err
	}
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", app).CombinedOutput(); err != nil {
		return "", fmt.Errorf("the new app did not pass macOS's check: %w %s", err, out)
	}
	return app, nil
}

// copyTree copies a folder, keeping permissions and links.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, dst)
		}
		return copyFile(p, dst, info.Mode().Perm())
	})
}

func copyFile(from, to string, mode fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}
