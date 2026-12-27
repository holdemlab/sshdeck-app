//go:build !android && !server

package main

import (
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/holdemlab/sshdeck-app/internal/app"
	"github.com/holdemlab/sshdeck-app/internal/selfupdate"
)

// newUpdate is the updater of the desktop builds, and the function that binds it
// to the running application. Platforms without a release asset have none.
func newUpdate() (app.Updater, func(*application.App)) {
	s, err := selfupdate.New(selfupdate.Options{Version: app.Version})
	if err != nil {
		log.Printf("self-update: %v", err)
		return nil, func(*application.App) {}
	}
	return s, func(a *application.App) {
		if err := s.Bind(a.Updater); err != nil {
			log.Printf("self-update: %v", err)
		}
	}
}
