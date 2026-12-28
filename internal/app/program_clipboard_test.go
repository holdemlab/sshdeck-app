package app_test

import (
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// Red if programs may not copy out of the box, an older file or backup turns
// that off, or "off" is lost.
func TestProgramClipboardInFilesAndBackups(t *testing.T) {
	t.Parallel()
	load := func(dir string) bool {
		return must(newFixtureIn(t, dir).svc.Boot("en"))(t).Settings.ProgramClipboard
	}
	for _, platform := range []string{"linux", "android", "windows", "darwin"} {
		if !app.DefaultSettings(platform).ProgramClipboard {
			t.Errorf("%s: off by default", platform)
		}
	}
	if !load(dirWith(t, map[string]string{"settings.yaml": "font_size: 20\n"})) {
		t.Error("a file without program_clipboard turns it off")
	}

	src := newDevice(t, freshDir(t))
	off := app.DefaultSettings("linux")
	off.ProgramClipboard = false
	must(src.svc.SaveSettings(off, "en"))(t)
	if load(src.dir) || !strings.Contains(string(read(t, src.path("settings.yaml"))), "program_clipboard: false") {
		t.Error("off was not saved")
	}
	dst := newDevice(t, freshDir(t))
	dst.restore(src.export(false), "replace")
	if load(dst.dir) {
		t.Error("off was lost in a backup")
	}
	p := plainPayload(t)
	delete(p.Settings, "programClipboard")
	dst.restore(sealed(t, p), "replace")
	if !load(dst.dir) {
		t.Error("a backup without programClipboard turns it off")
	}
}
