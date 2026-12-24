package limits

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func credentials(token string, expires time.Time) []byte {
	return fmt.Appendf(nil, `{"claudeAiOauth":{"accessToken":%q,"expiresAt":%d}}`, token, expires.UnixMilli())
}

func newTestClaude(t *testing.T, handler http.HandlerFunc) *Claude {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c := NewClaude()
	c.url, c.dir = server.URL, t.TempDir()
	c.keychain = func(context.Context) ([]byte, error) { return credentials("secret", time.Now().Add(time.Hour)), nil }
	return c
}

func TestClaudeFetch(t *testing.T) {
	c := newTestClaude(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("anthropic-beta") == "" {
			t.Errorf("headers = %v", r.Header)
		}
		fmt.Fprint(w, `{"five_hour":{"utilization":42.5,"resets_at":"2026-08-01T10:00:00.034464+00:00"},
			"seven_day":{"utilization":100,"resets_at":"2026-08-05T07:00:00+07:00"},"seven_day_opus":null}`)
	})
	got, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Window{
		{Key: "claude.fiveHour", Provider: "claude", Percent: 42.5, ResetsAt: 1785578400034, Epoch: "2026-08-01T10:00:00Z"},
		{Key: "claude.sevenDay", Provider: "claude", Weekly: true, Percent: 100, ResetsAt: 1785888000000, Epoch: "2026-08-05T00:00:00Z"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("windows = %+v\nwant %+v", got, want)
	}
}

func TestClaudeErrors(t *testing.T) {
	status, header := http.StatusUnauthorized, ""
	c := newTestClaude(t, func(w http.ResponseWriter, _ *http.Request) {
		if header != "" {
			w.Header().Set("Retry-After", header)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, "body secret")
	})
	if _, err := c.Fetch(context.Background()); err != ErrExpired {
		t.Errorf("401 = %v", err)
	}
	status = http.StatusTooManyRequests
	for value, want := range map[string]time.Duration{"": 15 * time.Minute, "60": time.Minute, "99999": time.Hour, "soon": 15 * time.Minute} {
		header = value
		_, err := c.Fetch(context.Background())
		var limited *RateLimited
		if !errors.As(err, &limited) || limited.RetryAfter != want {
			t.Errorf("Retry-After %q = %v, want %s", value, err, want)
		}
	}
	status = http.StatusInternalServerError
	if _, err := c.Fetch(context.Background()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("500 = %v", err)
	}
}

func TestClaudeToken(t *testing.T) {
	c := newTestClaude(t, func(http.ResponseWriter, *http.Request) { t.Error("no request expected") })
	missing := func(context.Context) ([]byte, error) { return nil, ErrNotSignedIn }
	fresh := c.keychain
	file := filepath.Join(c.dir, ".credentials.json")

	c.keychain = missing
	if _, err := c.token(context.Background()); err != ErrNotSignedIn {
		t.Errorf("nothing stored = %v", err)
	}
	c.keychain = func(context.Context) ([]byte, error) { return nil, ErrDenied }
	if _, err := c.token(context.Background()); err != ErrDenied {
		t.Errorf("refused keychain = %v", err)
	}
	if err := os.WriteFile(file, credentials("old", time.Now().Add(-time.Hour)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.keychain = missing
	if _, err := c.token(context.Background()); err != ErrExpired {
		t.Errorf("expired file = %v", err)
	}
	c.keychain = fresh
	if token, err := c.token(context.Background()); token != "secret" || err != nil {
		t.Errorf("expired file with a fresh keychain = %q, %v", token, err)
	}
}

func fakeCodex(t *testing.T, script string) *Codex {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Codex{locate: func(context.Context) string { return path }}
}

func TestCodexFetch(t *testing.T) {
	// Logs and notifications come first, and the server keeps running after it answered.
	c := fakeCodex(t, `
[ "$1" = app-server ] || exit 9
read a; read b; read c
echo 'INFO starting'
echo '{"id":0,"result":{"userAgent":"x"}}'
echo '{"method":"account/updated","params":{}}'
echo '{"id":1,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":100,"windowDurationMins":300,"resetsAt":1785578400},"secondary":{"usedPercent":7,"windowDurationMins":10080}},"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":100}},"codex_other":{"limitId":"codex_other","limitName":"Other","primary":{"usedPercent":3,"windowDurationMins":1440}}}}}'
sleep 60
`)
	start := time.Now()
	got, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("waited %s for a server that never exits", took)
	}
	want := []Window{
		{Key: "codex.codex.primary", Provider: "codex", Bucket: "codex", Percent: 100, ResetsAt: 1785578400000},
		{Key: "codex.codex.secondary", Provider: "codex", Bucket: "codex", Weekly: true, Percent: 7},
		{Key: "codex.codex_other.primary", Provider: "codex", Bucket: "Other", Percent: 3},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("windows = %+v\nwant %+v", got, want)
	}
}

func TestCodexErrors(t *testing.T) {
	c := fakeCodex(t, `read a; read b; read c; echo '{"id":1,"error":{"code":-32600,"message":"codex account authentication required to read rate limits"}}'`)
	if _, err := c.Fetch(context.Background()); err != ErrNotSignedIn {
		t.Errorf("signed out = %v", err)
	}
	c = fakeCodex(t, `exit 1`)
	if _, err := c.Fetch(context.Background()); err == nil {
		t.Error("a crashed server reported limits")
	}

	looks := 0
	c = &Codex{locate: func(context.Context) string { looks++; return "" }}
	for range 2 {
		if _, err := c.Fetch(context.Background()); err != ErrNotInstalled {
			t.Errorf("missing CLI = %v", err)
		}
	}
	c.Forget()
	_, _ = c.Fetch(context.Background())
	if looks != 2 {
		t.Errorf("looked for the CLI %d times, want once and once more after Forget", looks)
	}
}
