// Package limits reads the official usage limits of Claude Code and Codex: how much of each
// rolling window is spent. It uses the sign-in those tools already keep on this machine.
//
// Credentials never leave this package except in the request to their own provider, and are
// never logged; errors carry no token, header or response body.
package limits

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// Window is one rolling limit.
type Window struct {
	Key      string  `json:"key"`      // stable id, shared with PokeTokenBar saves
	Provider string  `json:"provider"` // claude|codex
	Bucket   string  `json:"bucket"`   // the plan bucket, when a provider has several
	Weekly   bool    `json:"weekly"`
	Percent  float64 `json:"percent"`
	ResetsAt int64   `json:"resetsAt"` // epoch ms, 0 = unknown
	// Epoch identifies this run of the window. Empty when the provider lets usage continue
	// past 100%, where a reset cannot be told from the reset time.
	Epoch string `json:"-"`
}

var (
	ErrNotSignedIn  = errors.New("not signed in")
	ErrExpired      = errors.New("the sign-in has expired")
	ErrDenied       = errors.New("access to the sign-in was denied")
	ErrNotInstalled = errors.New("the command line tool is not installed")
)

// RateLimited asks the caller to stay away for a while.
type RateLimited struct{ RetryAfter time.Duration }

func (e *RateLimited) Error() string { return fmt.Sprintf("rate limited for %s", e.RetryAfter) }

// command builds a child process detached from the terminal, so an interactive login shell
// cannot take over the one the server runs in. Cancelling ctx kills everything it started.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	detach(cmd)
	cmd.WaitDelay = time.Second // a background job may hold the output open
	return cmd
}
