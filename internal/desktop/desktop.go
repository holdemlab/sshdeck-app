// Package desktop is the part of the Linux desktop integration that needs no
// GTK: the application id, the tray menu's texts, the tray check and the icon.
package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"
)

// AppID is the application id: Options.Linux.ApplicationID, the base name of
// the .desktop file and of the installed icons, and StartupWMClass.
const AppID = "io.github.holdemlab.sshdeck"

// InstanceID is the single-instance id of an app over the data directory dir.
func InstanceID(dir string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(dir)))
	// the letter: no element of a bus name may start with a digit
	return AppID + ".d" + hex.EncodeToString(sum[:8])
}

// TrayLabels are the texts of the tray menu in lang.
func TrayLabels(lang string) (show, hide, quit string) {
	if lang == "uk" {
		return "Показати", "Приховати", "Закрити"
	}
	return "Show", "Hide", "Quit"
}

// UpdateEvent is the event that asks the page to offer the known update.
const UpdateEvent = "sshdeck:update"

// UpdateLabels are the tray texts about version: the notice and the item that
// updates.
func UpdateLabels(lang, version string) (notice, install string) {
	if lang == "uk" {
		return "Доступна версія v" + version, "Оновити…"
	}
	return "Version v" + version + " is available", "Update…"
}

// TrayItemRegistered reports whether conn owns the name of this process's tray
// item: the item is on the bus, whether or not a tray host shows it yet.
func TrayItemRegistered(conn *dbus.Conn) bool {
	if conn == nil {
		return false
	}
	prefix := fmt.Sprintf("org.kde.StatusNotifierItem-%d-", os.Getpid())
	return slices.ContainsFunc(conn.Names(), func(name string) bool { return strings.HasPrefix(name, prefix) })
}

const watcher = "org.kde.StatusNotifierWatcher"

// TrayReachable reports whether the user can reach this process through its
// tray icon: a tray host is registered and lists an item of conn.
func TrayReachable(ctx context.Context, conn *dbus.Conn) bool {
	if conn == nil {
		return false
	}
	obj := conn.Object(watcher, "/StatusNotifierWatcher")
	property := func(name string) any {
		var v dbus.Variant
		err := obj.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart, watcher, name).Store(&v)
		if err != nil {
			return nil
		}
		return v.Value()
	}
	if host, _ := property("IsStatusNotifierHostRegistered").(bool); !host {
		return false
	}
	items, _ := property("RegisteredStatusNotifierItems").([]string)
	for _, item := range items {
		for _, name := range conn.Names() {
			if item == name || strings.HasPrefix(item, name+"/") {
				return true
			}
		}
	}
	return false
}
