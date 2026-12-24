//go:build !darwin || server

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// setDockIconVisible is a no-op outside macOS, where the Dock concept does not exist.
func setDockIconVisible(bool) {}

// setDockIcon is a no-op outside macOS.
func setDockIcon([]byte) {}

// animateTray keeps the icon still outside macOS, where redrawing it this often is untested.
func animateTray() bool { return false }

// trayVisible is only asked for an animated icon.
func trayVisible() bool { return true }

// installWindowCloseBehavior is a no-op outside macOS: closing the window keeps each
// platform's own behaviour (quit on last window).
func installWindowCloseBehavior(*application.WebviewWindow) {}
