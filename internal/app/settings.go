package app

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/i18n"
)

// Settings are the app's own options (settings.yaml).
type Settings struct {
	Language          string   `yaml:"language" json:"language"`              // "auto" | "en" | "uk"
	Theme             string   `yaml:"theme" json:"theme"`                    // "auto" | "latte" | "frappe" | "macchiato" | "mocha"
	FontSize          int      `yaml:"font_size" json:"fontSize"`             // 8..32
	Scrollback        int      `yaml:"scrollback" json:"scrollback"`          // 100..100000
	ConnectTimeout    int      `yaml:"connect_timeout" json:"connectTimeout"` // seconds, 1..300
	Keepalive         int      `yaml:"keepalive" json:"keepalive"`            // seconds, 0..3600; 0 = off
	UseAgent          bool     `yaml:"use_agent" json:"useAgent"`
	RememberPasswords bool     `yaml:"remember_passwords" json:"rememberPasswords"`
	Identities        []string `yaml:"identities" json:"identities"`  // at most 32, each non-empty
	Shell             string   `yaml:"shell" json:"shell"`            // the local shell: "auto" | "bash" | "zsh" | "sh"
	FontFamily        string   `yaml:"font_family" json:"fontFamily"` // of the terminal; "" is the built-in list
	// The session list of the desktop layout.
	SidebarWidth     int  `yaml:"sidebar_width" json:"sidebarWidth"` // 0 = default
	SidebarCollapsed bool `yaml:"sidebar_collapsed" json:"sidebarCollapsed"`
	// The keys of the terminal.
	Hotkeys   map[string]string `yaml:"hotkeys" json:"hotkeys"`      // action → combination
	WheelZoom bool              `yaml:"wheel_zoom" json:"wheelZoom"` // Ctrl+wheel changes the font size
	// CheckUpdates looks for a newer release once at start.
	CheckUpdates bool `yaml:"check_updates" json:"checkUpdates"`
	// ProgramClipboard lets a program in a terminal copy to the clipboard.
	ProgramClipboard bool `yaml:"program_clipboard" json:"programClipboard"`
	// Editor opens the found files; "" is the one of their machine.
	Editor string `yaml:"editor" json:"editor"`
}

// clone returns s with its own slice and map.
func (s Settings) clone() Settings {
	s.Identities = append([]string{}, s.Identities...)
	s.Hotkeys = maps.Clone(s.Hotkeys)
	return s
}

// The widths of the session list that can be stored, in pixels. The page
// applies the limit of its window.
const (
	SidebarMinWidth = 200
	SidebarMaxWidth = 4096
)

// SettingsState is the result of SaveSettings.
type SettingsState struct {
	Settings Settings `json:"settings"`
	Language string   `json:"language"` // resolved: "en" | "uk"
}

const maxIdentities = 32

// MaxFontFamily is the longest font family name accepted, in characters.
const MaxFontFamily = 64

// validFontFamily is an allow-list: the name ends up in CSS. It need not be
// installed here, a backup may bring it from another device.
func validFontFamily(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > MaxFontFamily || name != strings.Trim(name, " ") {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" -_.+()", r)
	})
}

// DefaultSettings returns the built-in settings of a platform.
func DefaultSettings(platform string) Settings {
	s := Settings{
		Language: "auto", Theme: "auto", FontSize: 14, Scrollback: 5000,
		ConnectTimeout: 15, Keepalive: 30, RememberPasswords: true,
		Identities: []string{}, Shell: "auto",
		Hotkeys: DefaultHotkeys(), WheelZoom: true, CheckUpdates: true, ProgramClipboard: true,
	}
	if platform != "android" {
		s.UseAgent = true
		s.Identities = []string{"~/.ssh/id_ed25519", "~/.ssh/id_ecdsa", "~/.ssh/id_rsa"}
	}
	return s
}

