package app_test

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func TestDefaultSettings(t *testing.T) {
	t.Parallel()
	want := app.Settings{Language: "auto", Theme: "auto", FontSize: 14, Scrollback: 5000, ConnectTimeout: 15,
		Keepalive: 30, UseAgent: true, RememberPasswords: true, Shell: "auto",
		Identities: []string{"~/.ssh/id_ed25519", "~/.ssh/id_ecdsa", "~/.ssh/id_rsa"}}
	if got := app.DefaultSettings("linux"); !reflect.DeepEqual(got, want) {
		t.Errorf("linux = %+v", got)
	}
	want.UseAgent, want.Identities = false, []string{}
	got := app.DefaultSettings("android")
	if len(got.Identities) != 0 || got.Identities == nil {
		t.Errorf("android identities = %#v, want an empty non-nil slice", got.Identities)
	}
	got.Identities = want.Identities
	if !reflect.DeepEqual(got, want) {
		t.Errorf("android = %+v", got)
	}
}

func TestBootSnapshot(t *testing.T) {
	t.Parallel()
	for _, platform := range []string{"linux", "android"} {
		t.Run(platform, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, func(o *app.Options) { o.Platform = platform })
			b := must(f.svc.Boot("en-US"))(t)
			if b.Platform != platform || b.Version != app.Version || b.Language != "en" {
				t.Errorf("Boot = %+v", b)
			}
			if !reflect.DeepEqual(b.Settings, app.DefaultSettings(platform)) {
				t.Errorf("settings = %+v", b.Settings)
			}
			if b.CanPickFile || b.ImportOffer != "" || b.Tree.Error != "" {
				t.Errorf("Boot = %+v", b)
			}
			raw, err := json.Marshal(b)
			check(t, err)
			for _, s := range []string{`"sessions":[]`, `"warnings":[]`, `"folders":[]`, `"path":[]`, `"localShell":`, `"canPickFile":false`, `"importOffer":""`} {
				if !strings.Contains(string(raw), s) {
					t.Errorf("Boot JSON lacks %s: %s", s, raw)
				}
			}
			// LocalShell follows the machine the test runs on (the core decides).
			if !b.LocalShell {
				t.Error("localShell = false on Linux")
			}
		})
	}
}

func TestSaveSettingsPersists(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := app.DefaultSettings("linux")
	s.Theme, s.FontSize, s.Scrollback, s.Keepalive, s.ConnectTimeout = "latte", 18, 100, 0, 300
	s.RememberPasswords, s.UseAgent = false, false
	s.Identities = []string{"  /k/one  ", "~/two"}
	st := must(f.svc.SaveSettings(s, "en"))(t)
	s.Identities = []string{"/k/one", "~/two"}
	if !reflect.DeepEqual(st.Settings, s) || st.Language != "en" {
		t.Errorf("SaveSettings = %+v", st)
	}
	wantMode(t, f.path("settings.yaml"), 0o600)
	yaml := string(read(t, f.path("settings.yaml")))
	for _, key := range []string{"font_size: 18", "connect_timeout: 300", "remember_passwords: false", "use_agent: false"} {
		if !strings.Contains(yaml, key) {
			t.Errorf("settings.yaml lacks %q:\n%s", key, yaml)
		}
	}
	again := newFixtureIn(t, f.dir)
	b := must(again.svc.Boot("en"))(t)
	if !reflect.DeepEqual(b.Settings, s) || len(b.Warnings) != 0 {
		t.Errorf("reloaded = %+v warnings %v", b.Settings, b.Warnings)
	}
}

func TestSaveSettingsValidation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, c := range []struct {
		field string
		mod   func(*app.Settings)
	}{
		{"language", func(s *app.Settings) { s.Language = "de" }},
		{"theme", func(s *app.Settings) { s.Theme = "terminal" }},
		{"fontSize", func(s *app.Settings) { s.FontSize = 7 }},
		{"fontSize", func(s *app.Settings) { s.FontSize = 33 }},
		{"scrollback", func(s *app.Settings) { s.Scrollback = 99 }},
		{"scrollback", func(s *app.Settings) { s.Scrollback = 100001 }},
		{"connectTimeout", func(s *app.Settings) { s.ConnectTimeout = 0 }},
		{"connectTimeout", func(s *app.Settings) { s.ConnectTimeout = 301 }},
		{"keepalive", func(s *app.Settings) { s.Keepalive = -1 }},
		{"keepalive", func(s *app.Settings) { s.Keepalive = 3601 }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = strings.Repeat("a", app.MaxFontFamily+1) }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = " Hack" }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = "Hack " }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = `a"b` }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = "a'b" }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = "a;b" }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = "a,b" }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = `a\b` }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = "a}b{" }},
		{"fontFamily", func(s *app.Settings) { s.FontFamily = "a\nb" }},
		{"identities", func(s *app.Settings) { s.Identities = []string{"a", "   "} }},
		{"identities", func(s *app.Settings) { s.Identities = strings.Split(strings.Repeat("k,", 32)+"k", ",") }},
	} {
		s := app.DefaultSettings("linux")
		c.mod(&s)
		_, err := f.svc.SaveSettings(s, "en")
		wantCode(t, err, app.CodeInvalid)
		if !strings.Contains(err.Error(), "] "+c.field+": ") {
			t.Errorf("%s: message %q does not name the field", c.field, err)
		}
	}
	if _, err := os.Stat(f.path("settings.yaml")); !os.IsNotExist(err) {
		t.Error("an invalid SaveSettings wrote settings.yaml")
	}
	// the boundaries themselves are valid
	s := app.DefaultSettings("linux")
	s.FontSize, s.Scrollback, s.ConnectTimeout, s.Keepalive = 8, 100000, 1, 3600
	s.Identities = strings.Split(strings.Repeat("k,", 31)+"k", ",")
	must(f.svc.SaveSettings(s, "en"))(t)
}

