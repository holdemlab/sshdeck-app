// Package app is the service behind the graphical sshdeck: everything the page
// can ask for. It knows nothing about Wails.
package app

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/localshell"
	"github.com/holdemlab/sshdeck-core/session"
	"github.com/holdemlab/sshdeck-core/sshclient"
)

// Version is the release of the app. It is a variable so that a release build
// can stamp it: -ldflags "-X github.com/holdemlab/sshdeck-app/internal/app.Version=X.Y.Z".
var Version = "0.1.0"

const (
	Developer       = "holdemlab"
	ProjectURL      = "https://github.com/holdemlab/sshdeck-app"
	EventName       = "sshdeck:session"
	ReplayBytes     = 1 << 20   // passed to session.Options
	MaxChunk        = 4096      // passed to session.Options; keeps one event under Wails' 8192-byte inline limit
	HighWater       = 512 << 10 // unacknowledged bytes at which an attachment stops emitting output
	MaxWrite        = 1 << 20   // largest Write payload, bytes
	MaxKeyFile      = 64 << 10  // largest private key accepted, bytes
	KeepAliveMinGap = time.Second

	ReleasesURL        = ProjectURL + "/releases/latest"
	UpdateCheckTimeout = 30 * time.Second
	UpdateApplyTimeout = 15 * time.Minute // checking, downloading and installing
)

// Options configure a Service.
type Options struct {
	Dir        string                                          // absolute; required
	Platform   string                                          // "linux", "android", "windows" or "darwin"; "" means runtime.GOOS
	Emit       func(name string, data any)                     // required; concurrent-safe
	KeepAlive  KeepAlive                                       // nil: none
	PickFile   func() (path string, cleanup func(), err error) // nil: unsupported. path "" means canceled
	PickFolder func() (path string, err error)                 // nil: unsupported. path "" means canceled
	ImportPath string                                          // sshdeck's sessions.yaml to offer; "" disables import
	StatusBar  func(darkIcons bool)                            // nil: none

	SaveFile func(name string, data []byte) (saved bool, err error) // nil: none; saved false: canceled
	Offer    func(name string, data []byte) (path string)           // nil: none; used when SaveFile is nil
	KDF      KDFParams                                              // zero: 3, 65536, 4

	Fonts func() ([]string, error) // installed font families; nil: no list

	OpenURL    func(url string) error // opens url in the system browser; nil: unsupported
	OnLanguage func(lang string)      // told the resolved language, "en" or "uk"; nil: none

	Update   Updater              // nil: this build cannot update itself
	OnUpdate func(version string) // told the newer version, or "" when there is none, after every finished check; nil: none
}

// Service is the bound API. Every exported method is callable from the page.
type Service struct {
	opts     Options
	dir      string
	platform string
	mgr      *session.Manager
	secrets  *sshclient.Secrets
	live     *liveness

	mu       sync.Mutex // settings and warnings
	settings Settings
	warnings []string

	treeMu sync.Mutex // sessions.yaml and state.yaml
	keyMu  sync.Mutex // the key store, keys.yaml and picked
	picked *pickedKey // the key file that waits for its name

	updateMu  sync.Mutex                 // one check or installation at a time; taken with no other lock
	startOnce sync.Once                  // the check at start
	starting  sync.RWMutex               // written by the check at start, read by the others; taken before updateMu
	found     atomic.Pointer[UpdateInfo] // the last successful check; nil before it

	backupMu sync.Mutex // the picked backup; taken before keyMu, treeMu and mu
	pending  []byte     // encrypted
	opened   *unlocked
	folder   string // picked to unpack the keys of opened into; "" none

	sessMu  sync.Mutex // meta and attachments
	meta    map[session.ID]*meta
	lastAtt uint64

	findTimeout time.Duration // of a file search; zero: FindTimeout
}

