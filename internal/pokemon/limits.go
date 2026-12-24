package pokemon

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"sync"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/limits"
)

const (
	limitsTick  = 5 * time.Minute
	limitsStale = time.Hour // how long a reading stands while no tokens are used
)

// ProviderLimits is the last reading of one provider. A failed reading keeps the windows of the
// last good one, whose time is CheckedAt.
type ProviderLimits struct {
	ID        string          `json:"id"`
	Error     string          `json:"error"` // not-signed-in|expired|denied|not-installed|rate-limited|unavailable
	CheckedAt int64           `json:"checkedAt"`
	Windows   []limits.Window `json:"windows"`
}

// limitProvider pairs a reader with what is known about it. Everything but fetch and forget is
// guarded by Companion.mu.
type limitProvider struct {
	fetch     func(context.Context) ([]limits.Window, error)
	forget    func()
	last      ProviderLimits
	restUntil time.Time
	denied    bool // stop asking on our own: every try may raise a Keychain prompt
}

func newLimitProviders() []*limitProvider {
	claude, codex := limits.NewClaude(), limits.NewCodex()
	return []*limitProvider{
		{fetch: claude.Fetch, last: ProviderLimits{ID: "claude", Windows: []limits.Window{}}},
		{fetch: codex.Fetch, forget: codex.Forget, last: ProviderLimits{ID: "codex", Windows: []limits.Window{}}},
	}
}

func limitErrorCode(err error) string {
	var limited *limits.RateLimited
	switch {
	case err == nil:
		return ""
	case errors.Is(err, limits.ErrNotSignedIn):
		return "not-signed-in"
	case errors.Is(err, limits.ErrExpired):
		return "expired"
	case errors.Is(err, limits.ErrDenied):
		return "denied"
	case errors.Is(err, limits.ErrNotInstalled):
		return "not-installed"
	case errors.As(err, &limited):
		return "rate-limited"
	}
	return "unavailable"
}

// Start reads the limits in the background until ctx ends. It does nothing while the user has
// not turned the feature on.
func (c *Companion) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(limitsTick)
		defer ticker.Stop()
		for {
			c.pollLimits(ctx, false)
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	}()
}

// RefreshLimits reads the limits now, including a provider that was denied before.
func (c *Companion) RefreshLimits() error {
	return c.pollLimits(context.Background(), true)
}

// pollLimits reads every provider that is due and rewards the windows found full. An automatic
// poll skips when no tokens were used since the last reading: the limits cannot have moved up.
func (c *Companion) pollLimits(ctx context.Context, manual bool) error {
	c.pollMu.Lock()
	defer c.pollMu.Unlock()

	c.mu.Lock()
	now, used := c.now(), c.save.State.UsedSinceInstall
	if !c.save.LimitsEnabled ||
		!manual && used == c.polledUsage && now.Sub(c.polledAt) < limitsStale {
		c.mu.Unlock()
		return nil
	}
	c.polledAt, c.polledUsage = now, used
	var due []*limitProvider
	for _, p := range c.providers {
		if now.Before(p.restUntil) || p.denied && !manual {
			continue
		}
		due = append(due, p)
	}
	c.mu.Unlock()

	windows := make([][]limits.Window, len(due))
	errs := make([]error, len(due))
	var wg sync.WaitGroup
	for i, p := range due {
		wg.Go(func() {
			if manual && p.forget != nil {
				p.forget()
			}
			windows[i], errs[i] = p.fetch(ctx)
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}

	c.mu.Lock()
	var read []limits.Window
	for i, p := range due {
		err := errs[i]
		p.last.Error = limitErrorCode(err)
		p.denied = errors.Is(err, limits.ErrDenied)
		var limited *limits.RateLimited
		if errors.As(err, &limited) {
			p.restUntil = c.now().Add(limited.RetryAfter)
		}
		if err != nil {
			c.deps.Log.Warn("cannot read usage limits", "provider", p.last.ID, "error", err)
			continue
		}
		p.last.Windows, p.last.CheckedAt = windows[i], c.now().UnixMilli()
		read = append(read, windows[i]...)
	}
	var events []Event
	var err error
	// The switch may have been turned off while the providers were answering.
	if len(read) > 0 && c.save.LimitsEnabled {
		events, err = c.apply(func(g *game) error { return g.grantCandies(read) })
		if errors.Is(err, errUnchanged) {
			err = nil
		}
	}
	c.mu.Unlock()
	c.publish(events)
	return err
}

// errUnchanged tells apply there is nothing to save.
var errUnchanged = errors.New("nothing changed")

// parseEpoch reads an RFC 3339 epoch, or the Unix seconds PokeTokenBar stored for Codex.
func parseEpoch(s string) (time.Time, bool) {
	if seconds, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(seconds, 0), true
	}
	at, err := time.Parse(time.RFC3339, s)
	return at, err == nil
}

// isNewEpoch tells a real reset from the jitter in reported reset times: a session window has to
// move by half an hour, a weekly one by a day.
func isNewEpoch(previous, current string, weekly bool) bool {
	if previous == current {
		return false
	}
	before, okBefore := parseEpoch(previous)
	after, okAfter := parseEpoch(current)
	if !okBefore || !okAfter {
		return true
	}
	step := 30 * time.Minute
	if weekly {
		step = 24 * time.Hour
	}
	return after.Sub(before) >= step
}

// grantCandies rewards each window once per run for reaching 100%. A window is armed again when
// it is seen below 100% or its epoch moves on. The first reading only marks what is already
// full, so turning the feature on is not itself rewarded.
func (g *game) grantCandies(windows []limits.Window) error {
	st := g.st()
	tiers, epochs, seeded := maps.Clone(st.CandyGrantTier), maps.Clone(st.CandyWindowEpoch), st.CandyFeatureSeeded
	for _, w := range windows {
		if w.Epoch != "" {
			previous, known := st.CandyWindowEpoch[w.Key]
			if known && isNewEpoch(previous, w.Epoch, w.Weekly) {
				delete(st.CandyGrantTier, w.Key)
			}
			if !known || w.Percent < 100 || isNewEpoch(previous, w.Epoch, w.Weekly) {
				st.CandyWindowEpoch[w.Key] = w.Epoch
			}
		}
		if w.Percent < 100 {
			delete(st.CandyGrantTier, w.Key)
			continue
		}
		if st.CandyGrantTier[w.Key] > 0 {
			continue
		}
		st.CandyGrantTier[w.Key] = 1
		if !seeded {
			continue
		}
		count := 1
		if w.Weekly {
			count = candyWeekly
		}
		st.Inventory[itemCandy] += count
		g.events = append(g.events, Event{Kind: "candy", Provider: w.Provider, Count: count, Weekly: w.Weekly})
	}
	st.CandyFeatureSeeded = true
	if seeded && maps.Equal(tiers, st.CandyGrantTier) && maps.Equal(epochs, st.CandyWindowEpoch) {
		return errUnchanged
	}
	return nil
}
