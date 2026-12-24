package pokemon

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	spriteSource   = "https://raw.githubusercontent.com/PokeAPI/sprites/master/sprites"
	maxSpriteBytes = 2 << 20
)

var (
	pokemonSpritePath = regexp.MustCompile(`^pokemon/([1-9][0-9]{0,2})\.(gif|png)$`)
	itemSprites       = []string{"rare-candy", "shiny-charm"}
)

// sprite names one image: the cache file it lives in and its path at the source. Both are built
// from known ids and catalog names, never from request text.
type sprite struct{ file, source string }

func eggSprite() sprite { return sprite{file: "egg.png", source: "pokemon/egg.png"} }

func pokemonSprite(id int, form string, animated, shiny bool) sprite {
	form = resolveForm(id, form)
	key, dir := assetName(id, form)+"-", "pokemon/"
	if animated {
		dir += "versions/generation-v/black-white/animated/"
	}
	if shiny {
		key += "sh"
		dir += "shiny/"
	}
	if animated {
		return sprite{file: key + "a.gif", source: dir + assetName(id, form) + ".gif"}
	}
	return sprite{file: key + "s.png", source: dir + staticAssetName(id, form) + ".png"}
}

// parseSprite resolves a request below /sprites/.
func parseSprite(r *http.Request) (sprite, bool) {
	path := strings.TrimPrefix(r.URL.Path, "/sprites/")
	if path == "egg.png" {
		return eggSprite(), true
	}
	if name, ok := strings.CutPrefix(path, "item/"); ok {
		at := slices.Index(itemSprites, strings.TrimSuffix(name, ".png"))
		if at < 0 || !strings.HasSuffix(name, ".png") {
			return sprite{}, false
		}
		return sprite{file: "item-" + itemSprites[at] + ".png", source: "items/" + itemSprites[at] + ".png"}, true
	}
	match := pokemonSpritePath.FindStringSubmatch(path)
	if match == nil {
		return sprite{}, false
	}
	id, _ := strconv.Atoi(match[1])
	if speciesByID(id) == nil {
		return sprite{}, false
	}
	query := r.URL.Query()
	return pokemonSprite(id, query.Get("form"), match[2] == "gif", query.Get("shiny") == "1"), true
}

// spriteStore downloads sprites on first use and keeps them on disk.
type spriteStore struct {
	dir    string
	source string
	client *http.Client
	slots  chan struct{} // bounds parallel downloads
}

func newSpriteStore(dir string) *spriteStore {
	return &spriteStore{dir: dir, source: spriteSource, client: &http.Client{Timeout: 20 * time.Second},
		slots: make(chan struct{}, 8)}
}

func (s *spriteStore) get(ctx context.Context, sp sprite) ([]byte, error) {
	path := filepath.Join(s.dir, sp.file)
	if data, err := os.ReadFile(path); err == nil {
		return data, nil
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.source+"/"+sp.source, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download sprite: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download sprite %s: status %d", sp.source, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSpriteBytes+1))
	if err != nil {
		return nil, fmt.Errorf("download sprite: %w", err)
	}
	// A captive portal answers 200 with a web page; that must not be cached.
	if len(data) > maxSpriteBytes || !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return nil, fmt.Errorf("download sprite %s: not a sprite", sp.source)
	}
	if err := writeFile(path, data); err != nil {
		return nil, fmt.Errorf("cache sprite: %w", err)
	}
	return data, nil
}

// SpriteMiddleware answers /sprites/ requests and passes everything else on.
func (c *Companion) SpriteMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/sprites/") {
			next.ServeHTTP(w, r)
			return
		}
		sp, ok := parseSprite(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := c.sprites.get(r.Context(), sp)
		if err != nil {
			http.Error(w, "sprite unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(data))
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write(data)
	})
}
