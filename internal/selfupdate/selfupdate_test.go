// Tests of the self-update: asset names, the in-place probe and the whole
// check and download against a local release feed. No test touches the real
// network, and every test hands the updater a fake System: the real one asks the
// package database and replaces the process. Apply is never allowed to get as far
// as the Wails Restart, which would re-execute the test binary.
package selfupdate_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/holdemlab/sshdeck-app/internal/app"
	"github.com/holdemlab/sshdeck-app/internal/selfupdate"
	"github.com/holdemlab/sshdeck-app/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

var _ app.Updater = (*selfupdate.Updater)(nil)

const (
	latestPath = "/repos/holdemlab/sshdeck-app/releases/latest"
	linuxAsset = "update_linux_amd64"
	payload    = "\x7fELF new version\x00\x01"
)

func TestConstants(t *testing.T) {
	t.Parallel()
	if selfupdate.Repository != "holdemlab/sshdeck-app" || selfupdate.ChecksumAsset != "SHA256SUMS" {
		t.Errorf("Repository %q, ChecksumAsset %q", selfupdate.Repository, selfupdate.ChecksumAsset)
	}
}

func TestAssetName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ goos, goarch, want string }{
		{"linux", "amd64", "update_linux_amd64"},
		{"windows", "amd64", "update_windows_amd64.exe"},
		{"darwin", "amd64", "sshdeck-app_darwin_universal.zip"},
		{"darwin", "arm64", "sshdeck-app_darwin_universal.zip"},
		{"linux", "arm64", ""},
		{"windows", "arm64", ""},
		{"linux", "386", ""},
		{"android", "arm64", "sshdeck-app_android_arm64.apk"},
		{"android", "amd64", ""},
		{"freebsd", "amd64", ""},
		{"", "", ""},
	} {
		if got := selfupdate.AssetName(c.goos, c.goarch); got != c.want {
			t.Errorf("AssetName(%q, %q) = %q, want %q", c.goos, c.goarch, got, c.want)
		}
	}
}

func TestTarget(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ exe, goos, want string }{
		{"/Applications/sshdeck.app/Contents/MacOS/sshdeck-app", "darwin", "/Applications/sshdeck.app"},
		{"/A/outer.app/Contents/inner.app/Contents/MacOS/x", "darwin", "/A/outer.app"},
		{"/usr/local/bin/sshdeck-app", "darwin", "/usr/local/bin/sshdeck-app"},
		{"/opt/x.app/Contents/MacOS/sshdeck-app", "linux", "/opt/x.app/Contents/MacOS/sshdeck-app"},
		{"/opt/x.app/bin/sshdeck-app.exe", "windows", "/opt/x.app/bin/sshdeck-app.exe"},
		{"/usr/bin/sshdeck-app", "linux", "/usr/bin/sshdeck-app"},
	} {
		if got := filepath.ToSlash(selfupdate.Target(c.exe, c.goos)); got != c.want {
			t.Errorf("Target(%q, %q) = %q, want %q", c.exe, c.goos, got, c.want)
		}
	}
}

// needsModes skips where a directory mode does not stop a write.
func needsModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory modes do not stop this user from writing")
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// readOnly is a directory nothing can be created in.
func readOnly(t *testing.T) string {
	t.Helper()
	needsModes(t)
	dir := t.TempDir()
	chmod(t, dir, 0o555)
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	return dir
}

func TestWritable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if !selfupdate.Writable(dir) {
		t.Error("a fresh directory is not writable")
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("the probe left %v (%v)", left, err)
	}
	if selfupdate.Writable(filepath.Join(dir, "missing")) {
		t.Error("a missing directory is writable")
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if selfupdate.Writable(file) {
		t.Error("a file is a writable directory")
	}
	t.Run("read only", func(t *testing.T) {
		if selfupdate.Writable(readOnly(t)) {
			t.Error("a 0555 directory is writable")
		}
	})
}

func newUpdater(t *testing.T, o selfupdate.Options) *selfupdate.Updater {
	t.Helper()
	if o.System == nil {
		o.System = &fakeSystem{} // a machine without any package tool
	}
	s, err := selfupdate.New(o)
	if err != nil {
		t.Fatalf("New(%+v): %v", o, err)
	}
	return s
}

