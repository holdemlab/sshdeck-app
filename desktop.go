//go:build !android && !server

package main

// The desktop: the application id, one instance per data directory, the tray
// icon and a window that hides there instead of closing.

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/holdemlab/sshdeck-app/internal/desktop"
)

type shell struct {
	dir    string
	window atomic.Pointer[application.WebviewWindow]

	mu      sync.Mutex // lang, version, tray and app
	lang    string
	version string                  // the newer release, or ""
	tray    *application.SystemTray // nil before attach
	app     *application.App
}

func newShell(dir string) *shell { return &shell{dir: dir, lang: "en"} }

func (s *shell) options(o *application.Options) {
	o.Linux.ApplicationID = desktop.AppID
	o.SingleInstance = &application.SingleInstanceOptions{
		UniqueID:               desktop.InstanceID(s.dir),
		OnSecondInstanceLaunch: func(application.SecondInstanceData) { s.show() },
	}
}

func (s *shell) show() {
	w := s.window.Load()
	if w == nil {
		return
	}
	if w.IsMinimised() {
		w.UnMinimise()
	}
	w.Show()
	w.Focus()
}

func (s *shell) attach(a *application.App, w *application.WebviewWindow) {
	s.window.Store(w)
	// Hide only when the tray can bring the window back; else the close goes on.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		// Windows and macOS always have a tray; Linux has to be asked.
		if runtime.GOOS != "linux" {
			w.Hide()
			e.Cancel()
			return
		}
		conn, err := dbus.SessionBus()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if desktop.TrayReachable(ctx, conn) {
			w.Hide()
			e.Cancel()
		}
	})

	tray := a.SystemTray.New()
	tray.SetLabel("sshdeck")
	tray.SetTooltip("sshdeck")
	if png, err := desktop.IconPNG(64); err == nil {
		tray.SetIcon(png)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.app, s.tray = a, tray
	tray.SetMenu(s.menu())
	tray.OnClick(s.show)
}

func trayItemRegistered() bool {
	conn, err := dbus.SessionBus()
	return err == nil && desktop.TrayItemRegistered(conn)
}

// menu is the tray menu for the language and the known version; s.mu is held.
func (s *shell) menu() *application.Menu {
	a, menu := s.app, application.NewMenu()
	if s.version != "" {
		notice, install := desktop.UpdateLabels(s.lang, s.version)
		menu.Add(notice).SetEnabled(false)
		menu.Add(install).OnClick(func(*application.Context) {
			s.show()
			a.Event.Emit(desktop.UpdateEvent, nil)
		})
	}
	show, hide, quit := desktop.TrayLabels(s.lang)
	menu.Add(show).OnClick(func(*application.Context) { s.show() })
	menu.Add(hide).OnClick(func(*application.Context) { s.window.Load().Hide() })
	menu.Add(quit).OnClick(func(*application.Context) { a.Quit() })
	return menu
}

// retext gives the tray the texts of the language and the known version; s.mu
// is held.
func (s *shell) retext() {
	s.tray.SetMenu(s.menu())
	tooltip := "sshdeck"
	if s.version != "" {
		tooltip, _ = desktop.UpdateLabels(s.lang, s.version)
	}
	s.tray.SetTooltip(tooltip)
}

// language and update are called by bound methods, never on the main thread,
// which the tray's setters wait for.
func (s *shell) language(lang string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lang = lang
	if s.tray != nil {
		s.retext()
	}
}

func (s *shell) update(version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version = version
	if s.tray == nil {
		return
	}
	s.retext()
	png, err := desktop.IconPNG(64)
	if version != "" {
		png, err = desktop.IconBadgePNG(64)
	}
	// On Linux a tray that never got onto D-Bus ends the app when its icon is
	// changed.
	if err == nil && (runtime.GOOS != "linux" || trayItemRegistered()) {
		s.tray.SetIcon(png)
	}
}

func openURL(running *atomic.Pointer[application.App]) func(url string) error {
	return func(url string) error {
		a := running.Load()
		if a == nil {
			return errors.New("the app is not running yet")
		}
		return a.Browser.OpenURL(url)
	}
}