func TestSettingsFileOverridesDefaults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir+"/settings.yaml", "font_size: 20\n")
	f := newFixtureIn(t, dir)
	b := must(f.svc.Boot("en"))(t)
	want := app.DefaultSettings("linux")
	want.FontSize = 20
	if !reflect.DeepEqual(b.Settings, want) || len(b.Warnings) != 0 {
		t.Errorf("settings = %+v, warnings %v", b.Settings, b.Warnings)
	}
}

func TestBrokenSettingsFileIsKept(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{"unparsable": "font_size: [", "invalid": "font_size: 99\n", "invalid font": "font_family: 'a;} body{'\n"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, dir+"/settings.yaml", content)
			f := newFixtureIn(t, dir)
			b := must(f.svc.Boot("en"))(t)
			if !reflect.DeepEqual(b.Settings, app.DefaultSettings("linux")) {
				t.Errorf("settings = %+v", b.Settings)
			}
			if len(b.Warnings) != 1 || !strings.HasPrefix(b.Warnings[0], "settings.yaml: ") {
				t.Errorf("warnings = %q", b.Warnings)
			}
			if string(read(t, dir+"/settings.yaml")) != content {
				t.Error("the file was changed")
			}
		})
	}
}

// english restores the process-wide language. Boot("en") would not: an
// explicit "uk" setting wins over the locale.
func (f *fixture) english() {
	f.t.Helper()
	must(f.svc.SaveSettings(app.DefaultSettings("linux"), "en"))(f.t)
}

// Not parallel: the language is process-wide.
func TestLanguageResolution(t *testing.T) {
	f := newFixture(t)
	defer f.english()
	for _, c := range []struct{ setting, locale, want string }{
		{"auto", "uk-UA", "uk"}, {"auto", "UK", "uk"}, {"auto", "en-GB", "en"}, {"auto", "", "en"}, {"auto", "de", "en"},
		{"en", "uk-UA", "en"}, {"uk", "en-US", "uk"},
	} {
		s := app.DefaultSettings("linux")
		s.Language = c.setting
		st := must(f.svc.SaveSettings(s, c.locale))(t)
		b := must(f.svc.Boot(c.locale))(t)
		if st.Language != c.want || b.Language != c.want {
			t.Errorf("language %q locale %q: save %q boot %q, want %q", c.setting, c.locale, st.Language, b.Language, c.want)
		}
	}
}

// Not parallel: the language is process-wide.
func TestUkrainianCoreMessages(t *testing.T) {
	ka := &fakeKeepAlive{}
	f := newFixture(t, func(o *app.Options) { o.KeepAlive = ka })
	defer f.english()
	s := app.DefaultSettings("linux")
	s.Language = "uk"
	must(f.svc.SaveSettings(s, "en"))(t)
	id := f.add("uk-host", newServer(t, nil))
	info := f.connect(id)
	att := f.attach(info.ID, 0).Att
	_, prompts := f.drive(info.ID, att, "connected", stdAnswer)
	if len(prompts) != 2 || !strings.Contains(prompts[0].Text, "Справжність хоста") || prompts[0].Kind != "hostkey" ||
		!strings.Contains(prompts[1].Text, "Пароль для demo@") || prompts[1].Kind != "secret" {
		t.Errorf("prompts = %+v", prompts)
	}
	if starts := ka.startList(); len(starts) != 1 || starts[0] != [2]string{"sshdeck", "Активні SSH-сесії"} {
		t.Errorf("keep-alive starts = %q", starts)
	}
}

