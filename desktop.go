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

	mu    sync.Mutex // lang and items
	lang  string
	items []*application.MenuItem // show, hide, quit; empty before attach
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
	menu := application.NewMenu()
	show, hide, quit := desktop.TrayLabels(s.lang)
	showItem := menu.Add(show)
	showItem.OnClick(func(*application.Context) { s.show() })
	hideItem := menu.Add(hide)
	hideItem.OnClick(func(*application.Context) { w.Hide() })
	quitItem := menu.Add(quit)
	quitItem.OnClick(func(*application.Context) { a.Quit() })
	s.items = []*application.MenuItem{showItem, hideItem, quitItem}
	tray.SetMenu(menu)
	tray.OnClick(s.show)
}

func (s *shell) language(lang string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lang = lang
	if s.items == nil {
		return
	}
	show, hide, quit := desktop.TrayLabels(lang)
	for i, label := range []string{show, hide, quit} {
		s.items[i].SetLabel(label)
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
