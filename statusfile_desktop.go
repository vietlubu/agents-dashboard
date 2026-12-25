//go:build !server

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/pokemon"
	"github.com/vietlubu/agents-dashboard/internal/service"
	"github.com/vietlubu/agents-dashboard/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// statusTick keeps status.json far younger than the 300 s after which the bar thinks the app crashed.
const statusTick = 30 * time.Second

// statusFrameMin is the shortest picture the bar is promised to play.
const statusFrameMin = 200 * time.Millisecond

// statusMinSide keeps sprites crisp at the bar's 26 pt on a 2x display (52 px), scaled by whole factors.
const statusMinSide = 104

const statusName = "status.json"

// statusFile publishes today's usage and the companion as <Home>/status.json for the SketchyBar
// item, which reads the file instead of asking the app.
type statusFile struct {
	deps *service.Deps
	dir  string
	kick chan struct{}

	// Used by run only.
	failing   bool          // a failure was logged and nothing has been written since
	spriteKey string        // icon directory of sprite
	sprite    *statusSprite // the frames last exported
}

type statusJSON struct {
	Version        int             `json:"version"`
	UpdatedAt      int64           `json:"updatedAt"`
	ActiveSessions int64           `json:"activeSessions"`
	SleepMode      string          `json:"sleepMode"`
	Today          statusToday     `json:"today"`
	Harnesses      []statusHarness `json:"harnesses"`
	Pokemon        *statusPokemon  `json:"pokemon"`
	Sprite         *statusSprite   `json:"sprite"`
}

type statusToday struct {
	Tokens   int64   `json:"tokens"`
	Input    int64   `json:"input"`
	Output   int64   `json:"output"`
	CacheHit float64 `json:"cacheHit"`
	Cost     float64 `json:"cost"`
}

type statusHarness struct {
	Name   string  `json:"name"`
	Tokens int64   `json:"tokens"`
	Cost   float64 `json:"cost"`
}

type statusPokemon struct {
	Egg       bool   `json:"egg"`
	Name      string `json:"name"`
	Level     int    `json:"level"`
	Shiny     bool   `json:"shiny"`
	Final     bool   `json:"final"`
	Used      int64  `json:"used"`
	Threshold int64  `json:"threshold"`
	Available int64  `json:"available"`
}

type statusSprite struct {
	Frames  []string `json:"frames"`
	Size    int      `json:"size"`
	FrameMs int64    `json:"frameMs"`
}

// startStatusFile writes the status file until the app shuts down, then removes it so the bar
// knows the app is gone.
func startStatusFile(app *application.App, deps *service.Deps) {
	s := &statusFile{deps: deps, dir: deps.Cfg.Home, kick: make(chan struct{}, 1)}
	if abs, err := filepath.Abs(s.dir); err == nil {
		s.dir = abs // the bar is handed absolute frame paths
	}
	kick := func(*application.CustomEvent) {
		select {
		case s.kick <- struct{}{}:
		default:
		}
	}
	offs := []func(){
		app.Event.On(service.EventSyncDone, kick),
		app.Event.On(service.EventPokemonChanged, kick),
		app.Event.On(service.EventSettingsSaved, kick),
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.run(ctx)
	}()
	app.OnShutdown(func() {
		for _, off := range offs {
			off()
		}
		cancel()
		<-done // a write still in flight would bring the file back
		if err := os.Remove(filepath.Join(s.dir, statusName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			deps.Log.Warn("cannot remove the status file", "error", err)
		}
	})
}

func (s *statusFile) run(ctx context.Context) {
	ticker := time.NewTicker(statusTick)
	defer ticker.Stop()
	for {
		s.write(ctx)
		select {
		case <-ticker.C:
		case <-s.kick:
		case <-ctx.Done():
			return
		}
	}
}

// write publishes once. A failure keeps the previous file and is logged once per streak.
func (s *statusFile) write(ctx context.Context) {
	err := s.publish(ctx)
	switch {
	case err == nil:
		s.failing = false
	case ctx.Err() != nil: // shutting down
	case !s.failing:
		s.failing = true
		s.deps.Log.Warn("cannot write the status file", "error", err)
	}
}

func (s *statusFile) publish(ctx context.Context) error {
	snap := s.deps.Cfg.Snapshot()
	loc := snap.Location
	if loc == nil {
		loc = time.UTC
	}
	now := time.Now()
	day := now.In(loc)
	q := store.RangeQuery{
		FromMs: time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc).UnixMilli(),
		ToMs:   time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc).UnixMilli(),
	}
	tot, err := s.deps.DB.Totals(ctx, q, loc)
	if err != nil {
		return fmt.Errorf("read today's totals: %w", err)
	}
	rows, err := s.deps.DB.Breakdown(ctx, q, loc, store.DimHarness, 3)
	if err != nil {
		return fmt.Errorf("read today's harnesses: %w", err)
	}
	active, err := s.deps.DB.ActiveSessionCount(ctx, now.UnixMilli()-snap.SleepActiveWindow.Milliseconds())
	if err != nil {
		return fmt.Errorf("count active sessions: %w", err)
	}
	var mon *pokemon.TrayState
	if st, err := s.deps.Pokemon.TrayState(); err == nil {
		mon = &st
	}
	return writeStatus(s.dir, buildStatus(now, tot, rows, active, snap.SleepMode, mon, s.loadSprite(ctx, mon)))
}

