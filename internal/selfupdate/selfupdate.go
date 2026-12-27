// Package selfupdate brings the running sshdeck-app up to a newer GitHub
// release: a copy that may write where it is replaces itself with the Wails
// updater, a copy of a system package installs the new package. It fails
// closed: a release without a SHA-256 for its asset is never downloaded.
// Nothing runs unless it is asked to.
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	// Repository is the GitHub repository whose releases are offered.
	Repository = "holdemlab/sshdeck-app"
	// ChecksumAsset is the release asset with the SHA-256 of the others.
	ChecksumAsset = "SHA256SUMS"
)

// responseHeaderTimeout bounds the wait for an answer. A download has no total
// timeout of its own: the caller's context bounds it.
const responseHeaderTimeout = 30 * time.Second

var (
	// ErrUnsupported means that no release asset exists for the platform.
	ErrUnsupported = errors.New("selfupdate: no release asset for this platform")
	// ErrNotBound means that Bind has not been called.
	ErrNotBound = errors.New("selfupdate: the application is not running yet")
	// ErrNoChecksum means that the release cannot be verified.
	ErrNoChecksum = errors.New("selfupdate: the release has no checksum for its asset")
	// ErrNoRelease means that there is nothing to install.
	ErrNoRelease = errors.New("selfupdate: no newer release was found by the last check")
	// ErrNotInPlace means that the copy cannot replace itself: it is where it
	// cannot write, on a phone, or installed by a system package.
	ErrNotInPlace = errors.New("selfupdate: this copy cannot replace itself")
)

var versionFormat = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// AssetName is the exact name of the update payload, or "" where there is none.
func AssetName(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "update_linux_amd64"
	case "windows/amd64":
		return "update_windows_amd64.exe"
	case "darwin/amd64", "darwin/arm64":
		return "sshdeck-app_darwin_universal.zip"
	case "android/arm64":
		return "sshdeck-app_android_arm64.apk"
	}
	return ""
}

// Target is what an update replaces: exe, or on darwin the outermost enclosing
// *.app directory.
func Target(exe, goos string) string {
	if goos != "darwin" {
		return exe
	}
	parts := strings.Split(filepath.ToSlash(exe), "/")
	for i, p := range parts {
		if strings.HasSuffix(p, ".app") {
			return filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		}
	}
	return exe
}

// Writable reports whether a file can be created in dir (it creates and removes
// one).
func Writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".sshdeck-probe-*")
	if err != nil {
		return false
	}
	return errors.Join(f.Close(), os.Remove(f.Name())) == nil
}

// Options configure an Updater.
type Options struct {
	Version    string // required, X.Y.Z (no "v")
	BaseURL    string // "" = https://api.github.com; tests pass an httptest URL
	GOOS       string // "" = runtime.GOOS
	GOARCH     string // "" = runtime.GOARCH
	Executable string // "" = os.Executable()
	System     System // nil = the real machine
}

// Updater checks for and installs releases. It is not safe for concurrent use.
type Updater struct {
	opts     Options
	asset    string
	bound    *updater.Updater // nil before Bind
	provider *github.Provider
	release  *updater.Release // found by the last Check

	// how this copy is installed, set once by resolve
	resolved bool
	exe      string // Linux only; "" when it cannot be found
	owned    bool   // it is, or may be, a file of the sshdeck-app system package
	format   string // "deb" or "rpm" when the package manager updates it
}

// New returns an Updater. It touches neither the network nor the disk.
func New(o Options) (*Updater, error) {
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.GOARCH == "" {
		o.GOARCH = runtime.GOARCH
	}
	asset := AssetName(o.GOOS, o.GOARCH)
	if asset == "" {
		return nil, ErrUnsupported
	}
	if !versionFormat.MatchString(o.Version) {
		return nil, fmt.Errorf("selfupdate: the version %q is not X.Y.Z", o.Version)
	}
	if o.System == nil {
		o.System = machine{}
	}
	return &Updater{opts: o, asset: asset}, nil
}

// Bind configures the application's updater. It works once.
func (s *Updater) Bind(u *updater.Updater) error {
	if s.bound != nil {
		return errors.New("selfupdate: already bound")
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return errors.New("selfupdate: the default HTTP transport was replaced")
	}
	transport = transport.Clone()
	transport.ResponseHeaderTimeout = responseHeaderTimeout
	provider, err := github.New(github.Config{
		Repository:    Repository,
		BaseURL:       s.opts.BaseURL,
		ChecksumAsset: ChecksumAsset,
		AssetMatcher: func(_ updater.CheckRequest, assets []github.ReleaseAsset) int {
			return slices.IndexFunc(assets, func(a github.ReleaseAsset) bool { return a.Name == s.asset })
		},
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	err = u.Init(updater.Config{
		CurrentVersion: s.opts.Version,
		Platform:       s.opts.GOOS,
		Arch:           s.opts.GOARCH,
		Window:         updater.WindowNone,
		Providers:      []updater.Provider{provider},
	})
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	s.bound, s.provider = u, provider
	return nil
}

// InPlace reports whether this copy can install an update itself. For a copy
// that replaces itself it probes on each call.
func (s *Updater) InPlace() bool {
	if s.opts.GOOS == "android" {
		return false
	}
	s.resolve()
	if s.owned {
		// never swapped, even where it could be written: the package database
		// would no longer describe it
		return s.format != ""
	}
	exe := s.exe
	if s.opts.GOOS != "linux" {
		exe = s.opts.Executable
		if exe == "" {
			var err error
			if exe, err = os.Executable(); err != nil {
				return false
			}
		}
	}
	return exe != "" && Writable(filepath.Dir(Target(exe, s.opts.GOOS)))
}

// Check returns the version of a newer release, or "" when there is none.
func (s *Updater) Check(ctx context.Context) (string, error) {
	if s.bound == nil {
		return "", ErrNotBound
	}
	s.resolve() // decides which asset to look for
	s.release = nil
	release, err := s.bound.Check(ctx)
	if err != nil {
		return "", fmt.Errorf("selfupdate: check: %w", err)
	}
	if release == nil {
		return "", nil
	}
	// The Wails updater installs a release without a checksum unverified.
	if release.Verification == nil || len(release.Verification.Digest) == 0 {
		return "", ErrNoChecksum
	}
	s.release = release
	return release.Version, nil
}

// Download fetches, verifies and stages the release of the last Check, for a
// copy that replaces itself.
func (s *Updater) Download(ctx context.Context) error {
	switch {
	case s.bound == nil:
		return ErrNotBound
	case !s.InPlace() || s.Package():
		return ErrNotInPlace
	case s.release == nil:
		return ErrNoRelease
	}
	if err := s.bound.DownloadAndInstall(ctx); err != nil {
		return fmt.Errorf("selfupdate: download: %w", err)
	}
	return nil
}

// Apply installs the release of the last Check and restarts into it. false with
// a nil error means that the password window was dismissed and nothing changed.
func (s *Updater) Apply(ctx context.Context) (installed bool, err error) {
	if s.bound == nil {
		return false, ErrNotBound
	}
	if s.Package() {
		return s.applyPackage(ctx)
	}
	if err := s.Download(ctx); err != nil {
		return false, err
	}
	if err := s.bound.Restart(ctx); err != nil {
		return false, fmt.Errorf("selfupdate: restart: %w", err)
	}
	return true, nil
}
