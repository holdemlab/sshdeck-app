package app_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

var (
	flavours    = []string{"latte", "frappe", "macchiato", "mocha"}
	tokenNames  = strings.Fields("bgPrimary bgSecondary surface textPrimary textMuted accent border success warning error")
	colourNames = strings.Fields("background foreground cursor cursor_text_color selection_background " +
		"selection_foreground url_color color0 color1 color2 color3 color4 color5 color6 color7 color8 color9 " +
		"color10 color11 color12 color13 color14 color15")
)

// colourSet gives every key a colour of its own.
func colourSet(keys []string) map[string]string {
	out := map[string]string{}
	for i, k := range keys {
		out[k] = fmt.Sprintf("#1a2b%02x", i)
	}
	return out
}

func appTheme(id string) app.AppTheme {
	return app.AppTheme{ID: id, Name: "Моя тема", Base: "latte", Tokens: colourSet(tokenNames)}
}

func termScheme(id string) app.TermScheme {
	return app.TermScheme{ID: id, Name: "My <scheme>", Category: "light", Colors: colourSet(colourNames)}
}

// ownLooks are settings that use one custom theme and one custom scheme.
func ownLooks() app.Settings {
	s := app.DefaultSettings("linux")
	s.CustomThemes = []app.AppTheme{appTheme("user-1")}
	s.CustomSchemes = []app.TermScheme{termScheme("user-2")}
	s.Theme, s.TerminalScheme = "user-1", "user-2"
	s.RecentSchemes = []string{"user-2", "adventure-time"}
	return s
}

func TestLookDefaults(t *testing.T) {
	t.Parallel()
	if app.MaxCustomThemes != 32 || app.MaxCustomSchemes != 64 || app.MaxLookName != 40 || app.MaxRecentSchemes != 10 {
		t.Errorf("limits %d %d %d %d", app.MaxCustomThemes, app.MaxCustomSchemes, app.MaxLookName, app.MaxRecentSchemes)
	}
	for _, platform := range []string{"linux", "android"} {
		raw, err := json.Marshal(app.DefaultSettings(platform))
		check(t, err)
		for _, want := range []string{`"terminalScheme":"auto"`, `"recentSchemes":[]`, `"customThemes":[]`, `"customSchemes":[]`} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s: JSON lacks %s: %s", platform, want, raw)
			}
		}
	}
	// nil lists come back empty
	s := app.DefaultSettings("linux")
	s.RecentSchemes, s.CustomThemes, s.CustomSchemes = nil, nil, nil
	got := must(newFixture(t).svc.SaveSettings(s, "en"))(t).Settings
	if !reflect.DeepEqual(got, app.DefaultSettings("linux")) {
		t.Errorf("saved = %+v", got)
	}
}

func TestCustomLooksPersist(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	want := ownLooks()
	if got := must(f.svc.SaveSettings(want, "en"))(t).Settings; !reflect.DeepEqual(got, want) {
		t.Errorf("SaveSettings = %+v", got)
	}
	wantMode(t, f.path("settings.yaml"), 0o600)
	yaml := string(read(t, f.path("settings.yaml")))
	for _, key := range []string{"terminal_scheme: user-2", "recent_schemes:", "custom_themes:", "custom_schemes:"} {
		if !strings.Contains(yaml, key) {
			t.Errorf("settings.yaml lacks %q:\n%s", key, yaml)
		}
	}
	b := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t)
	if !reflect.DeepEqual(b.Settings, want) || len(b.Warnings) != 0 {
		t.Errorf("reloaded = %+v, warnings %v", b.Settings, b.Warnings)
	}
}

