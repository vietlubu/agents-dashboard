package limits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	claudeUsageURL  = "https://api.anthropic.com/api/oauth/usage"
	keychainService = "Claude Code-credentials"
	keychainMissing = 44 // security(1): the item does not exist

	defaultRetryAfter = 15 * time.Minute
	maxRetryAfter     = time.Hour
)

// Claude reads the Claude Code limits with the token Claude Code signed in with. The token is
// never refreshed here: that belongs to Claude Code.
type Claude struct {
	url      string
	dir      string // Claude Code's configuration directory
	keychain func(context.Context) ([]byte, error)
	client   *http.Client
}

// NewClaude reads from the current user's Claude Code sign-in.
func NewClaude() *Claude {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".claude")
	}
	return &Claude{
		url: claudeUsageURL, dir: dir, keychain: readKeychain,
		client: &http.Client{
			Timeout: 15 * time.Second,
			// A redirect would carry the token to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func parseCredentials(data []byte) (string, error) {
	var file struct {
		OAuth struct {
			AccessToken string `json:"accessToken"`
			ExpiresAt   int64  `json:"expiresAt"` // epoch ms
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(data, &file) != nil || file.OAuth.AccessToken == "" {
		return "", ErrNotSignedIn
	}
	if at := file.OAuth.ExpiresAt; at > 0 && time.Now().UnixMilli() >= at {
		return "", ErrExpired
	}
	return file.OAuth.AccessToken, nil
}

func (c *Claude) token(ctx context.Context) (string, error) {
	token, err := "", error(ErrNotSignedIn)
	if data, readErr := os.ReadFile(filepath.Join(c.dir, ".credentials.json")); readErr == nil {
		if token, err = parseCredentials(data); err == nil {
			return token, nil
		}
	}
	if c.keychain == nil {
		return "", err
	}
	data, keyErr := c.keychain(ctx)
	if keyErr != nil {
		if errors.Is(keyErr, ErrNotSignedIn) {
			return "", err // an expired file says more than a missing item
		}
		return "", keyErr
	}
	return parseCredentials(data)
}

// readKeychain asks macOS for the item Claude Code stores. The system may show a prompt; one
// left unanswered counts as a refusal.
func readKeychain(ctx context.Context) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, ErrNotSignedIn
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := []string{"find-generic-password", "-s", keychainService, "-w"}
	attempts := [][]string{args}
	if u, err := user.Current(); err == nil {
		attempts = [][]string{append([]string{args[0], "-a", u.Username}, args[1:]...), args}
	}
	for _, args := range attempts {
		out, err := command(ctx, "/usr/bin/security", args...).Output()
		if err == nil {
			return out, nil
		}
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != keychainMissing {
			return nil, ErrDenied
		}
	}
	return nil, ErrNotSignedIn
}

// Fetch returns the five-hour and weekly windows.
func (c *Claude) Fetch(ctx context.Context) ([]Window, error) {
	token, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read claude usage: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, ErrExpired
	case http.StatusTooManyRequests:
		return nil, &RateLimited{RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	default:
		return nil, fmt.Errorf("read claude usage: status %d", resp.StatusCode)
	}
	type window struct {
		Utilization *float64 `json:"utilization"`
		ResetsAt    string   `json:"resets_at"`
	}
	var body struct {
		FiveHour *window `json:"five_hour"`
		SevenDay *window `json:"seven_day"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, errors.New("read claude usage: unexpected response")
	}
	out := []Window{}
	add := func(w *window, key string, weekly bool) {
		if w == nil || w.Utilization == nil {
			return
		}
		next := Window{Key: key, Provider: "claude", Weekly: weekly, Percent: *w.Utilization}
		if at, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
			next.ResetsAt = at.UnixMilli()
			next.Epoch = at.UTC().Truncate(time.Second).Format(time.RFC3339)
		}
		out = append(out, next)
	}
	add(body.FiveHour, "claude.fiveHour", false)
	add(body.SevenDay, "claude.sevenDay", true)
	return out, nil
}

func retryAfter(header string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil || seconds <= 0 {
		return defaultRetryAfter
	}
	return min(time.Duration(seconds)*time.Second, maxRetryAfter)
}
