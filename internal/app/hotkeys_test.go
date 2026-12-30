package app_test

import (
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

var defaultHotkeys = map[string]string{
	"copy": "Ctrl+Shift+KeyC", "paste": "Ctrl+Shift+KeyV",
	"fontLarger": "Ctrl+PageUp", "fontSmaller": "Ctrl+PageDown", "find": "Ctrl+Shift+KeyF",
}

// functionKey is the letter the function keys start with, before their number.
const functionKey = "F"

// hotkeysWith is the defaults with some entries changed.
func hotkeysWith(changes map[string]string) map[string]string {
	m := maps.Clone(defaultHotkeys)
	maps.Copy(m, changes)
	return m
}

// Red if a default changes, if the wheel is off on a platform, or if a caller
// can change the defaults of the next one.
func TestDefaultHotkeys(t *testing.T) {
	t.Parallel()
	got := app.DefaultHotkeys()
	if !reflect.DeepEqual(got, defaultHotkeys) {
		t.Errorf("DefaultHotkeys = %v", got)
	}
	got["copy"] = "Alt+KeyA"
	for _, platform := range []string{"linux", "android"} {
		s := app.DefaultSettings(platform)
		if !s.WheelZoom || !reflect.DeepEqual(s.Hotkeys, defaultHotkeys) {
			t.Errorf("%s: wheel %v, hotkeys %v", platform, s.WheelZoom, s.Hotkeys)
		}
		f := newFixture(t, func(o *app.Options) { o.Platform = platform })
		b := must(f.svc.Boot("en"))(t)
		if !reflect.DeepEqual(b.Defaults, app.DefaultSettings(platform)) {
			t.Errorf("%s: Boot.Defaults = %+v", platform, b.Defaults)
		}
	}
}

// Red if a rule of the combinations accepts what it must refuse, or the other
// way round.
func TestHotkeyRules(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	save := func(m map[string]string) (app.SettingsState, error) {
		s := app.DefaultSettings("linux")
		s.Hotkeys = m
		return f.svc.SaveSettings(s, "en")
	}

	for _, combo := range []string{
		"Alt+KeyA", "Ctrl+Alt+Shift+KeyZ", "Ctrl+Digit0", "Alt+Digit9", functionKey + "1", "Shift+" + functionKey + "24", "Ctrl+" + functionKey + "12",
		"Ctrl+Home", "Ctrl+End", "Ctrl+Insert", "Ctrl+Delete", "Alt+ArrowUp", "Alt+ArrowDown", "Alt+ArrowLeft",
		"Alt+ArrowRight", "Ctrl+Minus", "Ctrl+Equal", "Ctrl+BracketLeft", "Ctrl+BracketRight", "Ctrl+Backslash",
		"Ctrl+Semicolon", "Ctrl+Quote", "Ctrl+Comma", "Ctrl+Period", "Ctrl+Slash", "Ctrl+Backquote",
		"Ctrl+NumpadAdd", "Ctrl+NumpadSubtract",
	} {
		state, err := save(hotkeysWith(map[string]string{"copy": combo}))
		if err != nil || state.Settings.Hotkeys["copy"] != combo {
			t.Errorf("%q: %v, %v", combo, state.Settings.Hotkeys, err)
		}
	}

	refused := func(m map[string]string, message string) {
		t.Helper()
		before := string(read(t, f.path("settings.yaml")))
		_, err := save(m)
		wantCode(t, err, app.CodeInvalid)
		if err != nil && !strings.Contains(err.Error(), message) {
			t.Errorf("%v: %v, want %q", m, err, message)
		}
		if string(read(t, f.path("settings.yaml"))) != before {
			t.Errorf("%v changed settings.yaml", m)
		}
	}
	refused(hotkeysWith(map[string]string{"quit": "Ctrl+KeyQ"}), `hotkeys: unknown action "quit"`)
	for _, combo := range []string{
		"Ctrl+", "Ctrl+c", "Ctrl+C", "Shift+Ctrl+KeyC", "Alt+Ctrl+KeyC", "Ctrl+Ctrl+KeyC", "Meta+KeyC",
		"Ctrl+Enter", "Ctrl+Tab", "Ctrl+Escape", "Ctrl+Space", "Ctrl+Backspace", "Ctrl+" + functionKey + "0", "Ctrl+" + functionKey + "25", "Ctrl+Digit10",
		"Ctrl+ControlLeft", "Ctrl+KeyC ",
	} {
		refused(hotkeysWith(map[string]string{"copy": combo}), `hotkeys: "`+combo+`" is not a key combination`)
	}
	for _, combo := range []string{"KeyA", "Shift+KeyA", "PageUp", "Shift+Insert"} {
		refused(hotkeysWith(map[string]string{"copy": combo}), `hotkeys: "`+combo+`" needs Ctrl or Alt`)
	}
	refused(hotkeysWith(map[string]string{"fontSmaller": "Ctrl+Shift+KeyV"}),
		`hotkeys: "Ctrl+Shift+KeyV" is used for both paste and fontSmaller`)
	// what is missing gets its default, or nothing where that is taken; an
	// unbound action needs no modifier and collides with no other
	for _, c := range []struct{ saved, want map[string]string }{
		{nil, defaultHotkeys},
		{map[string]string{}, defaultHotkeys},
		{map[string]string{"paste": "Alt+KeyV"}, hotkeysWith(map[string]string{"paste": "Alt+KeyV"})},
		{map[string]string{"copy": "Ctrl+PageUp"}, hotkeysWith(map[string]string{"copy": "Ctrl+PageUp", "fontLarger": ""})},
		{map[string]string{"copy": "Ctrl+Shift+KeyF"}, hotkeysWith(map[string]string{"copy": "Ctrl+Shift+KeyF", "find": ""})},
		{hotkeysWith(map[string]string{"copy": "", "paste": ""}), hotkeysWith(map[string]string{"copy": "", "paste": ""})},
	} {
		state := must(save(c.saved))(t)
		if !reflect.DeepEqual(state.Settings.Hotkeys, c.want) {
			t.Errorf("save(%v) = %v", c.saved, state.Settings.Hotkeys)
		}
		if again := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t); !reflect.DeepEqual(again.Settings.Hotkeys, c.want) || len(again.Warnings) != 0 {
			t.Errorf("reloaded %v: %v, warnings %v", c.saved, again.Settings.Hotkeys, again.Warnings)
		}
	}

	// the map of a result is the caller's own
	must(save(nil))(t)
	must(f.svc.Boot("en"))(t).Settings.Hotkeys["copy"] = "Alt+KeyA"
	must(f.svc.SetFontSize(15))(t).Hotkeys["copy"] = "Alt+KeyB"
	must(f.svc.SetSidebar(300, false))(t).Hotkeys["copy"] = "Alt+KeyC"
	if got := must(f.svc.Boot("en"))(t).Settings.Hotkeys; got["copy"] != "Ctrl+Shift+KeyC" {
		t.Errorf("a result changed the stored hotkeys: %v", got)
	}
}