func TestSetStatusBar(t *testing.T) {
	t.Parallel()
	var got []bool
	f := newFixture(t, func(o *app.Options) { o.StatusBar = func(darkIcons bool) { got = append(got, darkIcons) } })
	check(t, f.svc.SetStatusBar(true))
	check(t, f.svc.SetStatusBar(false))
	if !slices.Equal(got, []bool{true, false}) {
		t.Errorf("Options.StatusBar got %v", got)
	}
	check(t, newFixture(t).svc.SetStatusBar(true)) // none set
}

func TestShellSetting(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(o *app.Options) { o.Platform = "android" })
	s := app.DefaultSettings("android")
	for _, shell := range []string{"bash", "zsh", "sh", "auto"} {
		s.Shell = shell
		if got := must(f.svc.SaveSettings(s, "en"))(t).Settings.Shell; got != shell {
			t.Errorf("shell = %q, want %q", got, shell)
		}
	}
	for _, bad := range []string{"", "fish", "/bin/bash", "bash -c id"} {
		s.Shell = bad
		_, err := f.svc.SaveSettings(s, "en")
		wantCode(t, err, app.CodeInvalid)
		if !strings.Contains(err.Error(), "shell:") {
			t.Errorf("%q: %v", bad, err)
		}
	}

	dir := t.TempDir()
	write(t, dir+"/settings.yaml", "font_size: 20\n") // written by an earlier version
	b := must(newFixtureIn(t, dir).svc.Boot("en"))(t)
	if b.Settings.Shell != "auto" || b.Settings.FontSize != 20 || len(b.Warnings) != 0 {
		t.Errorf("settings = %+v warnings %v", b.Settings, b.Warnings)
	}
}

func TestFontFamilySetting(t *testing.T) {
	t.Parallel()
	if app.MaxFontFamily != 64 || app.DefaultSettings("linux").FontFamily != "" || app.DefaultSettings("android").FontFamily != "" {
		t.Errorf("MaxFontFamily = %d; the default font is the empty string", app.MaxFontFamily)
	}
	f := newFixture(t)
	for _, name := range []string{"Hack", "JetBrainsMono Nerd Font", "M+ 1mn", "Terminus (TTF)", "Source_Code-Pro 2.0",
		"Моноширинний", strings.Repeat("ї", 64), ""} {
		s := app.DefaultSettings("linux")
		s.FontFamily = name
		got, err := f.svc.SaveSettings(s, "en")
		if err != nil || got.Settings.FontFamily != name {
			t.Errorf("%q: saved %q, %v", name, got.Settings.FontFamily, err)
			continue
		}
		b := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t)
		if b.Settings.FontFamily != name || len(b.Warnings) != 0 {
			t.Errorf("%q: reloaded %q, warnings %v", name, b.Settings.FontFamily, b.Warnings)
		}
	}

	dir := t.TempDir()
	write(t, dir+"/settings.yaml", "font_size: 20\n") // written by an earlier version
	b := must(newFixtureIn(t, dir).svc.Boot("en"))(t)
	if b.Settings.FontFamily != "" || b.Settings.FontSize != 20 || len(b.Warnings) != 0 {
		t.Errorf("settings = %+v warnings %v", b.Settings, b.Warnings)
	}
}

// Not parallel: sets PATH and HOME.
func TestOpenLocalWithAChosenShell(t *testing.T) {
	bin := t.TempDir()
	check(t, os.WriteFile(bin+"/bash", []byte("#!/bin/sh\necho fake-bash-marker\nread line\n"), 0o700))
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	f := newFixture(t)
	s := app.DefaultSettings("linux")
	s.Shell = "zsh"
	must(f.svc.SaveSettings(s, "en"))(t)
	_, err := f.svc.OpenLocal()
	wantCode(t, err, app.CodeNotFound)
	if !strings.Contains(err.Error(), "zsh") {
		t.Errorf("error = %v", err)
	}
	if all := must(f.svc.Sessions())(t); len(all) != 0 {
		t.Errorf("sessions = %+v", all)
	}

	s.Shell = "bash"
	must(f.svc.SaveSettings(s, "en"))(t)
	info := must(f.svc.OpenLocal())(t)
	if info.Route != "local: bash" || info.Kind != "local" || info.Name != "local" {
		t.Errorf("OpenLocal = %+v", info)
	}
	res := f.attach(info.ID, 0)
	f.waitOutput(info.ID, res.Att, "fake-bash-marker")

	// an open tab keeps its shell
	s.Shell = "auto"
	must(f.svc.SaveSettings(s, "en"))(t)
	must(f.svc.Disconnect(info.ID))(t)
	if r := must(f.svc.Reconnect(info.ID))(t); r.Route != "local: bash" {
		t.Errorf("route after reconnect = %q", r.Route)
	}
}
