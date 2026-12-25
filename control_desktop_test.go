//go:build !server

package main

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestServeControl(t *testing.T) {
	dir, err := os.MkdirTemp("", "ctl") // t.TempDir can exceed the length limit of a socket path
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ln, err := net.Listen("unix", filepath.Join(dir, controlName))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var got string
	go serveControl(ln, func(mode string) error {
		if mode == "off" {
			return errors.New("database is locked")
		}
		got = mode
		return nil
	})

	for _, tc := range []struct{ send, reply, mode string }{
		{"sleepMode always\n", "ok\n", "always"},
		{"sleepMode agent\n", "ok\n", "agent"},
		{"sleepMode off\n", "error\n", ""}, // the setting could not be saved
		{"sleepMode \n", "error\n", ""},
		{"sleepMode sometimes\n", "error\n", ""},
		{"quit\n", "error\n", ""},
	} {
		got = ""
		conn, err := net.Dial("unix", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, tc.send)
		reply, _ := io.ReadAll(conn)
		_ = conn.Close()
		if string(reply) != tc.reply || got != tc.mode {
			t.Errorf("%q: reply %q, mode %q; want %q, %q", tc.send, reply, got, tc.reply, tc.mode)
		}
	}
}