// buildStatus is the file's content. A nil mon means the companion cannot be read.
func buildStatus(now time.Time, tot store.Totals, rows []store.BreakdownRow, active int64,
	sleepMode string, mon *pokemon.TrayState, sprite *statusSprite) statusJSON {
	out := statusJSON{
		Version: 1, UpdatedAt: now.Unix(), ActiveSessions: active, SleepMode: sleepMode,
		Today: statusToday{Tokens: tot.Total, Input: tot.Input, Output: tot.Output,
			CacheHit: cacheHitRate(tot), Cost: tot.CostUSD},
		Harnesses: make([]statusHarness, 0, len(rows)),
		Sprite:    sprite,
	}
	for _, r := range rows {
		out.Harnesses = append(out.Harnesses, statusHarness{Name: r.Key, Tokens: r.Total, Cost: r.CostUSD})
	}
	if mon != nil {
		out.Pokemon = &statusPokemon{Egg: mon.Egg, Name: mon.Name, Level: mon.Level, Shiny: mon.Shiny,
			Final: mon.Final, Used: mon.Used, Threshold: mon.Threshold, Available: mon.Available}
	}
	return out
}

// writeStatus replaces the file in one rename, so the bar never reads half of it.
func writeStatus(dir string, st statusJSON) error {
	data, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encode status: %w", err)
	}
	tmp := filepath.Join(dir, statusName+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write status file: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, statusName)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace status file: %w", err)
	}
	return nil
}

// loadSprite returns the frames the bar should play, exporting them only when the sprite changed.
// Nil when sprites are off or cannot be loaded; the next write tries again.
func (s *statusFile) loadSprite(ctx context.Context, mon *pokemon.TrayState) *statusSprite {
	if mon == nil || !mon.SpriteIcon {
		return nil
	}
	minDelay, mode := time.Duration(0), "still"
	if animateTray() {
		minDelay, mode = statusFrameMin, "anim"
	}
	key := iconDirName(mon.IconKey, mode)
	if key == s.spriteKey {
		return s.sprite
	}
	// Loading may download the sprite.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	frames, err := s.deps.Pokemon.TrayFrames(ctx, minDelay, statusMinSide)
	if err != nil {
		return nil
	}
	sprite, err := exportFrames(filepath.Join(s.dir, "pokemon", "icons"), key, s.spriteKey, frames)
	if err != nil {
		return nil
	}
	s.spriteKey, s.sprite = key, sprite
	return sprite
}

// iconDirName turns an icon key such as "22-s.png" into a directory name of its own for each mode.
func iconDirName(iconKey, mode string) string {
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '_'
	}, strings.TrimSuffix(iconKey, filepath.Ext(iconKey)))
	return safe + "." + mode
}

// exportFrames writes frames to root/key/<n>.png, then removes every other directory but keep,
// which the bar may still be playing.
func exportFrames(root, key, keep string, frames []pokemon.Frame) (*statusSprite, error) {
	if len(frames) == 0 {
		return nil, errors.New("export sprite: no frames")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(frames[0].PNG))
	if err != nil {
		return nil, fmt.Errorf("read sprite size: %w", err)
	}
	dir := filepath.Join(root, key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create sprite directory: %w", err)
	}
	out := &statusSprite{Frames: make([]string, len(frames)), Size: cfg.Width}
	var total time.Duration
	for i, f := range frames {
		out.Frames[i] = filepath.Join(dir, strconv.Itoa(i)+".png")
		if err := os.WriteFile(out.Frames[i], f.PNG, 0o644); err != nil {
			return nil, fmt.Errorf("write sprite frame: %w", err)
		}
		total += f.Delay
	}
	if len(frames) > 1 {
		out.FrameMs = (total / time.Duration(len(frames))).Milliseconds()
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if name := e.Name(); name != key && name != keep {
			_ = os.RemoveAll(filepath.Join(root, name))
		}
	}
	return out, nil
}