// Red if a returned value shares a slice or a map with the stored settings.
func TestCustomLooksAreCopied(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	spoil := func(s app.Settings) {
		s.RecentSchemes[0] = "changed"
		s.CustomThemes[0].Name, s.CustomThemes[0].Tokens["accent"] = "changed", "changed"
		s.CustomSchemes[0].Name, s.CustomSchemes[0].Colors["background"] = "changed", "changed"
	}
	spoil(must(f.svc.SaveSettings(ownLooks(), "en"))(t).Settings)
	spoil(must(f.svc.Boot("en"))(t).Settings)
	spoil(must(f.svc.SetFontSize(14))(t))
	if got := must(f.svc.Boot("en"))(t).Settings; !reflect.DeepEqual(got, ownLooks()) {
		t.Errorf("Boot = %+v", got)
	}
}

func TestCustomLooksRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	type mod = func(*app.Settings)
	themeID := func(id string) mod {
		return func(s *app.Settings) { s.CustomThemes[0].ID, s.Theme = id, "auto" }
	}
	themeName := func(n string) mod { return func(s *app.Settings) { s.CustomThemes[0].Name = n } }
	schemeName := func(n string) mod { return func(s *app.Settings) { s.CustomSchemes[0].Name = n } }
	token := func(v string) mod { return func(s *app.Settings) { s.CustomThemes[0].Tokens["accent"] = v } }
	colour := func(v string) mod { return func(s *app.Settings) { s.CustomSchemes[0].Colors["color15"] = v } }
	scheme := func(id string) mod { return func(s *app.Settings) { s.TerminalScheme = id } }
	type refusal struct {
		field, name string
		mod         mod
	}
	cases := []refusal{
		{"customThemes", "33 themes", func(s *app.Settings) {
			for i := 2; i <= 33; i++ {
				s.CustomThemes = append(s.CustomThemes, appTheme(fmt.Sprintf("user-%d", i)))
			}
		}},
		{"customThemes", "repeated id", func(s *app.Settings) { s.CustomThemes = append(s.CustomThemes, appTheme("user-1")) }},
		{"customThemes", "base auto", func(s *app.Settings) { s.CustomThemes[0].Base = "auto" }},
		{"customThemes", "missing token", func(s *app.Settings) { delete(s.CustomThemes[0].Tokens, "error") }},
		{"customThemes", "extra token", func(s *app.Settings) { s.CustomThemes[0].Tokens["more"] = "#000000" }},
		{"customThemes", "token replaced", func(s *app.Settings) {
			delete(s.CustomThemes[0].Tokens, "error")
			s.CustomThemes[0].Tokens["Error"] = "#000000"
		}},
		{"customThemes", "no tokens", func(s *app.Settings) { s.CustomThemes[0].Tokens = nil }},
		{"customSchemes", "65 schemes", func(s *app.Settings) {
			for i := 3; i <= 67; i++ {
				s.CustomSchemes = append(s.CustomSchemes, termScheme(fmt.Sprintf("user-%d", i)))
			}
		}},
		{"customSchemes", "repeated id", func(s *app.Settings) { s.CustomSchemes = append(s.CustomSchemes, termScheme("user-2")) }},
		{"customSchemes", "bad id", func(s *app.Settings) { s.CustomSchemes[0].ID, s.TerminalScheme = "mine", "auto" }},
		{"customSchemes", "category", func(s *app.Settings) { s.CustomSchemes[0].Category = "dim" }},
		{"customSchemes", "missing colour", func(s *app.Settings) { delete(s.CustomSchemes[0].Colors, "url_color") }},
		{"customSchemes", "extra colour", func(s *app.Settings) { s.CustomSchemes[0].Colors["color16"] = "#000000" }},
		{"theme", "no such custom theme", func(s *app.Settings) { s.Theme = "user-2" }},
		{"terminalScheme", "not in the list", scheme("user-9")},
		{"terminalScheme", "empty", scheme("")},
		{"terminalScheme", "upper case", scheme("Dracula")},
		{"terminalScheme", "leading dash", scheme("-x")},
		{"terminalScheme", "markup", scheme(`a"><b`)},
		{"terminalScheme", "65 characters", scheme(strings.Repeat("a", 65))},
		{"recentSchemes", "11 entries", func(s *app.Settings) {
			s.RecentSchemes = strings.Fields("a0 a1 a2 a3 a4 a5 a6 a7 a8 a9 b0")
		}},
		{"recentSchemes", "bad entry", func(s *app.Settings) { s.RecentSchemes = []string{"dracula", "../x"} }},
		// the order of the checks
		{"customThemes", "themes before theme", func(s *app.Settings) { s.Theme, s.CustomThemes[0].Base = "plaid", "plaid" }},
		{"customSchemes", "schemes before theme", func(s *app.Settings) { s.Theme, s.CustomSchemes[0].Category = "plaid", "" }},
		{"terminalScheme", "scheme before recents", func(s *app.Settings) { s.TerminalScheme, s.RecentSchemes = "", []string{""} }},
	}
	for _, id := range []string{"", "1", "user-0", "user-01", "user-10000", "User-1", "user-1 "} {
		cases = append(cases, refusal{"customThemes", "id " + id, themeID(id)})
	}
	for _, name := range []string{"", strings.Repeat("ї", 41), "a\nb", "a\x00b", "a\x7fb", " a", "a "} {
		cases = append(cases, refusal{"customThemes", fmt.Sprintf("name %q", name), themeName(name)},
			refusal{"customSchemes", fmt.Sprintf("name %q", name), schemeName(name)})
	}
	for _, v := range []string{"", "#12345", "#1234567", "#fff", "red", "112233", "rgb(1,2,3)", "#11223g",
		"#112233;", "#112233}", "#112233\n"} {
		cases = append(cases, refusal{"customThemes", fmt.Sprintf("token %q", v), token(v)},
			refusal{"customSchemes", fmt.Sprintf("colour %q", v), colour(v)})
	}
	for _, c := range cases {
		s := ownLooks()
		c.mod(&s)
		_, err := f.svc.SaveSettings(s, "en")
		if app.CodeOf(err) != app.CodeInvalid || !strings.Contains(err.Error(), "] "+c.field+": ") {
			t.Errorf("%s (%s): %v", c.field, c.name, err)
		}
	}
	if _, err := os.Stat(f.path("settings.yaml")); !os.IsNotExist(err) {
		t.Error("a refused SaveSettings wrote settings.yaml")
	}
}