// Red if a file or a backup of an earlier version loses the defaults, or if
// the user's own choices do not survive.
func TestHotkeysInFilesAndBackups(t *testing.T) {
	t.Parallel()
	load := func(yaml string) app.Settings {
		b := must(newFixtureIn(t, dirWith(t, map[string]string{"settings.yaml": yaml})).svc.Boot("en"))(t)
		if len(b.Warnings) != 0 {
			t.Errorf("%q: warnings %v", yaml, b.Warnings)
		}
		return b.Settings
	}
	if s := load("font_size: 20\n"); s.FontSize != 20 || !s.WheelZoom || !reflect.DeepEqual(s.Hotkeys, defaultHotkeys) {
		t.Errorf("old file: %+v", s)
	}
	s := load("wheel_zoom: false\nhotkeys:\n  copy: Alt+KeyC\n")
	if s.WheelZoom || !reflect.DeepEqual(s.Hotkeys, hotkeysWith(map[string]string{"copy": "Alt+KeyC"})) {
		t.Errorf("own file: %v %v", s.WheelZoom, s.Hotkeys)
	}

	custom := hotkeysWith(map[string]string{"fontLarger": "Alt+KeyL", "copy": functionKey + "5"})
	src := newDevice(t, freshDir(t))
	own := app.DefaultSettings("linux")
	own.Hotkeys, own.WheelZoom = maps.Clone(custom), false
	must(src.svc.SaveSettings(own, "en"))(t)
	dst := newDevice(t, freshDir(t))
	dst.restore(src.export(false), "replace")
	if s := must(dst.svc.Boot("en"))(t).Settings; s.WheelZoom || !reflect.DeepEqual(s.Hotkeys, custom) {
		t.Errorf("round trip: %v %v", s.WheelZoom, s.Hotkeys)
	}

	p := plainPayload(t)
	delete(p.Settings, "hotkeys")
	delete(p.Settings, "wheelZoom")
	dst.restore(sealed(t, p), "replace")
	if s := must(dst.svc.Boot("en"))(t).Settings; !s.WheelZoom || !reflect.DeepEqual(s.Hotkeys, defaultHotkeys) {
		t.Errorf("old backup: %v %v", s.WheelZoom, s.Hotkeys)
	}

}

