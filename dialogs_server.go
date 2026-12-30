//go:build server

package main

// Server mode exists for the browser tests only and has no system dialogs:
// the environment names the directory to pick from, the one to save into and
// the folder a folder dialog answers, and drives a fake updater.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// pickFile is the first regular file of $SSHDECK_APP_PICK_DIR, by name. With
// SSHDECK_APP_PICK=temp it comes with a cleanup, as a picker that hands out a
// temporary copy does; the file itself stays for the test.
func pickFile(*application.App) (string, func(), error) {
	var cleanup func()
	if os.Getenv("SSHDECK_APP_PICK") == "temp" {
		cleanup = func() {}
	}
	dir := os.Getenv("SSHDECK_APP_PICK_DIR")
	if dir == "" {
		return "", nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, err
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			return filepath.Join(dir, e.Name()), cleanup, nil
		}
	}
	return "", nil, nil
}

// pickFolder answers $SSHDECK_APP_FOLDER_DIR; unset is a canceled dialog.
func pickFolder(*atomic.Pointer[application.App]) func() (string, error) {
	return func() (string, error) { return os.Getenv("SSHDECK_APP_FOLDER_DIR"), nil }
}

// fonts are the names of $SSHDECK_APP_FONTS, so that the tests do not depend
// on the machine's fonts.
func fonts() func() ([]string, error) {
	list := os.Getenv("SSHDECK_APP_FONTS")
	if list == "" {
		return nil
	}
	return func() ([]string, error) {
		names := strings.Split(list, ",")
		for i := range names {
			names[i] = strings.TrimSpace(names[i])
		}
		return names, nil
	}
}

func offers() bool { return os.Getenv("SSHDECK_APP_SAVE") == "offer" }

func saveFile(*atomic.Pointer[application.App]) func(string, []byte) (bool, error) {
	if offers() {
		return nil
	}
	return func(name string, data []byte) (bool, error) {
		dir := os.Getenv("SSHDECK_APP_SAVE_DIR")
		if dir == "" {
			return false, nil
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0o600); err != nil {
			return false, err
		}
		return true, nil
	}
}

// openURL writes the address to $SSHDECK_APP_OPEN_LOG: a test never starts a
// browser.
func openURL(*atomic.Pointer[application.App]) func(string) error {
	path := os.Getenv("SSHDECK_APP_OPEN_LOG")
	if path == "" {
		return nil
	}
	return func(url string) error {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(url + "\n")
		return errors.Join(err, f.Close())
	}
}

func offer(h *app.Handoff) func(string, []byte) string {
	if offers() {
		return h.Offer
	}
	return nil
}

var fakeUpdateSpec = regexp.MustCompile(`^(self|manual|package|dismiss|fail):(\d+\.\d+\.\d+)?$`)

// fakeUpdate offers version and "installs" it by writing a line to
// $SSHDECK_APP_OPEN_LOG.
type fakeUpdate struct {
	mode    string
	version string
}

func (u fakeUpdate) InPlace() bool { return u.mode != "manual" }

func (u fakeUpdate) Package() bool { return u.InPlace() && u.mode != "self" }

func (u fakeUpdate) Check(context.Context) (string, error) { return u.version, nil }

func (u fakeUpdate) Apply(context.Context) (bool, error) {
	switch u.mode {
	case "dismiss":
		return false, nil
	case "fail":
		return false, errors.New("the package manager failed")
	}
	if write := openURL(nil); write != nil {
		if err := write("update " + u.version); err != nil {
			return false, err
		}
	}
	return true, nil
}

// newUpdate reads $SSHDECK_APP_UPDATE, "<mode>:<X.Y.Z or nothing>" with the mode
// self, manual, package, dismiss or fail; anything else is a build that cannot
// update itself.
func newUpdate() (app.Updater, func(*application.App)) {
	bind := func(*application.App) {}
	spec := fakeUpdateSpec.FindStringSubmatch(os.Getenv("SSHDECK_APP_UPDATE"))
	if spec == nil {
		return nil, bind
	}
	return fakeUpdate{mode: spec[1], version: spec[2]}, bind
}