// New creates the data directory and a Service over it.
func New(opts Options) (*Service, error) {
	if !filepath.IsAbs(opts.Dir) {
		return nil, errf(CodeInvalid, "the data directory must be an absolute path")
	}
	if opts.Emit == nil {
		return nil, errf(CodeInvalid, "no event emitter")
	}
	platform := opts.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	switch platform {
	case "linux", "android", "windows", "darwin":
	default:
		return nil, errf(CodeInvalid, "unsupported platform %q", platform)
	}
	dir := filepath.Clean(opts.Dir)
	if tui, err := config.Dir(); err == nil && dir == filepath.Clean(tui) {
		return nil, errf(CodeInvalid, "the data directory must not be sshdeck's own")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, wrap(CodeIO, err)
	}
	s := &Service{
		opts: opts, dir: dir, platform: platform,
		secrets:  sshclient.NewSecrets(),
		live:     newLiveness(opts.KeepAlive),
		warnings: []string{},
		meta:     map[session.ID]*meta{},
	}
	var err error
	if s.settings, err = loadSettings(s.settingsPath(), platform); err != nil {
		s.warnings = append(s.warnings, "settings.yaml: "+err.Error())
	}
	if _, err := loadKeyBook(s.keyBookPath()); err != nil {
		s.warnings = append(s.warnings, "keys.yaml: "+err.Error())
	}
	s.mgr = session.NewManager(session.Options{
		ReplayBytes: ReplayBytes, MaxChunk: MaxChunk, Secrets: s.secrets, OnLive: s.live.set,
	})
	return s, nil
}

// SetStatusBar tells the system whether its status bar icons must be dark.
// Only the page knows which theme it shows.
func (s *Service) SetStatusBar(darkIcons bool) error {
	if s.opts.StatusBar != nil {
		s.opts.StatusBar(darkIcons)
	}
	return nil
}

// Boot is what the page needs to start.
type Boot struct {
	Platform      string        `json:"platform"` // "linux" | "android" | "windows" | "darwin"
	Version       string        `json:"version"`
	Developer     string        `json:"developer"`
	ProjectURL    string        `json:"projectUrl"`
	Settings      Settings      `json:"settings"`
	Language      string        `json:"language"` // resolved
	Tree          Tree          `json:"tree"`
	Sessions      []SessionInfo `json:"sessions"` // ascending id
	LocalShell    bool          `json:"localShell"`
	CanPickFile   bool          `json:"canPickFile"`
	CanPickFolder bool          `json:"canPickFolder"`
	CanUpdate     bool          `json:"canUpdate"`   // Options.Update != nil
	ImportOffer   string        `json:"importOffer"` // path that ImportSessions would read, or ""
	Warnings      []string      `json:"warnings"`
	Defaults      Settings      `json:"defaults"` // DefaultSettings of the platform
}

// Boot applies the language for the page's locale and returns a snapshot.
func (s *Service) Boot(locale string) (Boot, error) {
	settings := s.currentSettings()
	s.mu.Lock()
	warnings := append([]string{}, s.warnings...)
	s.mu.Unlock()
	lang := applyLanguage(settings.Language, locale)
	s.tellLanguage(lang)
	tree, err := s.Tree()
	if err != nil {
		return Boot{}, err
	}
	sessions, err := s.Sessions()
	if err != nil {
		return Boot{}, err
	}
	return Boot{
		Platform: s.platform, Version: Version, Developer: Developer, ProjectURL: ProjectURL,
		Settings: settings, Language: lang, Tree: tree, Sessions: sessions,
		LocalShell:    localshell.Supported(),
		CanPickFile:   s.opts.PickFile != nil,
		CanPickFolder: s.opts.PickFolder != nil,
		CanUpdate:     s.opts.Update != nil,
		ImportOffer:   s.importOffer(),
		Warnings:      warnings,
		Defaults:      DefaultSettings(s.platform),
	}, nil
}

// OpenProject opens ProjectURL in the system browser.
func (s *Service) OpenProject() error {
	if s.opts.OpenURL == nil {
		return errf(CodeUnsupported, "no browser to open the address with")
	}
	if err := s.opts.OpenURL(ProjectURL); err != nil {
		return wrap(CodeIO, err)
	}
	return nil
}

// tellLanguage is called with no lock held: the program may call back.
func (s *Service) tellLanguage(lang string) {
	if s.opts.OnLanguage != nil {
		s.opts.OnLanguage(lang)
	}
}

// ServiceShutdown ends every session. It is safe to call more than once.
func (s *Service) ServiceShutdown() error {
	s.sessMu.Lock()
	for _, m := range s.meta {
		m.stopFind()
		m.retire() // releases an observer that waits for the page
	}
	clear(s.meta)
	s.sessMu.Unlock()
	s.mgr.Shutdown()
	s.live.close()
	s.setPending(nil)
	return s.CancelKeyFile()
}
