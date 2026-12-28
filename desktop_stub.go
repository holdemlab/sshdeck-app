//go:build android || server

package main

// Android and server mode have no tray and no single instance.

import "github.com/wailsapp/wails/v3/pkg/application"

type shell struct{}

func newShell(string) *shell { return &shell{} }

func (*shell) options(*application.Options) {}

func (*shell) attach(*application.App, *application.WebviewWindow) {}

func (*shell) language(string) {}

func (*shell) update(string) {}
