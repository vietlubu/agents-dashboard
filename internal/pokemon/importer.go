package pokemon

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	maxImportBytes = 8 << 20
	maxItemCount   = 1_000_000
	ptbFormat      = "poketokenbar.save"
	ptbSchema      = 2

	backupsToKeep = 5
	backupLayout  = "20060102-150405.000"
)

var (
	errNotSave       = errors.New("not a PokeTokenBar save")
	errNewerSave     = errors.New("save was written by a newer PokeTokenBar")
	errSaveTooLarge  = errors.New("the save file is too large")
	errNoLocalSave   = errors.New("there is no PokeTokenBar save on this machine")
	errUnknownBackup = errors.New("unknown backup")
)

// ImportPreview is what an import would bring in, shown before anything is replaced.
type ImportPreview struct {
	DexCount       int    `json:"dexCount"`
	Candy          int    `json:"candy"`
	Skipped        int    `json:"skipped"` // damaged records that would be left out
	LifetimeTokens int64  `json:"lifetimeTokens"`
	Active         string `json:"active"` // empty for an egg
}

// Backup is one saved copy of the progress.
type Backup struct {
	Name           string `json:"name"`
	SavedAt        int64  `json:"savedAt"`
	DexCount       int    `json:"dexCount"`
	LifetimeTokens int64  `json:"lifetimeTokens"`
}

