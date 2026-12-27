package desktop_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/desktop"
)

func TestInstanceID(t *testing.T) {
	t.Parallel()
	if desktop.AppID != "io.github.holdemlab.sshdeck" {
		t.Errorf("AppID = %q", desktop.AppID)
	}
	form := regexp.MustCompile(`^io\.github\.holdemlab\.sshdeck\.d[0-9a-f]{16}$`)
	seen := map[string]string{}
	for _, dir := range []string{"/home/a/.config/sshdeck-app", "/home/b/.config/sshdeck-app", "/tmp/x", "/a/b", "/a/B", "/"} {
		got := desktop.InstanceID(dir)
		sum := sha256.Sum256([]byte(filepath.Clean(dir)))
		if want := desktop.AppID + ".d" + hex.EncodeToString(sum[:8]); got != want || !form.MatchString(got) {
			t.Errorf("InstanceID(%q) = %q, want %q", dir, got, want)
		}
		if again := desktop.InstanceID(dir); again != got {
			t.Errorf("InstanceID(%q) changed: %q then %q", dir, got, again)
		}
		if other, taken := seen[got]; taken {
			t.Errorf("%q and %q share the id %s", other, dir, got)
		}
		seen[got] = dir
	}
	// one directory, however it is written
	for _, dir := range []string{"/a/b/", "/a/./b", "/a//b", "/a/c/../b"} {
		if got, want := desktop.InstanceID(dir), desktop.InstanceID("/a/b"); got != want {
			t.Errorf("InstanceID(%q) = %q, want that of /a/b, %q", dir, got, want)
		}
	}
}

func TestTrayLabels(t *testing.T) {
	t.Parallel()
	english := [3]string{"Show", "Hide", "Quit"}
	for lang, want := range map[string][3]string{
		"uk": {"Показати", "Приховати", "Закрити"},
		"en": english, "": english, "de": english, "auto": english,
	} {
		show, hide, quit := desktop.TrayLabels(lang)
		if got := [3]string{show, hide, quit}; got != want {
			t.Errorf("TrayLabels(%q) = %q, want %q", lang, got, want)
		}
	}
}