// The limits themselves are valid, as are the built-in ids the service does not
// know.
func TestCustomLooksAtTheLimits(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := app.DefaultSettings("linux")
	for i := range 32 {
		s.CustomThemes = append(s.CustomThemes, appTheme(fmt.Sprintf("user-%d", 9999-i)))
	}
	for i := range 64 {
		s.CustomSchemes = append(s.CustomSchemes, termScheme(fmt.Sprintf("user-%d", i+1)))
	}
	s.CustomThemes[0].Name, s.CustomSchemes[0].Name = strings.Repeat("ї", 40), "a"
	s.RecentSchemes = strings.Fields("a0 a1 a2 a3 a4 a5 a6 a7 a8 " + strings.Repeat("a", 64))
	for _, theme := range append([]string{"auto", "user-9999"}, flavours...) {
		s.Theme = theme
		if got := must(f.svc.SaveSettings(s, "en"))(t).Settings; !reflect.DeepEqual(got, s) {
			t.Errorf("theme %s: saved %+v", theme, got)
		}
	}
	for _, id := range []string{"auto", "user-64", "sshdeck-latte", "not-in-any-list", "0x96f"} {
		s.TerminalScheme = id
		if got := must(f.svc.SaveSettings(s, "en"))(t).Settings.TerminalScheme; got != id {
			t.Errorf("terminalScheme %q saved as %q", id, got)
		}
	}
}

