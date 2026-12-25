//go:build !server

package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/pokemon"
	"github.com/vietlubu/agents-dashboard/internal/store"
)

func TestStatusShape(t *testing.T) {
	now := time.Unix(1766560000, 0)
	tot := store.Totals{Total: 164200000, Input: 1000, Output: 900000, CacheRead: 3000, CostUSD: 112.5}
	rows := []store.BreakdownRow{{Key: "omp", Total: 120000000, CostUSD: 80.25}}
	mon := &pokemon.TrayState{Name: "Fearow", Level: 56, Final: true, Used: 500000000,
		Threshold: 750000000, Available: 1200000000, SpriteIcon: true, IconKey: "22-s.png"}
	sprite := &statusSprite{Frames: []string{"/icons/0.png", "/icons/1.png"}, Size: 105, FrameMs: 210}
	egg := &pokemon.TrayState{Egg: true, Used: 1000, Threshold: 5000000}

	for name, tc := range map[string]struct {
		st   statusJSON
		want string
	}{
		"pokemon": {buildStatus(now, tot, rows, 2, "agent", mon, sprite), `{"version":1,"updatedAt":1766560000,"activeSessions":2,"sleepMode":"agent",` +
			`"today":{"tokens":164200000,"input":1000,"output":900000,"cacheHit":75,"cost":112.5},` +
			`"harnesses":[{"name":"omp","tokens":120000000,"cost":80.25}],` +
			`"pokemon":{"egg":false,"name":"Fearow","level":56,"shiny":false,"final":true,"used":500000000,"threshold":750000000,"available":1200000000},` +
			`"sprite":{"frames":["/icons/0.png","/icons/1.png"],"size":105,"frameMs":210}}`},
		"egg": {buildStatus(now, store.Totals{}, nil, 0, "off", egg, nil), `{"version":1,"updatedAt":1766560000,"activeSessions":0,"sleepMode":"off",` +
			`"today":{"tokens":0,"input":0,"output":0,"cacheHit":0,"cost":0},"harnesses":[],` +
			`"pokemon":{"egg":true,"name":"","level":0,"shiny":false,"final":false,"used":1000,"threshold":5000000,"available":0},` +
			`"sprite":null}`},
		"unreadable companion": {buildStatus(now, store.Totals{}, []store.BreakdownRow{}, 0, "off", nil, nil),
			`{"version":1,"updatedAt":1766560000,"activeSessions":0,"sleepMode":"off",` +
				`"today":{"tokens":0,"input":0,"output":0,"cacheHit":0,"cost":0},"harnesses":[],"pokemon":null,"sprite":null}`},
	} {
		got, err := json.Marshal(tc.st)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tc.want)
		}
	}
}

// The bar may still be playing the previous sprite, so it survives one change and no more.
func TestExportFramesKeepsPrevious(t *testing.T) {
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewNRGBA(image.Rect(0, 0, 120, 120))); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	frames := []pokemon.Frame{{PNG: pic.Bytes(), Delay: 200 * time.Millisecond}, {PNG: pic.Bytes(), Delay: 300 * time.Millisecond}}
	keep := ""
	var sprite *statusSprite
	for _, key := range []string{"a.anim", "b.still", "c.anim"} {
		var err error
		if sprite, err = exportFrames(root, key, keep, frames); err != nil {
			t.Fatal(err)
		}
		keep = key
	}
	for key, want := range map[string]bool{"a.anim": false, "b.still": true, "c.anim": true} {
		if _, err := os.Stat(filepath.Join(root, key)); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", key, err == nil, want)
		}
	}
	if sprite.Size != 120 || sprite.FrameMs != 250 || len(sprite.Frames) != 2 {
		t.Errorf("sprite = %+v, want 2 frames of 120 px at 250 ms", sprite)
	}
	for _, f := range sprite.Frames {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("frame %s: %v", f, err)
		}
	}
	if still, err := exportFrames(root, "d.still", keep, frames[:1]); err != nil || still.FrameMs != 0 {
		t.Errorf("a still sprite = %+v, %v; want frameMs 0", still, err)
	}
}

func TestWriteStatusReplaces(t *testing.T) {
	dir := t.TempDir()
	for _, active := range []int64{1, 2} {
		if err := writeStatus(dir, statusJSON{Version: 1, ActiveSessions: active}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, statusName))
	if err != nil {
		t.Fatal(err)
	}
	var got statusJSON
	if err := json.Unmarshal(data, &got); err != nil || got.ActiveSessions != 2 {
		t.Errorf("status = %s, %v; want the second write", data, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("directory holds %d entries, want status.json alone", len(entries))
	}
}
