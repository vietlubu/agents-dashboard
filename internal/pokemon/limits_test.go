package pokemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/limits"
)

func window(key string, weekly bool, percent float64, epoch string) limits.Window {
	return limits.Window{Key: key, Provider: "claude", Weekly: weekly, Percent: percent, Epoch: epoch}
}

func TestGrantCandiesOncePerWindowRun(t *testing.T) {
	g := newGame(seeded(1))
	const session, weekly = "claude.fiveHour", "claude.sevenDay"
	steps := []struct {
		name    string
		window  limits.Window
		candies int
	}{
		{"first reading only seeds", window(session, false, 100, "2026-08-01T05:00:00Z"), 0},
		{"still the same run", window(session, false, 100, "2026-08-01T05:00:01Z"), 0},
		{"the next run is already full", window(session, false, 100, "2026-08-01T10:00:00Z"), 1},
		{"no second reward", window(session, false, 104, "2026-08-01T10:00:00Z"), 1},
		{"below the limit", window(session, false, 3, "2026-08-01T15:00:00Z"), 1},
		{"full again", window(session, false, 100, "2026-08-01T15:00:00Z"), 2},
		{"a weekly limit gives five", window(weekly, true, 100, "2026-08-05T00:00:00Z"), 7},
		{"a weekly run moves by days", window(weekly, true, 100, "2026-08-05T09:00:00Z"), 7},
		{"codex has no epoch", window("codex.codex.primary", false, 100, ""), 8},
		{"and is armed only below 100", window("codex.codex.primary", false, 100, ""), 8},
	}
	for _, s := range steps {
		if err := g.grantCandies([]limits.Window{s.window}); err != nil && err != errUnchanged {
			t.Fatal(err)
		}
		if got := g.st().Inventory[itemCandy]; got != s.candies {
			t.Fatalf("%s: %d candies, want %d", s.name, got, s.candies)
		}
	}
	if len(g.events) != 4 {
		t.Errorf("events = %+v", g.events)
	}
}

func TestPollLimits(t *testing.T) {
	f := openFixture(t)
	calls := map[string]int{}
	answers := map[string]error{}
	source := func(id string) *limitProvider {
		return &limitProvider{last: ProviderLimits{ID: id}, fetch: func(context.Context) ([]limits.Window, error) {
			f.pollCount.Lock()
			defer f.pollCount.Unlock()
			calls[id]++
			return []limits.Window{{Key: id, Provider: id, Percent: 100}}, answers[id]
		}}
	}
	f.providers = []*limitProvider{source("claude"), source("codex")}
	poll := func(manual bool, claude, codex int) {
		t.Helper()
		if err := f.pollLimits(context.Background(), manual); err != nil {
			t.Fatal(err)
		}
		if calls["claude"] != claude || calls["codex"] != codex {
			t.Fatalf("calls = %v, want claude %d codex %d", calls, claude, codex)
		}
	}

	poll(true, 0, 0) // off by default, even when asked
	if err := f.mutate(func(g *game) error { g.save.LimitsEnabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	poll(false, 1, 1)
	if got := f.save.State.Inventory[itemCandy]; got != 0 || !f.save.State.CandyFeatureSeeded {
		t.Fatalf("the first reading gave %d candies", got)
	}
	poll(false, 1, 1) // nothing used since
	f.clock = f.clock.Add(time.Hour)
	poll(false, 2, 2)

	answers["claude"] = limits.ErrDenied
	answers["codex"] = &limits.RateLimited{RetryAfter: 90 * time.Minute}
	poll(true, 3, 3)
	if a, b := f.providers[0].last, f.providers[1].last; a.Error != "denied" || b.Error != "rate-limited" || len(a.Windows) != 1 {
		t.Fatalf("after failures: %+v, %+v", a, b)
	}
	f.clock = f.clock.Add(time.Hour)
	poll(false, 3, 3) // refused, and resting
	poll(true, 4, 3)
	f.clock = f.clock.Add(time.Hour)
	answers["codex"] = errors.New("boom")
	poll(false, 4, 4)
	if got := f.providers[1].last.Error; got != "unavailable" {
		t.Errorf("unknown failure = %q", got)
	}
}
