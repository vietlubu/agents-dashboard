package pokemon

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"slices"
	"time"
)

// Frame is one picture of the menu-bar icon and how long it stays up.
type Frame struct {
	PNG   []byte
	Delay time.Duration
}

// TrayState is what the menu bar shows. IconKey changes whenever the sprite does. Used never
// exceeds Threshold; Final means the next milestone is graduation rather than evolution.
type TrayState struct {
	Egg        bool
	Name       string
	Level      int
	Percent    int
	Shiny      bool
	Final      bool
	Used       int64
	Threshold  int64
	Available  int64
	SpriteIcon bool
	IconKey    string
}

// currentSprite is the image of whatever is being raised. Eggs only have a still one.
func (g *game) currentSprite(animated bool) sprite {
	if m := g.st().Active; m != nil {
		return pokemonSprite(m.currentID(), m.Form, animated, m.showsShiny())
	}
	return eggSprite()
}

// TrayState reads the state for the menu bar. It never touches the network.
func (c *Companion) TrayState() (TrayState, error) {
	var out TrayState
	err := c.peek(func(g *game) error {
		st := g.st()
		used, total := st.EggUsage, g.eggThreshold()
		out = TrayState{Egg: true, Available: st.available(), SpriteIcon: g.save.SpriteIcon,
			IconKey: g.currentSprite(false).file}
		if m := st.Active; m != nil {
			used, total = m.UsedAtStage, g.stageThreshold(m, m.StageIndex)
			out.Egg, out.Name, out.Level = false, displayName(m.currentID(), m.Form), m.Profile.Level
			out.Shiny, out.Final = m.showsShiny(), m.atFinalForm()
		}
		out.Used, out.Threshold = min(used, total), total
		out.Percent = int(out.Used * 100 / total)
		return nil
	})
	return out, err
}

// TrayFrames renders the menu-bar icon: one still picture when minDelay is 0, else the sprite's
// animation when available, never showing a picture for less than minDelay. Pictures keep the
// sprite's own pixels, scaled by a whole factor until a side is at least minSide.
func (c *Companion) TrayFrames(ctx context.Context, minDelay time.Duration, minSide int) ([]Frame, error) {
	if minDelay > 0 {
		// shortcut: any failure falls back to the still, so a sprite first seen offline stays still
		// until it changes or the app restarts; tell a missing GIF from a failed download if that matters.
		if frames, err := c.animatedFrames(ctx, minDelay, minSide); err == nil {
			return frames, nil
		}
	}
	still, err := c.stillIcon(ctx, 0, minSide)
	if err != nil {
		return nil, err
	}
	return []Frame{{PNG: still}}, nil
}

func (c *Companion) animatedFrames(ctx context.Context, minDelay time.Duration, minSide int) ([]Frame, error) {
	data, err := c.spriteData(ctx, true)
	if err != nil {
		return nil, err
	}
	anim, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode animated sprite: %w", err)
	}
	pictures, delays := composeGIF(anim, minDelay)
	// One crop for every picture, or the sprite would jump around and change size.
	var content image.Rectangle
	for _, p := range pictures {
		content = content.Union(opaqueBounds(p))
	}
	frames := make([]Frame, len(pictures))
	for i, p := range pictures {
		icon, err := encodeIcon(p, content, 0, minSide)
		if err != nil {
			return nil, err
		}
		frames[i] = Frame{PNG: icon, Delay: delays[i]}
	}
	return frames, nil
}

// composeGIF turns a GIF's partial frames into whole pictures, dropping those that would show
// for less than minDelay. A dropped picture's time goes to the one before it.
func composeGIF(anim *gif.GIF, minDelay time.Duration) ([]*image.NRGBA, []time.Duration) {
	canvas := image.NewNRGBA(image.Rect(0, 0, anim.Config.Width, anim.Config.Height))
	clone := func() *image.NRGBA {
		c := *canvas
		c.Pix = slices.Clone(canvas.Pix)
		return &c
	}
	var pictures []*image.NRGBA
	var delays []time.Duration
	for i, frame := range anim.Image {
		var before *image.NRGBA
		if anim.Disposal[i] == gif.DisposalPrevious {
			before = clone()
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		if last := len(delays) - 1; last < 0 || delays[last] >= minDelay {
			pictures, delays = append(pictures, clone()), append(delays, 0)
		}
		delays[len(delays)-1] += time.Duration(anim.Delay[i]) * 10 * time.Millisecond
		switch anim.Disposal[i] {
		case gif.DisposalBackground:
			draw.Draw(canvas, frame.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = before
		}
	}
	if last := len(delays) - 1; last >= 0 {
		delays[last] = max(delays[last], minDelay)
	}
	return pictures, delays
}

// spriteData loads the image of whatever is being raised.
func (c *Companion) spriteData(ctx context.Context, animated bool) ([]byte, error) {
	var sp sprite
	if err := c.peek(func(g *game) error { sp = g.currentSprite(animated); return nil }); err != nil {
		return nil, err
	}
	return c.sprites.get(ctx, sp)
}

// IconPNG renders the current sprite as a square icon, cropped to its content. Size 0 keeps the
// sprite's own pixels; any other size scales it by a whole factor inside a 10% margin.
func (c *Companion) IconPNG(ctx context.Context, size int) ([]byte, error) {
	return c.stillIcon(ctx, size, 0)
}

func (c *Companion) stillIcon(ctx context.Context, size, minSide int) ([]byte, error) {
	data, err := c.spriteData(ctx, false)
	if err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode sprite: %w", err)
	}
	return encodeIcon(src, opaqueBounds(src), size, minSide)
}

func encodeIcon(src image.Image, content image.Rectangle, size, minSide int) ([]byte, error) {
	var out bytes.Buffer
	if err := png.Encode(&out, squareIcon(src, content, size, minSide)); err != nil {
		return nil, fmt.Errorf("encode icon: %w", err)
	}
	return out.Bytes(), nil
}

// squareIcon centres the content on a square. Size 0 fits the square to the content, scaled by the
// smallest whole factor that makes a side at least minSide; any other size scales it by a whole
// factor inside a 10% margin.
func squareIcon(src image.Image, content image.Rectangle, size, minSide int) *image.NRGBA {
	side := max(content.Dx(), content.Dy(), 1)
	scale := 1
	if size == 0 {
		scale = max(1, (minSide+side-1)/side)
		size = side * scale
	} else {
		scale = max(1, size*8/10/side)
	}
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	left, top := (size-content.Dx()*scale)/2, (size-content.Dy()*scale)/2
	for y := range content.Dy() {
		for x := range content.Dx() {
			cell := image.Rect(0, 0, scale, scale).Add(image.Pt(left+x*scale, top+y*scale))
			pixel := color.NRGBAModel.Convert(src.At(content.Min.X+x, content.Min.Y+y))
			draw.Draw(out, cell, image.NewUniform(pixel), image.Point{}, draw.Src)
		}
	}
	return out
}

// opaqueBounds is the smallest rectangle holding every visible pixel.
func opaqueBounds(img image.Image) image.Rectangle {
	var out image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}
