//go:build !android && !server

package main

import (
	"os"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// pickFile asks for one file with the system dialog.
func pickFile(a *application.App) (string, func(), error) {
	if a == nil {
		return "", nil, nil
	}
	path, err := a.Dialog.OpenFile().PromptForSingleSelection()
	return path, nil, err
}

// saveFile asks where to save with the system dialog, then writes there.
func saveFile(running *atomic.Pointer[application.App]) func(string, []byte) (bool, error) {
	return func(name string, data []byte) (bool, error) {
		a := running.Load()
		if a == nil {
			return false, nil
		}
		path, err := a.Dialog.SaveFile().SetFilename(name).PromptForSingleSelection()
		if err != nil || path == "" {
			return false, err
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return false, err
		}
		// An overwritten file keeps its mode. Some file systems have none, and
		// the content is encrypted anyway.
		_ = os.Chmod(path, 0o600)
		return true, nil
	}
}

func fonts() func() ([]string, error) { return app.InstalledFonts }

func offer(*app.Handoff) func(string, []byte) string { return nil }
