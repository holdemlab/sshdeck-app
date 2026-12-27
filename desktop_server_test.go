//go:build server

package main

// The parts of the desktop integration a server build has: the title, the
// opener double and the empty shell.

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func TestWindowTitle(t *testing.T) {
	for _, want := range []string{"sshdeck - v" + app.Version, "sshdeck - v0.1.0"} {
		if windowTitle != want {
			t.Errorf("windowTitle = %q, want %q", windowTitle, want)
		}
	}
}

// Not parallel: the environment names the log.
func TestOpenURLWritesToTheLog(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no browser can be found, whatever happens
	var running atomic.Pointer[application.App]

	t.Setenv("SSHDECK_APP_OPEN_LOG", "")
	if openURL(&running) != nil {
		t.Error("an opener without SSHDECK_APP_OPEN_LOG")
	}

	log := filepath.Join(t.TempDir(), "opened.log")
	t.Setenv("SSHDECK_APP_OPEN_LOG", log)
	open := openURL(&running)
	if open == nil {
		t.Fatal("no opener with SSHDECK_APP_OPEN_LOG")
	}
	t.Setenv("SSHDECK_APP_OPEN_LOG", "") // read once, at start
	for _, url := range []string{"https://one.example/", "https://two.example/"} {
		if err := open(url); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil || string(data) != "https://one.example/\nhttps://two.example/\n" {
		t.Errorf("log = %q %v", data, err)
	}
	if st, err := os.Stat(log); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("mode of the log: %v %v", st, err)
	}

	t.Setenv("SSHDECK_APP_OPEN_LOG", filepath.Join(t.TempDir(), "missing", "opened.log"))
	if err := openURL(&running)("https://one.example/"); err == nil {
		t.Error("a write that cannot happen reported no error")
	}
}

// A server build has no tray, no single instance and no application id.
func TestServerShellDoesNothing(t *testing.T) {
	sh := newShell(t.TempDir())
	var o application.Options
	sh.language("uk")
	sh.options(&o)
	sh.attach(nil, nil)
	sh.language("en")
	if o.SingleInstance != nil || o.Linux.ApplicationID != "" {
		t.Errorf("options changed: single instance %v, application id %q", o.SingleInstance, o.Linux.ApplicationID)
	}
}
