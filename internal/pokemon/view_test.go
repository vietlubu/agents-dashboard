package pokemon

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestViewKeepsTheDisguise(t *testing.T) {
	f := openFixture(t)
	if err := f.mutate(func(g *game) error {
		m := raise(g, 21, 22)
		m.DittoDisguise, m.IsShiny = 21, true
		g.st().Inventory[itemCandy] = 2
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	v, err := f.View()
	if err != nil {
		t.Fatal(err)
	}
	a := v.Active
	if v.Egg != nil || a == nil || a.Name != "Spearow" || a.Shiny || a.Precious || len(a.Line) != 2 {
		t.Fatalf("active = %+v", a)
	}
	if len(v.Log) != 1 || !v.Log[0].Raising || v.Log[0].Shiny || len(v.Dex) != 1 || v.Dex[0].Shiny {
		t.Errorf("log = %+v, dex = %+v", v.Log, v.Dex)
	}
	if len(v.Bag) != 1 || v.Bag[0].MaxUse != 2 {
		t.Errorf("bag = %+v", v.Bag)
	}
	d, err := f.Species(21)
	if err != nil || len(d.Individuals) != 1 || d.Individuals[0].Entry.Shiny || !d.Individuals[0].Entry.Raising {
		t.Errorf("species = %+v, %v", d, err)
	}
	if _, err := f.Species(22); err != errNotOwned {
		t.Errorf("a planned form is readable: %v", err)
	}
}

func TestSquareIcon(t *testing.T) {
	red := color.NRGBA{R: 255, A: 255}
	src := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	for x := 30; x < 50; x++ { // 20 wide, 10 high, off centre
		for y := 70; y < 80; y++ {
			src.Set(x, y, red)
		}
	}
	if small := squareIcon(src, opaqueBounds(src), 0, 0); small.Bounds().Dx() != 20 || opaqueBounds(small) != image.Rect(0, 5, 20, 15) {
		t.Errorf("tray icon: %v holding %v", small.Bounds(), opaqueBounds(small))
	}
	// 41 pixels a side need a whole factor of 3, so no pixel is smeared across two.
	if bar := squareIcon(src, opaqueBounds(src), 0, 41); bar.Bounds().Dx() != 60 || opaqueBounds(bar) != image.Rect(0, 15, 60, 45) {
		t.Errorf("status bar icon: %v holding %v", bar.Bounds(), opaqueBounds(bar))
	}
	big := squareIcon(src, opaqueBounds(src), 512, 0) // 409 usable pixels hold a scale of 20
	if got := opaqueBounds(big); big.Bounds().Dx() != 512 || got != image.Rect(56, 156, 456, 356) {
		t.Errorf("dock icon: %v holding %v", big.Bounds(), got)
	}
	if empty := squareIcon(image.NewNRGBA(image.Rect(0, 0, 4, 4)), image.Rectangle{}, 0, 0); empty.Bounds().Dx() != 1 {
		t.Errorf("an empty sprite gives %v", empty.Bounds())
	}
}

// A dot moves right one pixel every 50 ms, each frame clearing the one before.
func TestTrayFrames(t *testing.T) {
	anim := &gif.GIF{Config: image.Config{Width: 10, Height: 10}}
	for x := range 5 {
		dot := image.NewPaletted(image.Rect(2+x, 3, 3+x, 4), color.Palette{color.Transparent, color.Black})
		dot.Pix[0] = 1
		anim.Image = append(anim.Image, dot)
		anim.Delay = append(anim.Delay, 5)
		anim.Disposal = append(anim.Disposal, gif.DisposalBackground)
	}
	var animated, still bytes.Buffer
	if err := gif.EncodeAll(&animated, anim); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&still, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	hasGIF := true
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !strings.HasSuffix(r.URL.Path, ".gif"):
			_, _ = w.Write(still.Bytes())
		case hasGIF:
			_, _ = w.Write(animated.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer source.Close()
	open := func() *fixture {
		f := openFixture(t)
		f.sprites.source = source.URL
		if err := f.Import(sampleRaw); err != nil {
			t.Fatal(err)
		}
		return f
	}

	f := open()
	frames, err := f.TrayFrames(t.Context(), 100*time.Millisecond, 0)
	if err != nil || len(frames) != 3 {
		t.Fatalf("%d frames, %v; want 3", len(frames), err)
	}
	for i, frame := range frames {
		img, err := png.Decode(bytes.NewReader(frame.PNG))
		if err != nil {
			t.Fatal(err)
		}
		// Shared 5x1 crop centred in a 5x5 square: only the dot of frames 0, 2 and 4.
		want := image.Rect(2*i, 2, 2*i+1, 3)
		if img.Bounds().Dx() != 5 || opaqueBounds(img) != want || frame.Delay != 100*time.Millisecond {
			t.Errorf("frame %d: %v holding %v for %v, want %v", i, img.Bounds(), opaqueBounds(img), frame.Delay, want)
		}
	}
	if frames, err := f.TrayFrames(t.Context(), 0, 0); err != nil || len(frames) != 1 {
		t.Errorf("still icon: %d frames, %v", len(frames), err)
	}
	hasGIF = false
	if frames, err := open().TrayFrames(t.Context(), 100*time.Millisecond, 0); err != nil || len(frames) != 1 {
		t.Errorf("a sprite without animation: %d frames, %v", len(frames), err)
	}
}

func TestLogOrder(t *testing.T) {
	f := openFixture(t)
	if err := f.Import(sampleRaw); err != nil {
		t.Fatal(err)
	}
	v, err := f.View()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range v.Log {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, " "); got != "Spearow Golurk Raichu" {
		t.Errorf("log = %s, want the raised one, then newest first", got)
	}
	if last := v.Shop[len(v.Shop)-1]; last.ID != itemCharm || last.MaxBuy != 0 {
		t.Errorf("an owned charm is not last: %+v", v.Shop)
	}
}

func TestSpriteHandler(t *testing.T) {
	var requests []string
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/9.png"):
			_, _ = w.Write([]byte("<html>please sign in</html>"))
		case strings.HasSuffix(r.URL.Path, "/8.png"):
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte("GIF89a sprite"))
		}
	}))
	defer source.Close()
	f := openFixture(t)
	f.sprites.source = source.URL
	handler := f.SpriteMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	for _, path := range []string{"/sprites/pokemon/650.gif", "/sprites/pokemon/0.png", "/sprites/pokemon/01.png",
		"/sprites/pokemon/25.svg", "/sprites/../state.json", "/sprites/pokemon/../../state.json",
		"/sprites/item/master-ball.png", "/sprites/item/rare-candy", "/sprites/"} {
		if code := get(path).Code; code != http.StatusNotFound {
			t.Errorf("%s = %d", path, code)
		}
	}
	if len(requests) != 0 {
		t.Fatalf("a refused path reached the network: %v", requests)
	}
	if code := get("/index.html").Code; code != http.StatusTeapot {
		t.Errorf("other paths = %d, want them passed on", code)
	}

	for range 2 {
		w := get("/sprites/pokemon/479.gif?form=heat&shiny=1")
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/gif" ||
			!strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("sprite = %d %v", w.Code, w.Header())
		}
	}
	get("/sprites/pokemon/479.png?form=heat")
	get("/sprites/pokemon/479.png?form=../../etc")
	want := "/pokemon/versions/generation-v/black-white/animated/shiny/479-heat.gif /pokemon/10008.png /pokemon/479.png"
	if got := strings.Join(requests, " "); got != want {
		t.Errorf("requests = %s\nwant %s", got, want)
	}

	for _, path := range []string{"/sprites/pokemon/9.png", "/sprites/pokemon/8.png"} {
		if code := get(path).Code; code != http.StatusBadGateway {
			t.Errorf("%s = %d", path, code)
		}
	}
	files, _ := os.ReadDir(f.sprites.dir)
	if len(files) != 3 {
		t.Errorf("cached %d files, want 3", len(files))
	}
}
