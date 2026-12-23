package sleep

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/store"
)

type fakeProcs []string

func (f fakeProcs) Running() ([]string, error) { return f, nil }

func TestObserveCountsBusyAgentAsActive(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, tc := range []struct {
		name     string
		wroteAgo time.Duration
		busy     func() bool
		want     bool
	}{
		{"mid-turn on a long silent command", time.Hour, func() bool { return true }, true},
		{"open but idle", time.Hour, func() bool { return false }, false},
		{"no busy signal on this platform", time.Hour, nil, false},
		{"recent write alone", time.Second, func() bool { return false }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wrote := time.Now().Add(-tc.wroteAgo).UnixMilli()
			m := NewMonitor(db, func() int64 { return wrote }, fakeProcs{"omp"}, tc.busy)
			got, err := m.Observe(context.Background(), 2*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if got.Active != tc.want {
				t.Errorf("Active = %v, want %v", got.Active, tc.want)
			}
		})
	}
}

func TestMatchedAgents(t *testing.T) {
	got := matchedAgents([]string{
		// A Node-hosted CLI is identified by a token, not the executable name.
		"node /Users/x/.npm-global/lib/node_modules/@anthropic-ai/claude-code/cli.js --resume",
		"/usr/local/bin/codex",
		// A file name that merely contains an agent name must not match.
		"vim --claude-notes.md",
		// A Windows image name.
		"opencode.exe",
		// Antigravity CLI binary.
		"/Users/x/.local/bin/agy --continue",
		// An unrelated runtime and a word merely containing "agy".
		"node server.js",
		"/usr/bin/legacy",
	})
	sort.Strings(got)
	want := []string{"agy", "claude", "codex", "opencode"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matchedAgents = %v, want %v", got, want)
	}
}

func TestMatchedAgentsEmpty(t *testing.T) {
	if got := matchedAgents(nil); len(got) != 0 {
		t.Errorf("matchedAgents(nil) = %v, want empty", got)
	}
}
