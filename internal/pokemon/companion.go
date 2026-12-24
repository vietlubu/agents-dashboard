package pokemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/config"
	"github.com/vietlubu/agents-dashboard/internal/store"
)

// Event names pushed to the frontend. The service package re-exports them.
const (
	EventNameChanged = "pokemon:changed"
	EventNameMoment  = "pokemon:moment"
)

// ChangedEvent says the companion changed and a visible view should be read again.
type ChangedEvent struct{}

// Deps is what the companion needs from the application.
type Deps struct {
	DB   *store.DB
	Cfg  *config.Config
	Log  *slog.Logger
	Emit func(name string, payload any)
	// Dir holds state.json, its backups and the sprite cache. The progress cannot be rebuilt
	// from the session files, so it lives outside the dashboard database.
	Dir string
	// ImportPath is where PokeTokenBar keeps its own save; it is only ever read.
	ImportPath string
}

// Companion owns the saved progress and serializes every change to it.
type Companion struct {
	deps Deps
	roll func() uint64
	now  func() time.Time

	mu      sync.Mutex
	save    *save
	loadErr error // the state file exists but cannot be read; it must not be overwritten

	pollMu      sync.Mutex // one limit reading at a time; taken before mu
	providers   []*limitProvider
	polledAt    time.Time
	polledUsage int64

	sprites *spriteStore
}

// Open loads the saved progress, or starts with a new egg.
func Open(deps Deps) *Companion {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	c := &Companion{deps: deps, roll: rand.Uint64, now: time.Now, providers: newLimitProviders(),
		sprites: newSpriteStore(filepath.Join(deps.Dir, "sprites"))}
	c.load()
	return c
}

func (c *Companion) statePath() string { return filepath.Join(c.deps.Dir, "state.json") }

func (c *Companion) load() {
	path := c.statePath()
	c.save = newSave()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		c.loadErr = fmt.Errorf("read companion state: %w", err)
		c.deps.Log.Warn("cannot read the companion state", "path", path, "error", err)
		return
	}
	loaded, err := c.parseSave(data)
	if err != nil {
		if renameErr := os.Rename(path, path+".corrupt"); renameErr != nil {
			c.loadErr = fmt.Errorf("set the corrupt companion state aside: %w", renameErr)
		}
		c.deps.Log.Warn("companion state is corrupt, starting over", "path", path, "error", err)
		return
	}
	c.save = loaded
}

// parseSave decodes a state file or a backup of one.
func (c *Companion) parseSave(data []byte) (*save, error) {
	s := newSave()
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	s.GrowthPercent, s.ShopPercent = clampPercent(s.GrowthPercent), clampPercent(s.ShopPercent)
	if s.Ledger == nil {
		s.Ledger = map[string]int64{}
	}
	cleanState(&s.State, c.roll)
	return s, nil
}

// mutate runs one change against a copy of the save and keeps it only once it is on disk, so a
// failed write leaves the progress as it was.
func (c *Companion) mutate(fn func(*game) error) error {
	c.mu.Lock()
	events, err := c.apply(fn)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	c.publish(events)
	return nil
}

// apply is mutate without the lock and the events, for callers that already hold c.mu.
func (c *Companion) apply(fn func(*game) error) ([]Event, error) {
	if c.loadErr != nil {
		return nil, c.loadErr
	}
	data, err := json.Marshal(c.save)
	if err != nil {
		return nil, fmt.Errorf("copy companion state: %w", err)
	}
	next := newSave()
	if err := json.Unmarshal(data, next); err != nil {
		return nil, fmt.Errorf("copy companion state: %w", err)
	}
	g := &game{save: next, roll: c.roll, now: c.now()}
	before := earnedBadges(next.State.owned())
	if err := fn(g); err != nil {
		return nil, err
	}
	g.settle()
	for _, badge := range earnedBadges(next.State.owned()) {
		if !slices.Contains(before, badge) {
			g.events = append(g.events, Event{Kind: "badge", Badge: badge.Kind, Region: badge.Region})
		}
	}
	if g.quiet {
		g.events = nil
	}
	data, err = json.Marshal(next)
	if err != nil {
		return nil, fmt.Errorf("encode companion state: %w", err)
	}
	if err := writeFile(c.statePath(), data); err != nil {
		return nil, fmt.Errorf("save companion state: %w", err)
	}
	c.save = next
	return g.events, nil
}

func (c *Companion) emit(name string, payload any) {
	if c.deps.Emit != nil {
		c.deps.Emit(name, payload)
	}
}

func (c *Companion) publish(events []Event) {
	c.emit(EventNameChanged, ChangedEvent{})
	for _, e := range events {
		c.emit(EventNameMoment, e)
	}
}

// Refresh credits the tokens recorded since the last call. The first call, and the first one
// after a timezone change, only records where counting starts.
func (c *Companion) Refresh(ctx context.Context) error {
	c.mu.Lock()
	events, changed, err := c.refresh(ctx)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if changed {
		c.publish(events)
	}
	return nil
}

func (c *Companion) refresh(ctx context.Context) ([]Event, bool, error) {
	if c.loadErr != nil {
		return nil, false, c.loadErr
	}
	cfg := c.deps.Cfg.Snapshot()
	now := c.now().In(cfg.Location)
	today := now.Format(time.DateOnly)

	ledger := map[string]int64{}
	if c.save.LedgerTZ == cfg.TZ {
		maps.Copy(ledger, c.save.Ledger)
	}
	from := today
	if first := firstDay(ledger); first != "" && first < today {
		from = first
	}
	start, err := time.ParseInLocation(time.DateOnly, from, cfg.Location)
	if err != nil {
		return nil, false, fmt.Errorf("read the credit ledger: %w", err)
	}
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, cfg.Location)
	points, err := c.deps.DB.DailySeries(ctx, store.RangeQuery{FromMs: start.UnixMilli(), ToMs: end.UnixMilli()}, cfg.Location)
	if err != nil {
		return nil, false, fmt.Errorf("read daily usage: %w", err)
	}
	totals := make(map[string]int64, len(points))
	for _, p := range points {
		totals[p.Key] = p.Total
	}
	delta := creditLedger(ledger, totals, today)
	if delta == 0 && c.save.LedgerTZ == cfg.TZ && maps.Equal(ledger, c.save.Ledger) {
		return nil, false, nil
	}
	events, err := c.apply(func(g *game) error {
		g.save.Ledger, g.save.LedgerTZ = ledger, cfg.TZ
		g.credit(delta)
		return nil
	})
	return events, err == nil, err
}

// writeFile replaces path atomically, readable by the user only.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*") // created 0600
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