// validated checks s and returns it with the identities trimmed.
func (s Settings) validated() (Settings, error) {
	if !slices.Contains([]string{"auto", "en", "uk"}, s.Language) {
		return s, invalidField("language", "use auto, en or uk")
	}
	if !slices.Contains([]string{"auto", "latte", "frappe", "macchiato", "mocha"}, s.Theme) {
		return s, invalidField("theme", "use auto, latte, frappe, macchiato or mocha")
	}
	if !slices.Contains([]string{"auto", "bash", "zsh", "sh"}, s.Shell) {
		return s, invalidField("shell", "use auto, bash, zsh or sh")
	}
	if s.FontFamily != "" && !validFontFamily(s.FontFamily) {
		return s, invalidField("fontFamily", "use letters, digits, spaces and - _ . + ( ), at most %d characters", MaxFontFamily)
	}
	if len(s.Editor) > 255 || strings.ContainsFunc(s.Editor, unsafeInQuotes) {
		return s, invalidField("editor", `at most 255 bytes, without control characters, ' \ and !`)
	}
	for _, r := range []struct {
		field         string
		value, lo, hi int
	}{
		{"fontSize", s.FontSize, 8, 32},
		{"scrollback", s.Scrollback, 100, 100000},
		{"connectTimeout", s.ConnectTimeout, 1, 300},
		{"keepalive", s.Keepalive, 0, 3600},
	} {
		if r.value < r.lo || r.value > r.hi {
			return s, invalidField(r.field, "must be between %d and %d", r.lo, r.hi)
		}
	}
	if s.SidebarWidth != 0 && (s.SidebarWidth < SidebarMinWidth || s.SidebarWidth > SidebarMaxWidth) {
		return s, invalidField("sidebarWidth", "must be 0 or between %d and %d", SidebarMinWidth, SidebarMaxWidth)
	}
	if len(s.Identities) > maxIdentities {
		return s, invalidField("identities", "at most %d entries", maxIdentities)
	}
	identities := make([]string, len(s.Identities))
	for i, id := range s.Identities {
		if identities[i] = strings.TrimSpace(id); identities[i] == "" {
			return s, invalidField("identities", "an entry is empty")
		}
	}
	s.Identities = identities
	hotkeys, err := validHotkeys(s.Hotkeys)
	if err != nil {
		return s, err
	}
	s.Hotkeys = hotkeys
	return s, nil
}

// loadSettings reads path over the defaults. On any problem the defaults are
// returned together with the error, and the file is left alone. Unusable
// hotkeys are a problem of their own: only they are replaced.
func loadSettings(path, platform string) (Settings, error) {
	defaults := DefaultSettings(platform)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	s := DefaultSettings(platform)
	s.Hotkeys = nil // the file's own, not merged into the defaults
	if err := yaml.Unmarshal(data, &s); err != nil {
		return defaults, err
	}
	hotkeys, unusable := readHotkeys(s.Hotkeys)
	s.Hotkeys = hotkeys
	if s, err = s.validated(); err != nil {
		return defaults, err
	}
	return s, unusable
}

// storeSettings writes and adopts s. s.mu is held.
func (s *Service) storeSettings(v Settings) error {
	data, err := yaml.Marshal(v)
	if err == nil {
		err = writeFile(s.settingsPath(), data, 0o600)
	}
	if err != nil {
		return wrap(CodeIO, err)
	}
	s.settings, s.warnings = v, []string{}
	return nil
}

func (s *Service) currentSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.clone()
}

// coreSettings is the form the core takes, built for every Spec.
func (s *Service) coreSettings() config.Settings {
	v := s.currentSettings()
	return config.Settings{
		Term:              "xterm-256color",
		ConnectTimeout:    config.Duration(time.Duration(v.ConnectTimeout) * time.Second),
		Keepalive:         config.Duration(time.Duration(v.Keepalive) * time.Second),
		KnownHosts:        s.knownHostsPath(),
		UseAgent:          v.UseAgent,
		Identities:        v.Identities,
		RememberPasswords: v.RememberPasswords,
	}
}

// applyLanguage resolves the language setting against the page's locale and
// sets it for the core's messages.
func applyLanguage(setting, locale string) string {
	lang := setting
	if lang != "en" && lang != "uk" {
		lang = "en"
		if strings.HasPrefix(strings.ToLower(locale), "uk") {
			lang = "uk"
		}
	}
	i18n.Set(i18n.Lang(lang))
	return lang
}

// SaveSettings validates and writes the settings and applies the language.
// Open connections are not touched.
func (s *Service) SaveSettings(v Settings, locale string) (SettingsState, error) {
	state, err := s.saveSettings(v, locale)
	if err == nil {
		s.tellLanguage(state.Language)
	}
	return state, err
}

func (s *Service) saveSettings(v Settings, locale string) (SettingsState, error) {
	v, err := v.validated()
	if err != nil {
		return SettingsState{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.storeSettings(v); err != nil {
		return SettingsState{}, err
	}
	if !v.RememberPasswords {
		s.secrets.Clear()
	}
	return SettingsState{Settings: v.clone(), Language: applyLanguage(v.Language, locale)}, nil
}

// SetSidebar stores the width and the collapsed state of the session list and
// returns the settings. Nothing else changes.
func (s *Service) SetSidebar(width int, collapsed bool) (Settings, error) {
	return s.changeSettings(func(v *Settings) { v.SidebarWidth, v.SidebarCollapsed = width, collapsed })
}

// SetFontSize stores the terminal font size and returns the settings. Nothing
// else changes.
func (s *Service) SetFontSize(size int) (Settings, error) {
	return s.changeSettings(func(v *Settings) { v.FontSize = size })
}

// changeSettings applies change to the stored settings under one lock.
func (s *Service) changeSettings(change func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.settings
	change(&v)
	v, err := v.validated()
	if err != nil {
		return Settings{}, err
	}
	if err := s.storeSettings(v); err != nil {
		return Settings{}, err
	}
	return v.clone(), nil
}

// ForgetSecrets drops the passwords and keys remembered in memory.
func (s *Service) ForgetSecrets() error {
	s.secrets.Clear()
	return nil
}
