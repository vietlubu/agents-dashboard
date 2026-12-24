package pokemon

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Inventory ids, shared with PokeTokenBar saves.
const (
	itemCandy = "rareCandy"
	itemMint  = "mint"
	itemCharm = "shinyCharm"
)

var itemIDs = []string{itemCandy, itemMint, itemCharm}

// State is the companion's progress. The JSON keys are PokeTokenBar's, so its saves decode
// straight into this type.
type State struct {
	UsedSinceInstall   int64             `json:"usedSinceInstall"`
	SpentTokens        int64             `json:"spentTokens"`
	EggUsage           int64             `json:"eggUsage"`
	EggTier            Rarity            `json:"eggTier,omitempty"` // guaranteed minimum; empty = none
	Active             *Mon              `json:"active,omitempty"`  // nil = an egg
	Dex                []DexEntry        `json:"dex"`
	CollectedFinals    []string          `json:"collectedFinals"` // "<base>:<final>"
	Inventory          map[string]int    `json:"inventory"`
	CandyGrantTier     map[string]int    `json:"candyGrantTier"`
	CandyWindowEpoch   map[string]string `json:"candyWindowEpoch"`
	CandyFeatureSeeded bool              `json:"candyFeatureSeeded"`
}

// Mon is the Pokémon being raised.
type Mon struct {
	BaseID         int      `json:"baseID"`
	PathIDs        []int    `json:"pathIDs"`        // forms reached so far
	PlannedPathIDs []int    `json:"plannedPathIDs"` // whole line, branches chosen at hatch
	StageIndex     int      `json:"stageIndex"`
	UsedAtStage    int64    `json:"usedAtStage"`
	IsShiny        bool     `json:"isShiny"`
	Nature         string   `json:"nature,omitempty"`
	Form           string   `json:"form,omitempty"`
	Profile        *Profile `json:"profile,omitempty"`
	HasGrowthBoost bool     `json:"hasGrowthBoost"`
	DittoDisguise  int      `json:"dittoDisguise,omitempty"` // the species a Ditto hatched as
	DittoRevealed  bool     `json:"dittoRevealed"`
}

// DexEntry is one individual that graduated or was released.
type DexEntry struct {
	ID         string    `json:"id"`
	BaseID     int       `json:"baseID"`
	FinalID    int       `json:"finalID"`
	ChainOrder []int     `json:"chainOrder"`
	CaughtAt   *saveTime `json:"caughtAt,omitempty"`
	ReleasedAt *saveTime `json:"releasedAt,omitempty"` // nil = graduated
	IsShiny    bool      `json:"isShiny"`
	Nature     string    `json:"nature,omitempty"`
	Form       string    `json:"form,omitempty"`
	Profile    *Profile  `json:"profile,omitempty"`
}

// saveTime reads both date encodings PokeTokenBar writes: its local state file stores seconds
// since 2001-01-01 UTC, its exports RFC 3339. It always writes RFC 3339.
type saveTime struct{ time.Time }

const appleEpoch = 978307200 // 2001-01-01T00:00:00Z

func (t *saveTime) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return t.Time.UnmarshalJSON(data)
	}
	var seconds float64
	if err := json.Unmarshal(data, &seconds); err != nil {
		return fmt.Errorf("decode date: %w", err)
	}
	t.Time = time.UnixMilli(int64((seconds + appleEpoch) * 1000)).UTC()
	return nil
}

func (t saveTime) MarshalJSON() ([]byte, error) { return t.Time.MarshalJSON() }

func (t *saveTime) unixMilli() int64 {
	if t == nil {
		return 0
	}
	return t.UnixMilli()
}

func (m *Mon) currentID() int { return m.PathIDs[m.StageIndex] }

func (m *Mon) rarity() Rarity { return rarityOf(m.BaseID) }

func (m *Mon) disguised() bool { return m.DittoDisguise != 0 && !m.DittoRevealed }

// showsShiny is the only shiny flag anything outside the rules may read: a disguised Ditto
// keeps its colour secret until the reveal.
func (m *Mon) showsShiny() bool { return m.IsShiny && !m.disguised() }

func (m *Mon) atFinalForm() bool { return m.StageIndex >= len(m.PlannedPathIDs)-1 }

func (m *Mon) phaseTokens(stage int) int64 {
	return phaseTokens(m.rarity(), len(m.PlannedPathIDs), stage, m.HasGrowthBoost)
}

// fillEmpty replaces the nil containers of a decoded or new state.
func (s *State) fillEmpty() {
	if s.Dex == nil {
		s.Dex = []DexEntry{}
	}
	if s.CollectedFinals == nil {
		s.CollectedFinals = []string{}
	}
	if s.Inventory == nil {
		s.Inventory = map[string]int{}
	}
	if s.CandyGrantTier == nil {
		s.CandyGrantTier = map[string]int{}
	}
	if s.CandyWindowEpoch == nil {
		s.CandyWindowEpoch = map[string]string{}
	}
}

