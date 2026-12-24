package limits

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/version"
)

const weeklyMinutes = 1440 // windows longer than a day count as weekly

// Codex asks the installed Codex CLI for its account limits. It starts no model turn.
type Codex struct {
	locate func(context.Context) string

	mu     sync.Mutex
	path   string
	looked bool
}

// NewCodex uses the Codex CLI found on this machine.
func NewCodex() *Codex { return &Codex{locate: locateCodex} }

// Forget drops the remembered location, so a CLI installed since is found.
func (c *Codex) Forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.looked = false
}

// binary remembers the result, including "not found": the last step starts a login shell.
func (c *Codex) binary(ctx context.Context) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.looked || c.path != "" && !isExecutable(c.path) {
		c.path, c.looked = c.locate(ctx), true
	}
	return c.path
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0)
}

// toolDirs are the usual install locations: an app started from the Dock does not inherit the
// shell's PATH.
func toolDirs() []string {
	home, _ := os.UserHomeDir()
	return []string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
		filepath.Join(home, ".local/share/mise/shims"),
		filepath.Join(home, ".asdf/shims"),
		filepath.Join(home, ".volta/bin"),
		filepath.Join(home, ".bun/bin"),
		filepath.Join(home, ".npm-global/bin"),
		filepath.Join(home, ".local/bin"),
		"/usr/bin",
	}
}

func locateCodex(ctx context.Context) string {
	if path, err := exec.LookPath("codex"); err == nil {
		return path
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/Applications/Codex.app/Contents/Resources/codex",
		filepath.Join(home, ".codex/bin/codex"),
	}
	for _, dir := range toolDirs() {
		candidates = append(candidates, filepath.Join(dir, "codex"))
	}
	candidates = append(candidates,
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"/Applications/ChatGPT.app/Contents/Resources/codex")
	for _, path := range candidates {
		if isExecutable(path) {
			return path
		}
	}
	return shellLookup(ctx)
}

// shellLookup asks the login shell, which is where nvm and fnm set PATH. The markers separate
// the answer from whatever the shell profile prints.
func shellLookup(ctx context.Context) string {
	shell := os.Getenv("SHELL")
	if shell == "" && runtime.GOOS == "darwin" {
		shell = "/bin/zsh"
	}
	if shell == "" || runtime.GOOS == "windows" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, _ := command(ctx, shell, "-ilc", `printf '<<<%s>>>' "$(command -v codex)"`).Output()
	_, rest, _ := strings.Cut(string(out), "<<<")
	path, _, _ := strings.Cut(rest, ">>>")
	if path = strings.TrimSpace(path); filepath.IsAbs(path) && isExecutable(path) {
		return path
	}
	return ""
}

type codexWindow struct {
	UsedPercent float64 `json:"usedPercent"`
	Minutes     int     `json:"windowDurationMins"`
	ResetsAt    int64   `json:"resetsAt"` // epoch seconds
}

type codexSnapshot struct {
	LimitID   string       `json:"limitId"`
	LimitName string       `json:"limitName"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

type codexStatus struct {
	RateLimits codexSnapshot            `json:"rateLimits"`
	ByLimitID  map[string]codexSnapshot `json:"rateLimitsByLimitId"`
}

// windows flattens the buckets. The top-level snapshot repeats one of the keyed ones.
func (s codexStatus) windows() []Window {
	buckets := []codexSnapshot{s.RateLimits}
	primary := cmp.Or(s.RateLimits.LimitID, "codex")
	ids := make([]string, 0, len(s.ByLimitID))
	for id := range s.ByLimitID {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		b := s.ByLimitID[id]
		if id == primary || b.LimitID != "" && b.LimitID == s.RateLimits.LimitID {
			continue
		}
		buckets = append(buckets, b)
	}
	out := []Window{}
	for _, b := range buckets {
		id := cmp.Or(b.LimitID, b.LimitName, "codex")
		add := func(w *codexWindow, slot string) {
			if w == nil {
				return
			}
			out = append(out, Window{Key: "codex." + id + "." + slot, Provider: "codex",
				Bucket: cmp.Or(b.LimitName, b.LimitID, "codex"), Weekly: w.Minutes > weeklyMinutes,
				Percent: w.UsedPercent, ResetsAt: w.ResetsAt * 1000})
		}
		add(b.Primary, "primary")
		add(b.Secondary, "secondary")
	}
	return out
}

// Fetch runs the CLI's app server for one request.
func (c *Codex) Fetch(ctx context.Context) ([]Window, error) {
	bin := c.binary(ctx)
	if bin == "" {
		return nil, ErrNotInstalled
	}
	requests := []any{
		map[string]any{"method": "initialize", "id": 0, "params": map[string]any{
			"clientInfo": map[string]string{"name": "agents_dashboard", "title": "Agents Dashboard",
				"version": version.Version},
			"capabilities": map[string]bool{"experimentalApi": true},
		}},
		map[string]any{"method": "initialized", "params": map[string]any{}},
		map[string]any{"method": "account/rateLimits/read", "id": 1, "params": map[string]any{}},
	}
	var input strings.Builder
	for _, r := range requests {
		line, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		input.Write(line)
		input.WriteByte('\n')
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := command(ctx, bin, "app-server")
	path := append([]string{filepath.Dir(bin)}, toolDirs()...)
	path = append(path, os.Getenv("PATH"))
	cmd.Env = append(os.Environ(), "PATH="+strings.Join(path, string(os.PathListSeparator)))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("start codex: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("start codex: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start codex: %w", err)
	}
	defer func() {
		cancel() // the server runs until it is stopped
		_ = cmd.Wait()
	}()
	// Closing stdin early would end the server before it answers.
	if _, err := stdin.Write([]byte(input.String())); err != nil {
		return nil, fmt.Errorf("ask codex: %w", err)
	}

	lines := bufio.NewScanner(stdout)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var reply struct {
			ID     *int         `json:"id"`
			Result *codexStatus `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		// Logs and notifications share the stream.
		if json.Unmarshal(lines.Bytes(), &reply) != nil || reply.ID == nil || *reply.ID != 1 {
			continue
		}
		if reply.Error != nil {
			if strings.Contains(reply.Error.Message, "authentication required") {
				return nil, ErrNotSignedIn
			}
			return nil, errors.New("codex refused to report its limits")
		}
		if reply.Result == nil {
			return nil, errors.New("codex reported no limits")
		}
		return reply.Result.windows(), nil
	}
	return nil, errors.New("codex ended without reporting its limits")
}