// Red if a hotkey that cannot be used takes another setting with it, in a
// file or in a backup.
func TestBadHotkeysCostOnlyHotkeys(t *testing.T) {
	t.Parallel()
	own := map[string]string{"copy": "Alt+KeyC"}
	for name, c := range map[string]struct {
		hotkeys map[string]string
		want    map[string]string
		warned  bool
	}{
		"unknown action":                  {map[string]string{"copy": "Alt+KeyC", "search": "Ctrl+Shift+KeyF"}, hotkeysWith(own), false},
		"unknown action with a bad value": {map[string]string{"copy": "Alt+KeyC", "search": "nonsense"}, hotkeysWith(own), false},
		"find is taken":                   {map[string]string{"copy": "Ctrl+Shift+KeyF"}, hotkeysWith(map[string]string{"copy": "Ctrl+Shift+KeyF", "find": ""}), false},
		"taken default":                   {map[string]string{"copy": "Ctrl+PageDown"}, hotkeysWith(map[string]string{"copy": "Ctrl+PageDown", "fontSmaller": ""}), false},
		"bad format":                      {map[string]string{"copy": "Alt+KeyC", "paste": "Ctrl+Enter"}, defaultHotkeys, true},
		"no modifier":                     {map[string]string{"copy": "Alt+KeyC", "paste": "KeyV"}, defaultHotkeys, true},
		"used twice":                      {map[string]string{"copy": "Alt+KeyC", "paste": "Alt+KeyC"}, defaultHotkeys, true},
		"unknown and bad":                 {map[string]string{"search": "Ctrl+KeyF", "copy": "KeyC"}, defaultHotkeys, true},
	} {
		want := app.DefaultSettings("linux")
		want.FontSize, want.Theme, want.RememberPasswords, want.WheelZoom = 20, "latte", false, false
		want.TerminalScheme = "sshdeck-latte" // the file has none of its own
		want.Hotkeys = c.want

		yaml := "font_size: 20\ntheme: latte\nremember_passwords: false\nwheel_zoom: false\nhotkeys:\n"
		for action, combo := range c.hotkeys {
			yaml += "  " + action + ": " + combo + "\n"
		}
		f := newFixtureIn(t, dirWith(t, map[string]string{"settings.yaml": yaml}))
		b := must(f.svc.Boot("en"))(t)
		if !reflect.DeepEqual(b.Settings, want) {
			t.Errorf("%s: file read as %+v", name, b.Settings)
		}
		warned := len(b.Warnings) == 1 && strings.HasPrefix(b.Warnings[0], "settings.yaml: ") && strings.Contains(b.Warnings[0], "hotkeys")
		if warned != c.warned || (!c.warned && len(b.Warnings) != 0) {
			t.Errorf("%s: warnings %q", name, b.Warnings)
		}
		// the next narrow write replaces the file
		want.FontSize = 21
		must(f.svc.SetFontSize(21))(t)
		if again := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t).Settings; !reflect.DeepEqual(again, want) {
			t.Errorf("%s: after a write %+v", name, again)
		}

		p := plainPayload(t)
		p.Settings["fontSize"], p.Settings["rememberPasswords"], p.Settings["hotkeys"] = 20, false, c.hotkeys
		dst := newDevice(t, freshDir(t))
		dst.restore(sealed(t, p), "replace")
		if s := must(dst.svc.Boot("en"))(t).Settings; s.FontSize != 20 || s.RememberPasswords || !reflect.DeepEqual(s.Hotkeys, c.want) {
			t.Errorf("%s: backup read as %+v", name, s)
		}
	}
}

// Red if SetFontSize takes a size out of range, touches another setting or
// does not write the file.
func TestSetFontSize(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	want := app.DefaultSettings("linux")
	want.Theme, want.SidebarWidth, want.WheelZoom = "latte", 300, false
	want.Hotkeys = hotkeysWith(map[string]string{"copy": "Alt+KeyC"})
	must(f.svc.SaveSettings(want, "en"))(t)

	for _, size := range []int{8, 32, 19} {
		want.FontSize = size
		if got := must(f.svc.SetFontSize(size))(t); !reflect.DeepEqual(got, want) {
			t.Errorf("SetFontSize(%d) = %+v", size, got)
		}
	}
	wantMode(t, f.path("settings.yaml"), 0o600)
	yaml := string(read(t, f.path("settings.yaml")))
	for _, bad := range []int{7, 33, 0, -1} {
		_, err := f.svc.SetFontSize(bad)
		wantCode(t, err, app.CodeInvalid)
		if err != nil && !strings.Contains(err.Error(), "fontSize: must be between 8 and 32") {
			t.Errorf("size %d: %v", bad, err)
		}
	}
	if got := string(read(t, f.path("settings.yaml"))); got != yaml {
		t.Errorf("a refused size changed settings.yaml:\n%s", got)
	}
	if again := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t).Settings; !reflect.DeepEqual(again, want) {
		t.Errorf("reloaded = %+v", again)
	}
}

// Red if one narrow write is built on a copy taken before the other one.
func TestNarrowWritesDoNotLoseEachOther(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for i := range 20 {
		size, width := 8+i, 200+i
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := f.svc.SetFontSize(size); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := f.svc.SetSidebar(width, true); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		s := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t).Settings
		if s.FontSize != size || s.SidebarWidth != width {
			t.Fatalf("round %d: font %d, width %d", i, s.FontSize, s.SidebarWidth)
		}
	}
}