func TestCustomLooksNormalised(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := ownLooks()
	lower, lowerToken := maps.Clone(s.CustomSchemes[0].Colors), maps.Clone(s.CustomThemes[0].Tokens)
	s.CustomSchemes[0].Colors["background"], s.CustomThemes[0].Tokens["accent"] = "#ABCDEF", "#FfAa00"
	lower["background"], lowerToken["accent"] = "#abcdef", "#ffaa00"
	s.RecentSchemes = strings.Fields("auto dracula user-2 dracula user-7 sshdeck-latte auto")
	got := must(f.svc.SaveSettings(s, "en"))(t).Settings
	if !maps.Equal(got.CustomSchemes[0].Colors, lower) || !maps.Equal(got.CustomThemes[0].Tokens, lowerToken) {
		t.Errorf("colours = %v %v", got.CustomSchemes[0].Colors, got.CustomThemes[0].Tokens)
	}
	if want := []string{"dracula", "user-2", "sshdeck-latte"}; !slices.Equal(got.RecentSchemes, want) {
		t.Errorf("recents = %v, want %v", got.RecentSchemes, want)
	}
	if again := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t).Settings; !reflect.DeepEqual(again, got) {
		t.Errorf("reloaded = %+v", again)
	}
}

// A file from before the colour schemes keeps the look of its terminal, and is
// not rewritten by being read.
func TestSchemeOfAnOlderSettingsFile(t *testing.T) {
	t.Parallel()
	mine := "custom_themes:\n- id: user-1\n  name: mine\n  base: mocha\n  tokens:\n"
	for _, token := range tokenNames {
		mine += "    " + token + ": '#102030'\n"
	}
	for name, c := range map[string]struct{ yaml, want string }{
		"auto":           {"theme: auto\n", "auto"},
		"no theme":       {"font_size: 20\n", "auto"},
		"latte":          {"theme: latte\n", "sshdeck-latte"},
		"frappe":         {"theme: frappe\n", "sshdeck-frappe"},
		"macchiato":      {"theme: macchiato\n", "sshdeck-macchiato"},
		"mocha":          {"theme: mocha\n", "sshdeck-mocha"},
		"empty value":    {"theme: latte\nterminal_scheme: ''\n", "sshdeck-latte"},
		"a custom theme": {"theme: user-1\n" + mine, "auto"},
		"a value":        {"theme: latte\nterminal_scheme: dracula\n", "dracula"},
	} {
		dir := dirWith(t, map[string]string{"settings.yaml": c.yaml})
		b := must(newFixtureIn(t, dir).svc.Boot("en"))(t)
		if b.Settings.TerminalScheme != c.want || len(b.Warnings) != 0 {
			t.Errorf("%s: scheme %q, warnings %v", name, b.Settings.TerminalScheme, b.Warnings)
		}
		if b.Settings.RecentSchemes == nil || b.Settings.CustomThemes == nil || b.Settings.CustomSchemes == nil {
			t.Errorf("%s: a nil list: %+v", name, b.Settings)
		}
		if got := string(read(t, dir+"/settings.yaml")); got != c.yaml {
			t.Errorf("%s: the file was rewritten:\n%s", name, got)
		}
	}
}