func TestNew(t *testing.T) {
	t.Parallel()
	nowhere := filepath.Join(t.TempDir(), "missing", "exe")
	newUpdater(t, selfupdate.Options{Version: "10.20.30", GOOS: "linux", GOARCH: "amd64", Executable: nowhere})
	newUpdater(t, selfupdate.Options{Version: "0.1.0", GOOS: "darwin", GOARCH: "arm64"})

	_, err := selfupdate.New(selfupdate.Options{Version: "0.1.0", GOOS: "linux", GOARCH: "arm64"})
	if !errors.Is(err, selfupdate.ErrUnsupported) {
		t.Errorf("linux/arm64: %v, want ErrUnsupported", err)
	}
	for _, v := range []string{"", "1.2", "v1.2.3", "1.2.3-rc1", "1.2.3.4", " 1.2.3", "1.2.3\n", "dev"} {
		s, err := selfupdate.New(selfupdate.Options{Version: v, GOOS: "linux", GOARCH: "amd64"})
		if err == nil || s != nil {
			t.Errorf("New with version %q = %v, %v; want an error", v, s, err)
		}
	}
	// without GOOS and GOARCH the running platform counts
	_, err = selfupdate.New(selfupdate.Options{Version: "0.1.0"})
	if supported := selfupdate.AssetName(runtime.GOOS, runtime.GOARCH) != ""; supported != (err == nil) {
		t.Errorf("New on %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
	}
}

// host is the application as the Wails updater sees it.
type host struct {
	t     *testing.T
	mu    sync.Mutex
	quits int
}

func (h *host) Emit(string, ...any) bool         { return true }
func (h *host) OnEvent(string, func(any)) func() { return func() {} }

func (h *host) OpenWindow(updater.WindowOptions) updater.WindowHandle {
	h.t.Error("the updater opened a window")
	return nil
}

func (h *host) Quit() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.quits++
	h.t.Error("the updater quit the application")
}

// feed is GitHub: the latest release and its assets.
type feed struct {
	srv *httptest.Server

	mu       sync.Mutex
	status   int    // of the release request; 0: 200
	raw      string // replaces the release JSON when set
	tag      string
	names    []string
	files    map[string]string
	requests []string // "METHOD path?query"
	auth     []string // Authorization headers received
}