// decodeSave reads a PokeTokenBar export, or the state file the app keeps for itself. Both
// must carry the progress fields: any other JSON would otherwise decode into an empty state
// and wipe the player's progress. Damaged records are dropped and counted.
func decodeSave(data []byte, roll func() uint64) (State, int, error) {
	if len(data) > maxImportBytes {
		return State{}, 0, errSaveTooLarge
	}
	var envelope struct {
		Format *string         `json:"format"`
		Schema int             `json:"schema"`
		State  json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return State{}, 0, errNotSave
	}
	body := data
	if envelope.Format != nil {
		if *envelope.Format != ptbFormat {
			return State{}, 0, errNotSave
		}
		if envelope.Schema > ptbSchema {
			return State{}, 0, errNewerSave
		}
		body = envelope.State
	}
	var raw struct {
		State
		Used   *int64             `json:"usedSinceInstall"`
		Dex    *[]json.RawMessage `json:"dex"`
		Active json.RawMessage    `json:"active"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || raw.Used == nil || raw.Dex == nil {
		return State{}, 0, errNotSave
	}
	st, skipped := raw.State, 0
	st.UsedSinceInstall = *raw.Used
	for _, item := range *raw.Dex {
		var e DexEntry
		if json.Unmarshal(item, &e) != nil {
			skipped++
			continue
		}
		st.Dex = append(st.Dex, e)
	}
	if len(raw.Active) > 0 && string(raw.Active) != "null" {
		var m Mon
		if json.Unmarshal(raw.Active, &m) == nil {
			st.Active = &m
		} else {
			skipped++
		}
	}
	return st, skipped + cleanState(&st, roll), nil
}

// cleanState is the trust boundary for every state read from a file: afterwards all ids exist,
// paths are real evolution lines and no number can overflow. It returns how many records it
// had to drop.
func cleanState(st *State, roll func() uint64) int {
	st.fillEmpty()
	st.UsedSinceInstall = clampTokens(st.UsedSinceInstall)
	st.SpentTokens = clampTokens(st.SpentTokens)
	st.EggUsage = clampTokens(st.EggUsage)

	inventory := map[string]int{}
	for _, id := range itemIDs {
		if n := min(st.Inventory[id], maxItemCount); n > 0 {
			inventory[id] = n
		}
	}
	st.Inventory = inventory

	skipped := 0
	ids := map[string]bool{}
	entries := make([]DexEntry, 0, len(st.Dex))
	for _, e := range st.Dex {
		if !cleanEntry(&e) {
			skipped++
			continue
		}
		if e.ID == "" || ids[e.ID] {
			e.ID = rand.Text()
		}
		ids[e.ID] = true
		entries = append(entries, e)
	}
	st.Dex = entries

	if m := st.Active; m != nil {
		if len(m.PathIDs) == 0 || speciesByID(m.BaseID) == nil {
			st.Active = nil
			skipped++
		} else {
			cleanMon(m, st, roll)
			if ids[m.Profile.InstanceID] {
				m.Profile.InstanceID = rand.Text()
			}
		}
	}
	// A guarantee belongs to an egg, and only a tier with a capture ceiling can be honoured.
	if st.Active != nil || st.EggTier.captureCeiling() == 0 {
		st.EggTier = ""
	}
	return skipped
}

func cleanMon(m *Mon, st *State, roll func() uint64) {
	m.UsedAtStage = clampTokens(m.UsedAtStage)
	m.Nature = cleanNature(m.Nature)
	if speciesByID(m.DittoDisguise) == nil {
		m.DittoDisguise = 0
	}
	m.PathIDs, m.PlannedPathIDs = unique(m.PathIDs), unique(m.PlannedPathIDs)
	g := &game{save: &save{State: *st}, roll: roll}
	g.normalize(m)
	m.Profile.sanitize()
	m.Profile.enrich(speciesByID(m.currentID()))
}

// cleanEntry repairs one Pokédex record and reports whether it is usable.
func cleanEntry(e *DexEntry) bool {
	e.ChainOrder = unique(e.ChainOrder)
	if len(e.ChainOrder) == 0 || speciesByID(e.BaseID) == nil ||
		!slices.Equal(longestPath(e.ChainOrder, e.BaseID), e.ChainOrder) {
		return false
	}
	e.FinalID = e.ChainOrder[len(e.ChainOrder)-1]
	e.Nature = cleanNature(e.Nature)
	e.Form = resolveLineForm(e.BaseID, e.Form)
	if e.Profile == nil {
		// Older saves have no profile: derive the one PokeTokenBar would.
		h := fnv.New64a()
		fmt.Fprintf(h, "dex:%s:%d", e.ID, e.FinalID)
		r := rarityOf(e.BaseID)
		growth := r.graduationTokens()
		if e.ReleasedAt != nil {
			growth = completedGrowth(r, len(e.ChainOrder), len(e.ChainOrder)-1)
		}
		e.Profile = newProfile(h.Sum64())
		e.Profile.InstanceID = e.ID
		e.Profile.advanceGrowth(growth, r)
	}
	e.Profile.sanitize()
	e.Profile.enrich(speciesByID(e.FinalID))
	return true
}

func cleanNature(n string) string {
	if slices.Contains(natures, n) {
		return n
	}
	return ""
}

func unique(ids []int) []int {
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// readImport returns the state of the given content, or of the local PokeTokenBar save when it
// is empty.
func (c *Companion) readImport(content string) (State, int, error) {
	if content != "" {
		return decodeSave([]byte(content), c.roll)
	}
	f, err := os.Open(c.deps.ImportPath)
	if errors.Is(err, fs.ErrNotExist) || c.deps.ImportPath == "" {
		return State{}, 0, errNoLocalSave
	}
	if err != nil {
		return State{}, 0, fmt.Errorf("open the PokeTokenBar save: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
	if err != nil {
		return State{}, 0, fmt.Errorf("read the PokeTokenBar save: %w", err)
	}
	return decodeSave(data, c.roll)
}

// InspectImport reads a save and changes nothing. Empty content means the local PokeTokenBar.
func (c *Companion) InspectImport(content string) (ImportPreview, error) {
	st, skipped, err := c.readImport(content)
	if err != nil {
		return ImportPreview{}, err
	}
	p := ImportPreview{DexCount: len(st.Dex), Candy: st.Inventory[itemCandy], Skipped: skipped,
		LifetimeTokens: st.UsedSinceInstall}
	if m := st.Active; m != nil {
		p.Active = displayName(m.currentID(), m.Form)
	}
	return p, nil
}

// Import replaces the progress with a PokeTokenBar save after backing up the current one. The
// credit ledger, difficulty and switches belong to this machine and stay.
func (c *Companion) Import(content string) error {
	st, _, err := c.readImport(content)
	if err != nil {
		return err
	}
	// PokeTokenBar keeps its difficulty outside the save, so its default is assumed.
	return c.replaceState(st, defaultPercent, "")
}

// replaceState swaps the progress in, provided the current one could be backed up first. Growth
// banked at another difficulty is repriced, or it would earn levels that are never taken back.
func (c *Companion) replaceState(st State, growthPercent int, keepBackup string) error {
	return c.mutate(func(g *game) error {
		if err := c.writeBackup(keepBackup); err != nil {
			return fmt.Errorf("back up the current progress: %w", err)
		}
		// Windows already rewarded on either side stay rewarded.
		current := g.st()
		st.CandyWindowEpoch = mergeEpochs(st.CandyWindowEpoch, st.CandyGrantTier,
			current.CandyWindowEpoch, current.CandyGrantTier)
		st.CandyGrantTier = mergeTiers(st.CandyGrantTier, current.CandyGrantTier)
		st.CandyFeatureSeeded = st.CandyFeatureSeeded || current.CandyFeatureSeeded
		local := g.save.GrowthPercent
		g.save.State, g.save.GrowthPercent = st, growthPercent
		g.setGrowthPercent(local)
		g.quiet = true
		return nil
	})
}

func mergeTiers(a, b map[string]int) map[string]int {
	out := map[string]int{}
	for _, m := range []map[string]int{a, b} {
		for key, tier := range m {
			out[key] = max(out[key], tier)
		}
	}
	return out
}

// mergeEpochs keeps, per window, the epoch of the side that already rewarded it, or the later
// one when both or neither did.
func mergeEpochs(epochsA map[string]string, tiersA map[string]int, epochsB map[string]string, tiersB map[string]int) map[string]string {
	out := map[string]string{}
	add := func(key string) {
		a, b := epochsA[key], epochsB[key]
		epoch := max(a, b)
		switch grantedA, grantedB := tiersA[key] > 0, tiersB[key] > 0; {
		case grantedA && !grantedB:
			epoch = a
		case grantedB && !grantedA:
			epoch = b
		}
		if epoch != "" {
			out[key] = epoch
		}
	}
	for key := range epochsA {
		add(key)
	}
	for key := range epochsB {
		add(key)
	}
	return out
}

func (c *Companion) backupDir() string { return filepath.Join(c.deps.Dir, "backups") }

// writeBackup copies the current save and keeps the newest few. The one named keep survives:
// it is the one being restored. Callers hold c.mu.
func (c *Companion) writeBackup(keep string) error {
	data, err := json.Marshal(c.save)
	if err != nil {
		return err
	}
	at := c.now().UTC()
	path := ""
	for {
		path = filepath.Join(c.backupDir(), at.Format(backupLayout)+".json")
		if _, err := os.Lstat(path); err != nil {
			break // free, or not usable, which writing reports
		}
		at = at.Add(time.Millisecond)
	}
	if err := writeFile(path, data); err != nil {
		return err
	}
	names := c.backupNames()
	for i, name := range names {
		if i >= backupsToKeep && name != keep {
			_ = os.Remove(filepath.Join(c.backupDir(), name))
		}
	}
	return nil
}

func backupTime(name string) (time.Time, bool) {
	stem, ok := strings.CutSuffix(name, ".json")
	if !ok {
		return time.Time{}, false
	}
	at, err := time.Parse(backupLayout, stem)
	return at, err == nil
}

// backupNames lists backup files, newest first.
func (c *Companion) backupNames() []string {
	entries, _ := os.ReadDir(c.backupDir())
	var names []string
	for _, e := range entries {
		if _, ok := backupTime(e.Name()); ok && e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	return names
}

func (c *Companion) readBackup(name string) (*save, error) {
	data, err := os.ReadFile(filepath.Join(c.backupDir(), name))
	if err != nil {
		return nil, err
	}
	return c.parseSave(data)
}

// Backups lists the readable backups, newest first.
func (c *Companion) Backups() ([]Backup, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Backup{}
	for _, name := range c.backupNames() {
		s, err := c.readBackup(name)
		if err != nil {
			c.deps.Log.Warn("cannot read a companion backup", "name", name, "error", err)
			continue
		}
		at, _ := backupTime(name)
		out = append(out, Backup{Name: name, SavedAt: at.UnixMilli(), DexCount: len(s.State.Dex),
			LifetimeTokens: s.State.UsedSinceInstall})
	}
	return out, nil
}

// Restore puts a backup's progress back, after backing up the current one. Only names listed
// by Backups are accepted, so the frontend can never name an arbitrary file.
func (c *Companion) Restore(name string) error {
	c.mu.Lock()
	known := slices.Contains(c.backupNames(), name)
	c.mu.Unlock()
	if !known {
		return errUnknownBackup
	}
	s, err := c.readBackup(name)
	if err != nil {
		return fmt.Errorf("read the backup: %w", err)
	}
	return c.replaceState(s.State, s.GrowthPercent, name)
}
