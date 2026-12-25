//go:build !server

package main

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/config"
	"github.com/vietlubu/agents-dashboard/internal/service"
	"github.com/vietlubu/agents-dashboard/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const controlName = "control.sock"

// startControl lets the status bars that read status.json change the sleep prevention mode, over
// a socket only this user can open. Without it the app works as before.
func startControl(app *application.App, setSvc *service.SettingsService, deps *service.Deps) {
	path := filepath.Join(deps.Cfg.Home, controlName)
	_ = os.Remove(path) // left behind by a crash
	ln, err := net.Listen("unix", path)
	if err != nil {
		deps.Log.Warn("cannot open the control socket", "error", err)
		return
	}
	if err := os.Chmod(path, 0o600); err != nil {
		deps.Log.Warn("cannot protect the control socket", "error", err)
		_ = ln.Close()
		return
	}
	app.OnShutdown(func() { _ = ln.Close() }) // removes the file too
	go serveControl(ln, func(mode string) error {
		_, err := setSvc.Update(store.SettingsPatch{SleepMode: mode})
		if err != nil {
			deps.Log.Warn("cannot change the sleep mode from the control socket", "error", err)
		}
		return err
	})
}

// serveControl answers one command per connection, "sleepMode off|agent|always", with "ok" or
// "error", until the listener is closed.
func serveControl(ln net.Listener, setMode func(string) error) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		line, _ := bufio.NewReader(io.LimitReader(conn, 64)).ReadString('\n')
		mode, ok := strings.CutPrefix(strings.TrimSpace(line), "sleepMode ")
		reply := "error\n"
		if ok && config.ValidSleepMode(mode) && setMode(mode) == nil {
			reply = "ok\n"
		}
		_, _ = io.WriteString(conn, reply)
		_ = conn.Close()
	}
}