// Red if a damaged theme, scheme or recent entry of the file takes another
// setting with it, goes without a warning or gets the file rewritten.
func TestDamagedLooksCostOnlyThemselves(t *testing.T) {
	t.Parallel()
	const marked = "#dead00" // written without quotes it is a YAML comment
	recents := strings.Fields("a0 a1 a2 a3 a4 a5 a6 a7 a8 a9 b0")
	unchanged := func(*app.Settings) {}
	noLooks := func(s *app.Settings) {
		s.Theme, s.TerminalScheme = "auto", "auto"
		s.CustomThemes, s.CustomSchemes = []app.AppTheme{}, []app.TermScheme{}
		s.RecentSchemes = []string{"adventure-time"}
	}
	cases := map[string]struct {
		damage func(*app.Settings)
		want   func(*app.Settings) // what is left of ownLooks
	}{
		"an unquoted scheme colour": {func(s *app.Settings) {
			c := termScheme("user-3")
			c.Colors["background"] = marked
			s.CustomSchemes = append(s.CustomSchemes, c)
		}, unchanged},
		"an unquoted theme colour": {func(s *app.Settings) {
			th := appTheme("user-3")
			th.Tokens["accent"] = marked
			s.CustomThemes = append(s.CustomThemes, th)
		}, unchanged},
		"the theme and the scheme in use are unreadable": {func(s *app.Settings) {
			s.CustomThemes[0].Tokens["accent"], s.CustomSchemes[0].Colors["background"] = marked, marked
		}, noLooks},
		"a repeated id": {func(s *app.Settings) {
			th, c := appTheme("user-1"), termScheme("user-2")
			th.Name, c.Name = "second", "second"
			s.CustomThemes, s.CustomSchemes = append(s.CustomThemes, th), append(s.CustomSchemes, c)
		}, unchanged},
		"a dangling theme and scheme": {
			func(s *app.Settings) { s.Theme, s.TerminalScheme = "user-7", "user-9" },
			func(s *app.Settings) { s.Theme, s.TerminalScheme = "auto", "auto" },
		},
		"a malformed scheme": {
			func(s *app.Settings) { s.TerminalScheme = "a b" },
			func(s *app.Settings) { s.TerminalScheme = "auto" },
		},
		"11 recents": {
			func(s *app.Settings) { s.RecentSchemes = recents },
			func(s *app.Settings) { s.RecentSchemes = recents[:10] },
		},
		"a malformed recent entry is dropped before the cut": {
			func(s *app.Settings) { s.RecentSchemes = append([]string{"../x"}, recents...) },
			func(s *app.Settings) { s.RecentSchemes = recents[:10] },
		},
		"a theme past the limit": {
			func(s *app.Settings) {
				for i := 2; i <= 33; i++ {
					s.CustomThemes = append(s.CustomThemes, appTheme(fmt.Sprintf("user-%d", i)))
				}
			},
			func(s *app.Settings) {
				for i := 2; i <= 32; i++ {
					s.CustomThemes = append(s.CustomThemes, appTheme(fmt.Sprintf("user-%d", i)))
				}
			},
		},
	}
	load := func(t *testing.T, content string) (app.Settings, []string) {
		t.Helper()
		dir := dirWith(t, map[string]string{"settings.yaml": content})
		b := must(newFixtureIn(t, dir).svc.Boot("en"))(t)
		if string(read(t, dir+"/settings.yaml")) != content {
			t.Error("the file was changed")
		}
		return b.Settings, b.Warnings
	}
	// a combination without a modifier is unusable
	const badKeys = "    paste: KeyV\n"
	_, keysOnly := load(t, "hotkeys:\n"+badKeys)
	for name, c := range cases {
		for _, withKeys := range []bool{false, true} {
			s, want := ownLooks(), ownLooks()
			s.FontSize, want.FontSize = 20, 20
			c.damage(&s)
			c.want(&want)
			raw, err := yaml.Marshal(s)
			check(t, err)
			content := regexp.MustCompile(`['"]`+marked+`['"]`).ReplaceAllString(string(raw), marked)
			if withKeys {
				content = strings.Replace(content, "hotkeys:\n", "hotkeys:\n"+badKeys, 1)
				content = regexp.MustCompile(`\n    paste: Ctrl[^\n]*`).ReplaceAllString(content, "")
			}
			got, warnings := load(t, content)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s (bad hotkeys %v): %+v", name, withKeys, got)
			}
			if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "settings.yaml: ") {
				t.Errorf("%s (bad hotkeys %v): warnings %q", name, withKeys, warnings)
				continue
			}
			// one warning names both problems
			if withKeys != strings.Contains(warnings[0], "hotkeys") || (withKeys && slices.Equal(warnings, keysOnly)) {
				t.Errorf("%s (bad hotkeys %v): warning %q", name, withKeys, warnings[0])
			}
		}
	}
}
