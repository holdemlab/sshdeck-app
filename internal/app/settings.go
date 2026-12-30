package app

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"regexp"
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
	// TerminalScheme colours the terminal, apart from Theme: "auto", a built-in
	// id of the page or the id of one of CustomSchemes.
	TerminalScheme string       `yaml:"terminal_scheme" json:"terminalScheme"`
	RecentSchemes  []string     `yaml:"recent_schemes" json:"recentSchemes"` // at most 10, the latest first
	CustomThemes   []AppTheme   `yaml:"custom_themes" json:"customThemes"`   // at most 32
	CustomSchemes  []TermScheme `yaml:"custom_schemes" json:"customSchemes"` // at most 64
}

// The limits of the user's own themes and colour schemes.
const (
	MaxCustomThemes  = 32
	MaxCustomSchemes = 64
	MaxLookName      = 40 // characters of a theme or scheme name
	MaxRecentSchemes = 10
)

// AppTheme is a theme of the interface made by the user.
type AppTheme struct {
	ID     string            `yaml:"id" json:"id"` // "user-1" … "user-9999"
	Name   string            `yaml:"name" json:"name"`
	Base   string            `yaml:"base" json:"base"`     // "latte" | "frappe" | "macchiato" | "mocha"
	Tokens map[string]string `yaml:"tokens" json:"tokens"` // exactly the ten tokens, "#rrggbb"
}

// TermScheme is a colour scheme of the terminal made by the user.
type TermScheme struct {
	ID       string            `yaml:"id" json:"id"`
	Name     string            `yaml:"name" json:"name"`
	Category string            `yaml:"category" json:"category"` // "dark" | "light"
	Colors   map[string]string `yaml:"colors" json:"colors"`     // exactly the 23 kitty keys, "#rrggbb"
}

