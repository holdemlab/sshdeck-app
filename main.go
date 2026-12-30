// Command sshdeck-app is the graphical sshdeck for Linux, Windows, macOS and
// Android.
package main

import (
	"embed"
	"log"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

//go:embed all:frontend/dist
var assets embed.FS

var windowTitle = "sshdeck - v" + app.Version // Version is stamped at link time

var (
	firstRun sync.Mutex // decides which call of main creates the app
	active   atomic.Pointer[app.Service]
)

// main creates and runs the app. Android calls it again in the same process for
// every new activity: the running app serves that one too, and its sessions
// stay as they are for the new page to find.
func main() {
	// The process that swaps in an update ends here, before anything touches the
	// data directory.
	updater.HandleHelperMode()

	firstRun.Lock()
	if active.Load() != nil {
		firstRun.Unlock()
		return
	}

	dir, err := app.DataDir()
	if err != nil {
		log.Fatal(err)
	}

	var running atomic.Pointer[application.App]
	handoff := app.NewHandoff()
	sh := newShell(dir)
	upd, bindUpdate := newUpdate()
	svc, err := app.New(app.Options{
		Dir: dir,
		Emit: func(name string, data any) {
			if a := running.Load(); a != nil {
				a.Event.Emit(name, data)
			}
		},
		KeepAlive:  newKeepAlive(),
		PickFile:   func() (string, func(), error) { return pickFile(running.Load()) },
		PickFolder: pickFolder(&running),
		SaveFile:   saveFile(&running),
		Offer:      offer(handoff),
		ImportPath: importPath(),
		StatusBar:  statusBar(),
		Fonts:      fonts(),
		OpenURL:    openURL(&running),
		OnLanguage: sh.language,
		OnUpdate:   sh.update,
		Update:     upd,
	})
	if err != nil {
		log.Fatal(err)
	}
	active.Store(svc)
	firstRun.Unlock()

	opts := application.Options{
		Name:     "sshdeck",
		Services: []application.Service{application.NewService(svc)},
		Assets:   application.AssetOptions{Handler: handoff.Handler(application.AssetFileServerFS(assets))},
	}
	sh.options(&opts)
	wails := application.New(opts)
	running.Store(wails)
	bindUpdate(wails)
	window := wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: windowTitle, URL: "/",
		Width: 1200, Height: 760, MinWidth: 360, MinHeight: 480,
		BackgroundColour: application.NewRGB(0x1e, 0x1e, 0x2e),
	})
	sh.attach(wails, window)
	registerLifecycle(wails, svc)

	if err := wails.Run(); err != nil {
		log.Fatal(err)
	}
}
