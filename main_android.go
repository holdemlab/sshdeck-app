//go:build android

package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func init() { application.RegisterAndroidMain(main) }

// newKeepAlive runs a foreground service that keeps the process alive while a
// session exists.
func newKeepAlive() app.KeepAlive {
	return app.DelayStop(startForegroundService, application.Android.StopForegroundService, app.KeepAliveMinGap)
}

func statusBar() func(bool) {
	return func(darkIcons bool) {
		style := "light"
		if darkIcons {
			style = "dark"
		}
		application.Android.SetStatusBar(`{"style":"` + style + `"}`)
	}
}

func startForegroundService(title, text string) {
	payload, err := json.Marshal(map[string]string{"title": title, "text": text})
	if err != nil {
		log.Printf("foreground service: %v", err)
		return
	}
	application.Android.StartForegroundService(string(payload))
}

func openURL(*atomic.Pointer[application.App]) func(string) error {
	return func(url string) error {
		application.Android.OpenURL(url) // the bridge reports nothing
		return nil
	}
}

// The page's JavaScript pauses in the background: detached sessions keep
// reading and keep their latest output until the page attaches again.
func registerLifecycle(a *application.App, svc *app.Service) {
	a.Event.OnApplicationEvent(events.Android.ActivityStopped, func(*application.ApplicationEvent) {
		_ = svc.DetachAll() // always nil
	})
}

func importPath() string { return "" }

// pickFile asks for one file with the system picker, which hands over a copy in
// the cache; the cleanup removes it.
func pickFile(a *application.App) (string, func(), error) {
	if a == nil {
		return "", nil, nil
	}
	path, err := a.Dialog.OpenFile().PromptForSingleSelection()
	if err != nil || path == "" {
		return path, nil, err
	}
	dir := filepath.Dir(path)
	if !slices.Contains(splitPath(dir), "wails-picker") {
		return path, nil, nil
	}
	return path, func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("removing the picked file's copy: %v", err)
		}
	}, nil
}

func splitPath(path string) []string {
	var parts []string
	for path != "" && path != filepath.Dir(path) {
		parts = append(parts, filepath.Base(path))
		path = filepath.Dir(path)
	}
	return parts
}

// The system picker hands out copies of files only, never a folder.
func pickFolder(*atomic.Pointer[application.App]) func() (string, error) { return nil }

// There is no save dialog for Go here: MainActivity shows the system one and
// fetches the offered bytes.
func saveFile(*atomic.Pointer[application.App]) func(string, []byte) (bool, error) { return nil }

// Go cannot list the fonts of the WebView: the page offers the default and the
// built-in ones.
func fonts() func() ([]string, error) { return nil }

func offer(h *app.Handoff) func(string, []byte) string { return h.Offer }