var (
	flavours   = []string{"latte", "frappe", "macchiato", "mocha"}
	themeKeys  = strings.Fields("bgPrimary bgSecondary surface textPrimary textMuted accent border success warning error")
	schemeKeys = strings.Fields("background foreground cursor cursor_text_color selection_background " +
		"selection_foreground url_color color0 color1 color2 color3 color4 color5 color6 color7 color8 color9 " +
		"color10 color11 color12 color13 color14 color15")

	userID   = regexp.MustCompile(`^user-[1-9][0-9]{0,3}$`)
	schemeID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// clone returns s with its own slices and maps.
func (s Settings) clone() Settings {
	s.Identities = append([]string{}, s.Identities...)
	s.Hotkeys = maps.Clone(s.Hotkeys)
	s.RecentSchemes = append([]string{}, s.RecentSchemes...)
	s.CustomThemes = append([]AppTheme{}, s.CustomThemes...)
	for i := range s.CustomThemes {
		s.CustomThemes[i].Tokens = maps.Clone(s.CustomThemes[i].Tokens)
	}
	s.CustomSchemes = append([]TermScheme{}, s.CustomSchemes...)
	for i := range s.CustomSchemes {
		s.CustomSchemes[i].Colors = maps.Clone(s.CustomSchemes[i].Colors)
	}
	return s
}

// legacyScheme is the scheme of settings from before the schemes: the terminal
// took its colours from the theme.
func legacyScheme(theme string) string {
	if slices.Contains(flavours, theme) {
		return "sshdeck-" + theme
	}
	return "auto"
}

// validLook checks the id and the name of a custom theme or scheme; seen holds
// the ids of the usable ones before it.
func validLook(field, id, name string, seen map[string]bool) error {
	if !userID.MatchString(id) || seen[id] {
		return invalidField(field, "the ids are user-1 to user-9999, each used once")
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxLookName || name != strings.TrimSpace(name) ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return invalidField(field, "a name has 1 to %d characters and no space at either end", MaxLookName)
	}
	return nil
}

// lowerColors returns a lower-cased copy of colors, which must have exactly the
// keys, each "#rrggbb": the values end up in CSS.
func lowerColors(colors map[string]string, keys []string) (map[string]string, bool) {
	if len(colors) != len(keys) {
		return nil, false
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if !hexColor.MatchString(colors[k]) {
			return nil, false
		}
		out[k] = strings.ToLower(colors[k])
	}
	return out, true
}

// validTheme checks a custom theme, adds its id to seen and returns its tokens
// lower-cased.
func validTheme(t AppTheme, seen map[string]bool) (map[string]string, error) {
	if err := validLook("customThemes", t.ID, t.Name, seen); err != nil {
		return nil, err
	}
	tokens, ok := lowerColors(t.Tokens, themeKeys)
	if !ok || !slices.Contains(flavours, t.Base) {
		return nil, invalidField("customThemes", "a theme needs a base flavour and %d colours #rrggbb", len(themeKeys))
	}
	seen[t.ID] = true
	return tokens, nil
}

// validScheme is validTheme for a custom colour scheme.
func validScheme(c TermScheme, seen map[string]bool) (map[string]string, error) {
	if err := validLook("customSchemes", c.ID, c.Name, seen); err != nil {
		return nil, err
	}
	colors, ok := lowerColors(c.Colors, schemeKeys)
	if !ok || (c.Category != "dark" && c.Category != "light") {
		return nil, invalidField("customSchemes", "a scheme is dark or light and has %d colours #rrggbb", len(schemeKeys))
	}
	seen[c.ID] = true
	return colors, nil
}

// usableScheme: built-in ids are the page's business, only their form is
// checked; a user's own id must be one of schemes.
func usableScheme(id string, schemes map[string]bool) bool {
	return schemeID.MatchString(id) && (!strings.HasPrefix(id, "user-") || schemes[id])
}

// repairLooks drops or replaces what validLooks would refuse of a settings file,
// so that a damaged entry costs only itself. The error names what was touched.
func (s *Settings) repairLooks() error {
	var damaged []string
	themes, schemes := map[string]bool{}, map[string]bool{}
	keptThemes := []AppTheme{}
	for _, t := range s.CustomThemes {
		if _, err := validTheme(t, themes); err == nil && len(keptThemes) < MaxCustomThemes {
			keptThemes = append(keptThemes, t)
		}
	}
	if len(keptThemes) != len(s.CustomThemes) {
		damaged = append(damaged, "customThemes")
	}
	keptSchemes := []TermScheme{}
	for _, c := range s.CustomSchemes {
		if _, err := validScheme(c, schemes); err == nil && len(keptSchemes) < MaxCustomSchemes {
			keptSchemes = append(keptSchemes, c)
		}
	}
	if len(keptSchemes) != len(s.CustomSchemes) {
		damaged = append(damaged, "customSchemes")
	}
	s.CustomThemes, s.CustomSchemes = keptThemes, keptSchemes
	// An entry past the limit was seen but is not there.
	themes, schemes = map[string]bool{}, map[string]bool{}
	for _, t := range keptThemes {
		themes[t.ID] = true
	}
	for _, c := range keptSchemes {
		schemes[c.ID] = true
	}
	if strings.HasPrefix(s.Theme, "user-") && !themes[s.Theme] {
		s.Theme, damaged = "auto", append(damaged, "theme")
	}
	if !usableScheme(s.TerminalScheme, schemes) {
		s.TerminalScheme, damaged = "auto", append(damaged, "terminalScheme")
	}
	recent := slices.DeleteFunc(slices.Clone(s.RecentSchemes), func(id string) bool { return !schemeID.MatchString(id) })
	recent = recent[:min(len(recent), MaxRecentSchemes)]
	if len(recent) != len(s.RecentSchemes) {
		damaged = append(damaged, "recentSchemes")
	}
	s.RecentSchemes = recent
	if damaged == nil {
		return nil
	}
	return invalidField(strings.Join(damaged, ", "), "damaged values were dropped or replaced")
}

// validLooks checks the themes and schemes and returns s with them normalised.
func (s Settings) validLooks() (Settings, error) {
	s = s.clone() // the lists are changed below and are never nil
	if len(s.CustomThemes) > MaxCustomThemes {
		return s, invalidField("customThemes", "at most %d themes", MaxCustomThemes)
	}
	themes := map[string]bool{}
	for i, t := range s.CustomThemes {
		tokens, err := validTheme(t, themes)
		if err != nil {
			return s, err
		}
		s.CustomThemes[i].Tokens = tokens
	}
	if len(s.CustomSchemes) > MaxCustomSchemes {
		return s, invalidField("customSchemes", "at most %d schemes", MaxCustomSchemes)
	}
	schemes := map[string]bool{}
	for i, c := range s.CustomSchemes {
		colors, err := validScheme(c, schemes)
		if err != nil {
			return s, err
		}
		s.CustomSchemes[i].Colors = colors
	}
	if s.Theme != "auto" && !slices.Contains(flavours, s.Theme) && !themes[s.Theme] {
		return s, invalidField("theme", "use auto, latte, frappe, macchiato, mocha or a custom theme")
	}
	if !usableScheme(s.TerminalScheme, schemes) {
		return s, invalidField("terminalScheme", "not the id of a colour scheme")
	}
	if len(s.RecentSchemes) > MaxRecentSchemes {
		return s, invalidField("recentSchemes", "at most %d entries", MaxRecentSchemes)
	}
	recent := []string{}
	for _, id := range s.RecentSchemes {
		if !schemeID.MatchString(id) {
			return s, invalidField("recentSchemes", "not the id of a colour scheme")
		}
		if id != "auto" && !slices.Contains(recent, id) && (!strings.HasPrefix(id, "user-") || schemes[id]) {
			recent = append(recent, id)
		}
	}
	s.RecentSchemes = recent
	return s, nil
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
		TerminalScheme: "auto", RecentSchemes: []string{}, CustomThemes: []AppTheme{}, CustomSchemes: []TermScheme{},
	}
	if platform != "android" {
		s.UseAgent = true
		s.Identities = []string{"~/.ssh/id_ed25519", "~/.ssh/id_ecdsa", "~/.ssh/id_rsa"}
	}
	return s
}

// validated checks s and returns it normalised: the identities trimmed, the
// colours lower-cased, the recent schemes without repeats.
func (s Settings) validated() (Settings, error) {
	if !slices.Contains([]string{"auto", "en", "uk"}, s.Language) {
		return s, invalidField("language", "use auto, en or uk")
	}
	if !slices.Contains([]string{"auto", "bash", "zsh", "sh"}, s.Shell) {
		return s, invalidField("shell", "use auto, bash, zsh or sh")
	}
	s, err := s.validLooks()
	if err != nil {
		return s, err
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
// hotkeys and damaged looks are problems of their own: only they are replaced
// or dropped.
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
	s.Hotkeys = nil       // the file's own, not merged into the defaults
	s.TerminalScheme = "" // likewise: an older file has none
	if err := yaml.Unmarshal(data, &s); err != nil {
		return defaults, err
	}
	hotkeys, unusable := readHotkeys(s.Hotkeys)
	s.Hotkeys = hotkeys
	if s.TerminalScheme == "" {
		s.TerminalScheme = legacyScheme(s.Theme)
	}
	damaged := s.repairLooks()
	if s, err = s.validated(); err != nil {
		return defaults, err
	}
	return s, errors.Join(unusable, damaged)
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