func sum(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// newFeed publishes tag with the assets of a release, the payload among decoys
// that a looser matcher would take, and a matching SHA256SUMS.
func newFeed(t *testing.T, tag string) *feed {
	t.Helper()
	f := &feed{tag: tag, files: map[string]string{}}
	var sums strings.Builder
	for _, name := range []string{
		"sshdeck-app_linux_amd64.deb", "sshdeck-app_linux_amd64.rpm", "sshdeck-app_linux_amd64.tar.gz", "update_linux_amd64.sig",
		"sshdeck-app_windows_amd64_setup.exe", "sshdeck-app_darwin_universal.dmg", linuxAsset, "update_windows_amd64.exe",
	} {
		content := "decoy " + name
		if name == linuxAsset {
			content = payload
		}
		if name == "update_windows_amd64.exe" {
			content = "MZ windows build"
		}
		f.put(name, content)
		fmt.Fprintf(&sums, "%s  %s\n", sum(content), name)
	}
	f.put(selfupdate.ChecksumAsset, sums.String())
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *feed) put(name, content string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.files[name]; !ok {
		f.names = append(f.names, name)
	}
	f.files[name] = content
}

func (f *feed) remove(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.names = slices.DeleteFunc(f.names, func(n string) bool { return n == name })
	delete(f.files, name)
}

func (f *feed) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *feed) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	if a := r.Header.Get("Authorization"); a != "" {
		f.auth = append(f.auth, a)
	}
	if name, ok := strings.CutPrefix(r.URL.Path, "/asset/"); ok {
		content, found := f.files[name]
		if !found {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(content))
		return
	}
	if r.URL.Path != latestPath {
		http.NotFound(w, r)
		return
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	if f.raw != "" {
		_, _ = w.Write([]byte(f.raw))
		return
	}
	var assets []map[string]any
	for i, name := range f.names {
		assets = append(assets, map[string]any{"id": i + 1, "name": name, "size": len(f.files[name]),
			"url": f.srv.URL + "/asset/" + name})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": f.tag, "assets": assets})
}

func (f *feed) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

func (f *feed) options() selfupdate.Options {
	return selfupdate.Options{Version: "0.1.0", BaseURL: f.srv.URL, GOOS: "linux", GOARCH: "amd64"}
}

// bound is an updater bound to a fresh Wails updater, with the staged download
// removed at the end.
func bound(t *testing.T, o selfupdate.Options) (*selfupdate.Updater, *updater.Updater) {
	t.Helper()
	s := newUpdater(t, o)
	u := updater.New(&host{t: t})
	if err := s.Bind(u); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	t.Cleanup(func() {
		if p := u.DownloadedPath(); p != "" {
			_ = os.RemoveAll(filepath.Dir(p))
		}
	})
	return s, u
}

func checkVersion(t *testing.T, s *selfupdate.Updater, want string) {
	t.Helper()
	got, err := s.Check(context.Background())
	if err != nil || got != want {
		t.Fatalf("Check = %q, %v; want %q", got, err, want)
	}
}

func TestBind(t *testing.T) {
	t.Parallel()
	f := newFeed(t, "v0.2.0")
	s, u := bound(t, f.options())
	if u.CurrentVersion() != "0.1.0" {
		t.Errorf("CurrentVersion = %q", u.CurrentVersion())
	}
	if err := s.Bind(u); err == nil {
		t.Error("a second Bind succeeded")
	}
	if err := s.Bind(updater.New(&host{t: t})); err == nil {
		t.Error("Bind to another updater succeeded")
	}
	if got := f.asked(); len(got) != 0 {
		t.Errorf("Bind asked %v: nothing is checked unasked", got)
	}
}

func TestBeforeBind(t *testing.T) {
	t.Parallel()
	s := newUpdater(t, selfupdate.Options{Version: "0.1.0", GOOS: "linux", GOARCH: "amd64",
		Executable: filepath.Join(t.TempDir(), "missing", "exe")})
	ctx := context.Background()
	if v, err := s.Check(ctx); v != "" || !errors.Is(err, selfupdate.ErrNotBound) {
		t.Errorf("Check = %q, %v", v, err)
	}
	// ErrNotBound comes before ErrNotInPlace
	if err := s.Download(ctx); !errors.Is(err, selfupdate.ErrNotBound) {
		t.Errorf("Download = %v", err)
	}
	if installed, err := s.Apply(ctx); installed || !errors.Is(err, selfupdate.ErrNotBound) {
		t.Errorf("Apply = %v, %v", installed, err)
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ tag, want string }{
		"newer":       {"v0.2.0", "0.2.0"},
		"newer major": {"v1.0.0", "1.0.0"},
		"same":        {"v0.1.0", ""},
		"older":       {"v0.0.9", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFeed(t, c.tag)
			s, _ := bound(t, f.options())
			checkVersion(t, s, c.want)
			want := []string{"GET " + latestPath}
			if c.want != "" {
				want = append(want, "GET /asset/SHA256SUMS")
			}
			if got := f.asked(); !slices.Equal(got, want) {
				t.Errorf("requests = %v, want %v", got, want)
			}
			if len(f.auth) != 0 {
				t.Error("an Authorization header was sent")
			}
		})
	}
}

