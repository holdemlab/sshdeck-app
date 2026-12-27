//go:build !android

package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/holdemlab/sshdeck-core/config"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func newKeepAlive() app.KeepAlive { return nil }

func statusBar() func(bool) { return nil }

func registerLifecycle(*application.App, *app.Service) {}

// importPath is sshdeck's own session file, offered for a one-time copy.
func importPath() string {
	path, err := config.DefaultPath()
	if err != nil {
		return ""
	}
	return path
}
