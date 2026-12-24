package pokemon

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/png"
)

// TrayState is what the menu bar shows. IconKey changes whenever the sprite does.
type TrayState struct {
	Egg        bool
	Name       string
	Level      int
	Percent    int
	SpriteIcon bool
	IconKey    string
}

// currentSprite is the still image of whatever is being raised.
func (g *game) currentSprite() sprite {
	if m := g.st().Active; m != nil {
		return pokemonSprite(m.currentID(), m.Form, false, m.showsShiny())
	}
	return eggSprite()
}

// TrayState reads the state for the menu bar. It never touches the network.
func (c *Companion) TrayState() (TrayState, error) {
	var out TrayState
	err := c.peek(func(g *game) error {
		st := g.st()
		used, total := st.EggUsage, g.eggThreshold()
		out = TrayState{Egg: true, SpriteIcon: g.save.SpriteIcon, IconKey: g.currentSprite().file}
		if m := st.Active; m != nil {
			used, total = m.UsedAtStage, g.stageThreshold(m, m.StageIndex)
			out.Egg, out.Name, out.Level = false, displayName(m.currentID(), m.Form), m.Profile.Level
		}
		out.Percent = int(min(used, total) * 100 / total)
		return nil
	})
	return out, err
}

// IconPNG renders the current sprite as a square icon, cropped to its content. Size 0 keeps the
// sprite's own pixels; any other size scales it by a whole factor inside a 10% margin.
func (c *Companion) IconPNG(ctx context.Context, size int) ([]byte, error) {
	var sp sprite
	if err := c.peek(func(g *game) error { sp = g.currentSprite(); return nil }); err != nil {
		return nil, err
	}
	data, err := c.sprites.get(ctx, sp)
	if err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode sprite: %w", err)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, squareIcon(src, size)); err != nil {
		return nil, fmt.Errorf("encode icon: %w", err)
	}
	return out.Bytes(), nil
}

func squareIcon(src image.Image, size int) *image.NRGBA {
	content := opaqueBounds(src)
	side := max(content.Dx(), content.Dy(), 1)
	scale := 1
	if size == 0 {
		size = side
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