// Every way a check can end without a release also forgets the earlier one.
func TestCheckForgetsThePendingRelease(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*feed)
		err    error
	}{
		"no release at all": {func(f *feed) { f.set(func() { f.status = http.StatusNotFound }) }, nil},
		"nothing newer":     {func(f *feed) { f.set(func() { f.tag = "v0.1.0" }) }, nil},
		"no SHA256SUMS":     {func(f *feed) { f.remove("SHA256SUMS") }, selfupdate.ErrNoChecksum},
		"no line for the asset": {func(f *feed) {
			// a line for a name that only ends the same is not the asset's line
			f.put("SHA256SUMS", sum(payload)+"  old_"+linuxAsset+"\n")
		}, selfupdate.ErrNoChecksum},
		"a line without a digest": {func(f *feed) { f.put("SHA256SUMS", "  "+linuxAsset+"\n") }, selfupdate.ErrNoChecksum},
		"an empty SHA256SUMS":     {func(f *feed) { f.put("SHA256SUMS", "") }, selfupdate.ErrNoChecksum},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFeed(t, "v0.2.0")
			s, u := bound(t, f.options())
			checkVersion(t, s, "0.2.0")
			c.change(f)
			v, err := s.Check(context.Background())
			if v != "" || !errors.Is(err, c.err) {
				t.Fatalf("Check = %q, %v; want \"\", %v", v, err, c.err)
			}
			if err := s.Download(context.Background()); !errors.Is(err, selfupdate.ErrNoRelease) {
				t.Errorf("Download = %v, want ErrNoRelease", err)
			}
			if p := u.DownloadedPath(); p != "" {
				t.Errorf("staged %s", p)
			}
			if slices.Contains(f.asked(), "GET /asset/"+linuxAsset) {
				t.Error("an unverifiable payload was downloaded")
			}
		})
	}
}

func TestCheckFailures(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*feed){
		"HTTP 500": func(f *feed) { f.status = http.StatusInternalServerError },
		"HTTP 403": func(f *feed) { f.status = http.StatusForbidden },
		"bad JSON": func(f *feed) { f.raw = "<html>rate limited" },
		"no asset for this platform, decoys only": func(f *feed) {
			f.names = slices.DeleteFunc(f.names, func(n string) bool { return n == linuxAsset })
		},
		"a path in the asset name": func(f *feed) {
			i := slices.Index(f.names, linuxAsset)
			f.names[i] = "../../" + linuxAsset
		},
		"a malformed digest": func(f *feed) { f.files["SHA256SUMS"] = "zz  " + linuxAsset + "\n" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFeed(t, "v0.2.0")
			f.set(func() { change(f) })
			s, u := bound(t, f.options())
			v, err := s.Check(context.Background())
			if v != "" || err == nil {
				t.Fatalf("Check = %q, %v; want an error", v, err)
			}
			if errors.Is(err, selfupdate.ErrNoChecksum) {
				t.Errorf("err = %v: this is no missing checksum", err)
			}
			if err := s.Download(context.Background()); !errors.Is(err, selfupdate.ErrNoRelease) {
				t.Errorf("Download = %v, want ErrNoRelease", err)
			}
			if p := u.DownloadedPath(); p != "" {
				t.Errorf("staged %s", p)
			}
		})
	}
}

func TestCheckCanceled(t *testing.T) {
	t.Parallel()
	f := newFeed(t, "v0.2.0")
	s, _ := bound(t, f.options())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if v, err := s.Check(ctx); v != "" || err == nil {
		t.Errorf("Check = %q, %v; want an error", v, err)
	}
}

// Download stages exactly the bytes of the asset of the chosen platform.
func TestDownload(t *testing.T) {
	t.Parallel()
	for goos, want := range map[string]struct{ asset, content string }{
		"linux":   {linuxAsset, payload},
		"windows": {"update_windows_amd64.exe", "MZ windows build"},
	} {
		t.Run(goos, func(t *testing.T) {
			t.Parallel()
			f := newFeed(t, "v0.2.0")
			o := f.options()
			o.GOOS = goos
			s, u := bound(t, o)
			checkVersion(t, s, "0.2.0")
			if err := s.Download(context.Background()); err != nil {
				t.Fatalf("Download: %v", err)
			}
			got, err := os.ReadFile(u.DownloadedPath())
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want.content {
				t.Errorf("staged %q, want %q", got, want.content)
			}
			if !slices.Contains(f.asked(), "GET /asset/"+want.asset) || len(f.auth) != 0 {
				t.Errorf("requests %v, authorization %v", f.asked(), f.auth)
			}
		})
	}
}

// A payload that is not what SHA256SUMS says is never staged.
func TestDownloadDigestMismatch(t *testing.T) {
	t.Parallel()
	for name, served := range map[string]string{
		"replaced":  "\x7fELF malicious",
		"truncated": payload[:4],
		"extended":  payload + "x",
		"empty":     "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFeed(t, "v0.2.0")
			f.put(linuxAsset, served)
			s, u := bound(t, f.options())
			checkVersion(t, s, "0.2.0")
			if err := s.Download(context.Background()); err == nil {
				t.Fatal("a wrong payload was accepted")
			}
			if p := u.DownloadedPath(); p != "" {
				t.Errorf("staged %s", p)
			}
		})
	}
}