func (s *State) available() int64 { return max(0, s.UsedSinceInstall-s.SpentTokens) }

func finalKey(baseID, finalID int) string {
	return strconv.Itoa(baseID) + ":" + strconv.Itoa(finalID)
}

func (s *State) hasCollected(baseID, finalID int) bool {
	return slices.Contains(s.CollectedFinals, finalKey(baseID, finalID))
}

func (s *State) hasCollectedBase(baseID int) bool {
	prefix := strconv.Itoa(baseID) + ":"
	return slices.ContainsFunc(s.CollectedFinals, func(k string) bool { return strings.HasPrefix(k, prefix) })
}

// formOwned says in which colours a form (or a species) is owned.
type formOwned struct{ normal, shiny bool }

func (o formOwned) add(shiny bool) formOwned {
	return formOwned{normal: o.normal || !shiny, shiny: o.shiny || shiny}
}

type ownedSpecies struct {
	formOwned
	rarity Rarity
	forms  map[string]formOwned
}

// owned folds every individual into the species it passed through. The active Pokémon counts
// for the forms it has reached, never for planned ones.
func (s *State) owned() map[int]*ownedSpecies {
	out := map[int]*ownedSpecies{}
	add := func(ids []int, baseID int, form string, shiny bool) {
		for _, id := range ids {
			o := out[id]
			if o == nil {
				o = &ownedSpecies{rarity: rarityOf(baseID), forms: map[string]formOwned{}}
				out[id] = o
			}
			o.formOwned = o.formOwned.add(shiny)
			if f := resolveForm(id, form); f != "" {
				o.forms[f] = o.forms[f].add(shiny)
			}
		}
	}
	for i := range s.Dex {
		e := &s.Dex[i]
		add(e.ChainOrder, e.BaseID, e.Form, e.IsShiny)
	}
	if m := s.Active; m != nil {
		add(m.PathIDs[:m.StageIndex+1], m.BaseID, m.Form, m.showsShiny())
	}
	return out
}

// collectedLineForms lists the forms owned at every species of the line that shows them, so a
// Sandy Burmy that became Mothim still leaves Sandy Wormadam to find.
func (s *State) collectedLineForms(baseID int) map[string]bool {
	owned := s.owned()
	out := map[string]bool{}
	for _, form := range lineForms(baseID) {
		all := true
		for _, id := range formSpecies(baseID) {
			if !slices.Contains(formNames(id), form) {
				continue
			}
			o := owned[id]
			if o == nil {
				all = false
				break
			}
			if _, ok := o.forms[form]; !ok {
				all = false
				break
			}
		}
		out[form] = all
	}
	return out
}

// Region is Pokédex progress for one generation, or for "national".
type Region struct {
	ID    string `json:"id"`
	Owned int    `json:"owned"`
	Shiny int    `json:"shiny"`
	Total int    `json:"total"`
}

// Badge is a completed collection. Region is set for the two region kinds.
type Badge struct {
	Kind   string `json:"kind"` // region|regionShiny|unown|national|nationalShiny
	Region string `json:"region"`
}

var regionRanges = []struct {
	id       string
	from, to int
}{
	{"kanto", 1, 151}, {"johto", 152, 251}, {"hoenn", 252, 386}, {"sinnoh", 387, 493}, {"unova", 494, 649},
}

func regionOf(id int) string {
	for _, r := range regionRanges {
		if id >= r.from && id <= r.to {
			return r.id
		}
	}
	return ""
}

// progress counts owned species per region, with the national total last.
func progress(owned map[int]*ownedSpecies) []Region {
	out := make([]Region, 0, len(regionRanges)+1)
	national := Region{ID: "national", Total: maxSpeciesID}
	for _, r := range regionRanges {
		region := Region{ID: r.id, Total: r.to - r.from + 1}
		for id := r.from; id <= r.to; id++ {
			if o := owned[id]; o != nil {
				region.Owned++
				if o.shiny {
					region.Shiny++
				}
			}
		}
		national.Owned += region.Owned
		national.Shiny += region.Shiny
		out = append(out, region)
	}
	return append(out, national)
}

func earnedBadges(owned map[int]*ownedSpecies) []Badge {
	badges := []Badge{}
	regions := progress(owned)
	national := regions[len(regions)-1]
	for _, r := range regions[:len(regions)-1] {
		if r.Owned >= r.Total {
			badges = append(badges, Badge{Kind: "region", Region: r.ID})
		}
		if r.Shiny >= r.Total {
			badges = append(badges, Badge{Kind: "regionShiny", Region: r.ID})
		}
	}
	if o := owned[unownID]; o != nil && len(o.forms) >= len(formNames(unownID)) {
		badges = append(badges, Badge{Kind: "unown"})
	}
	if national.Owned >= national.Total {
		badges = append(badges, Badge{Kind: "national"})
	}
	if national.Shiny >= national.Total {
		badges = append(badges, Badge{Kind: "nationalShiny"})
	}
	return badges
}