func TestApplyWithoutACheck(t *testing.T) {
	t.Parallel()
	f := newFeed(t, "v0.2.0")
	s, _ := bound(t, f.options())
	if installed, err := s.Apply(context.Background()); installed || !errors.Is(err, selfupdate.ErrNoRelease) {
		t.Errorf("Apply = %v, %v; want false, ErrNoRelease", installed, err)
	}
}

func TestDownloadWithoutACheck(t *testing.T) {
	t.Parallel()
	f := newFeed(t, "v0.2.0")
	s, _ := bound(t, f.options())
	if err := s.Download(context.Background()); !errors.Is(err, selfupdate.ErrNoRelease) {
		t.Errorf("Download = %v, want ErrNoRelease", err)
	}
	if got := f.asked(); len(got) != 0 {
		t.Errorf("requests = %v", got)
	}
}

// A copy installed by a system package can look for a version, not take it.
func TestNotInPlace(t *testing.T) {
	t.Parallel()
	f := newFeed(t, "v0.2.0")
	o := f.options()
	o.Executable = filepath.Join(readOnly(t), "sshdeck-app")
	s, u := bound(t, o)
	if s.InPlace() {
		t.Error("InPlace in a read-only directory")
	}
	// ErrNotInPlace comes before ErrNoRelease
	if err := s.Download(context.Background()); !errors.Is(err, selfupdate.ErrNotInPlace) {
		t.Errorf("Download before a check = %v", err)
	}
	checkVersion(t, s, "0.2.0")
	if err := s.Download(context.Background()); !errors.Is(err, selfupdate.ErrNotInPlace) {
		t.Errorf("Download = %v, want ErrNotInPlace", err)
	}
	if installed, err := s.Apply(context.Background()); installed || !errors.Is(err, selfupdate.ErrNotInPlace) {
		t.Errorf("Apply = %v, %v; want false, ErrNotInPlace", installed, err)
	}
	if u.DownloadedPath() != "" || slices.Contains(f.asked(), "GET /asset/"+linuxAsset) {
		t.Error("the payload was downloaded")
	}
}

func TestInPlace(t *testing.T) {
	t.Parallel()
	at := func(goos, exe string) *selfupdate.Updater {
		return newUpdater(t, selfupdate.Options{Version: "0.1.0", GOOS: goos, GOARCH: "amd64", Executable: exe})
	}
	if !newUpdater(t, selfupdate.Options{Version: "0.1.0", GOOS: "linux", GOARCH: "amd64"}).InPlace() {
		t.Error("the running test binary's directory is writable")
	}
	if at("linux", filepath.Join(t.TempDir(), "missing", "exe")).InPlace() {
		t.Error("InPlace for an executable whose directory does not exist")
	}

	t.Run("probed on each call", func(t *testing.T) {
		needsModes(t)
		dir := t.TempDir()
		s := at("linux", filepath.Join(dir, "sshdeck-app"))
		for _, mode := range []os.FileMode{0o755, 0o555, 0o755} {
			chmod(t, dir, mode)
			if got := s.InPlace(); got != (mode == 0o755) {
				t.Errorf("InPlace with mode %o = %v", mode, got)
			}
		}
	})

	// On macOS the whole bundle is replaced: the directory of the .app counts.
	t.Run("app bundle", func(t *testing.T) {
		needsModes(t)
		root := t.TempDir()
		macos := filepath.Join(root, "sshdeck.app", "Contents", "MacOS")
		if err := os.MkdirAll(macos, 0o755); err != nil {
			t.Fatal(err)
		}
		s := at("darwin", filepath.Join(macos, "sshdeck-app"))
		t.Cleanup(func() { _, _ = os.Chmod(root, 0o755), os.Chmod(macos, 0o755) })
		chmod(t, macos, 0o555)
		if !s.InPlace() {
			t.Error("the directory of the bundle is writable")
		}
		chmod(t, macos, 0o755)
		chmod(t, root, 0o555)
		if s.InPlace() {
			t.Error("the directory of the bundle is not writable")
		}
	})
}
