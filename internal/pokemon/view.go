package pokemon

import (
	"cmp"
	"errors"
	"os"
	"slices"

	"github.com/vietlubu/agents-dashboard/internal/limits"
)

var errNotOwned = errors.New("this species is not in the pokedex")

// View is everything the Pokémon page shows. Exactly one of Egg and Active is set.
type View struct {
	Egg             *EggView         `json:"egg"`
	Active          *ActiveView      `json:"active"`
	AvailableTokens int64            `json:"availableTokens"`
	LifetimeTokens  int64            `json:"lifetimeTokens"`
	ShinyOdds       int              `json:"shinyOdds"` // one in this many
	Dex             []DexSpecies     `json:"dex"`
	Log             []LogEntry       `json:"log"`
	Regions         []Region         `json:"regions"` // the national total comes last
	Badges          []Badge          `json:"badges"`
	Bag             []Item           `json:"bag"`
	Shop            []ShopItem       `json:"shop"`
	Settings        Settings         `json:"settings"`
	Limits          []ProviderLimits `json:"limits"`
	LocalSavePath   string           `json:"localSavePath"` // empty without a PokeTokenBar save
}

// EggView is the egg being incubated. Tier is its guaranteed rarity, empty for a plain egg.
type EggView struct {
	Used      int64  `json:"used"`
	Threshold int64  `json:"threshold"`
	Tier      string `json:"tier"`
}

// ActiveView is the Pokémon being raised, as the player may see it.
type ActiveView struct {
	SpeciesID int        `json:"speciesId"`
	Name      string     `json:"name"`
	Form      string     `json:"form"`
	Shiny     bool       `json:"shiny"`
	Rarity    string     `json:"rarity"`
	Nature    string     `json:"nature"`
	Level     int        `json:"level"`
	Stage     int        `json:"stage"` // 1-based
	Stages    int        `json:"stages"`
	Used      int64      `json:"used"`
	Threshold int64      `json:"threshold"`
	Boost     bool       `json:"boost"`
	Final     bool       `json:"final"`
	Precious  bool       `json:"precious"` // worth a second warning before it is released
	Line      []LineStep `json:"line"`
}

// DexSpecies is one owned species.
type DexSpecies struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Rarity     string `json:"rarity"`
	Region     string `json:"region"`
	Normal     bool   `json:"normal"`
	Shiny      bool   `json:"shiny"`
	Raising    bool   `json:"raising"`
	Forms      int    `json:"forms"`
	FormsTotal int    `json:"formsTotal"` // 0 for a single appearance
}

// LogEntry is one individual: raised, graduated or released.
type LogEntry struct {
	ID        string     `json:"id"`
	SpeciesID int        `json:"speciesId"`
	Name      string     `json:"name"`
	Form      string     `json:"form"`
	Rarity    string     `json:"rarity"`
	Nature    string     `json:"nature"`
	Shiny     bool       `json:"shiny"`
	Level     int        `json:"level"`
	Chain     []LineStep `json:"chain"`
	CaughtAt  int64      `json:"caughtAt"` // epoch ms, 0 when unknown or still raising
	Released  bool       `json:"released"`
	Raising   bool       `json:"raising"`
}

// Item is one kind of item in the bag. MaxUse is how many can be used now.
type Item struct {
	ID     string `json:"id"`
	Count  int    `json:"count"`
	MaxUse int    `json:"maxUse"`
}

// ShopItem is one line of the shop. MaxBuy is zero when it cannot be bought now.
type ShopItem struct {
	ID      string `json:"id"`
	Price   int64  `json:"price"`
	Owned   int    `json:"owned"`
	MaxBuy  int    `json:"maxBuy"`
	Passive bool   `json:"passive"`
	Egg     bool   `json:"egg"`
	Rarity  string `json:"rarity"` // guaranteed by the egg
}

// Settings are the companion's own switches, stored with its progress.
type Settings struct {
	GrowthPercent int  `json:"growthPercent"`
	ShopPercent   int  `json:"shopPercent"`
	SpriteIcon    bool `json:"spriteIcon"`
	LimitsEnabled bool `json:"limitsEnabled"`
}

// SpeciesDetail is the page of one owned species.
type SpeciesDetail struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	Rarity      string       `json:"rarity"`
	Types       []string     `json:"types"`
	Stats       []BaseStat   `json:"stats"`
	Forms       []FormView   `json:"forms"`
	Individuals []Individual `json:"individuals"` // those whose last form is this species
}

// BaseStat is a species stat, before any individual differences.
type BaseStat struct {
	Name string `json:"name"`
	Base int    `json:"base"`
}

// FormView is one appearance of a species.
type FormView struct {
	Form  string `json:"form"`
	Label string `json:"label"`
	Owned bool   `json:"owned"`
	Shiny bool   `json:"shiny"`
}

// Individual is a log entry with its battle traits.
type Individual struct {
	Entry         LogEntry `json:"entry"`
	Gender        string   `json:"gender"`
	Ability       string   `json:"ability"`
	AbilityHidden bool     `json:"abilityHidden"`
	Stats         []Stat   `json:"stats"`
	Moves         []Move   `json:"moves"`
}

// peek runs fn against the current save without changing it.
func (c *Companion) peek(fn func(*game) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loadErr != nil {
		return c.loadErr
	}
	return fn(&game{save: c.save, roll: c.roll, now: c.now()})
}

// View returns the whole page.
func (c *Companion) View() (View, error) {
	var v View
	err := c.peek(func(g *game) error {
		v = g.view()
		for _, p := range c.providers {
			last := p.last
			last.Windows = append([]limits.Window{}, last.Windows...)
			v.Limits = append(v.Limits, last)
		}
		return nil
	})
	if err != nil {
		return View{}, err
	}
	if info, err := os.Stat(c.deps.ImportPath); err == nil && info.Mode().IsRegular() {
		v.LocalSavePath = c.deps.ImportPath
	}
	return v, nil
}

func (g *game) view() View {
	st := g.st()
	owned := st.owned()
	v := View{
		AvailableTokens: st.available(), LifetimeTokens: st.UsedSinceInstall, ShinyOdds: g.shinyOdds(),
		Dex: []DexSpecies{}, Log: g.log(), Regions: progress(owned), Badges: earnedBadges(owned),
		Bag: []Item{}, Shop: []ShopItem{}, Limits: []ProviderLimits{},
		Settings: Settings{GrowthPercent: g.save.GrowthPercent, ShopPercent: g.save.ShopPercent,
			SpriteIcon: g.save.SpriteIcon, LimitsEnabled: g.save.LimitsEnabled},
	}
	raising := 0
	if m := st.Active; m != nil {
		raising = m.currentID()
		v.Active = &ActiveView{
			SpeciesID: raising, Name: displayName(raising, m.Form), Form: resolveForm(raising, m.Form),
			Shiny: m.showsShiny(), Rarity: string(m.rarity()), Nature: m.Nature, Level: m.Profile.Level,
			Stage: m.StageIndex + 1, Stages: len(m.PlannedPathIDs),
			Used: m.UsedAtStage, Threshold: g.stageThreshold(m, m.StageIndex),
			Boost: m.HasGrowthBoost, Final: m.atFinalForm(),
			Precious: m.showsShiny() || m.rarity() == RarityLegendary, Line: m.line(),
		}
	} else {
		v.Egg = &EggView{Used: st.EggUsage, Threshold: g.eggThreshold(), Tier: string(st.EggTier)}
	}
	for id := 1; id <= maxSpeciesID; id++ {
		if o := owned[id]; o != nil {
			v.Dex = append(v.Dex, DexSpecies{ID: id, Name: speciesByID(id).Name, Rarity: string(o.rarity),
				Region: regionOf(id), Normal: o.normal, Shiny: o.shiny, Raising: id == raising,
				Forms: len(o.forms), FormsTotal: len(formNames(id))})
		}
	}
	for _, id := range itemIDs {
		if n := st.Inventory[id]; n > 0 {
			item := Item{ID: id, Count: n}
			switch {
			case id == itemCandy:
				item.MaxUse = g.maxCandyUse()
			case id == itemMint && st.Active != nil:
				item.MaxUse = 1
			}
			v.Bag = append(v.Bag, item)
		}
	}
	for _, p := range products { // by price
		v.Shop = append(v.Shop, ShopItem{ID: p.id, Price: g.price(p), Owned: st.Inventory[p.id],
			MaxBuy: g.maxBuy(p), Passive: p.id == itemCharm, Egg: p.egg, Rarity: string(p.tier)})
	}
	slices.SortStableFunc(v.Shop, func(a, b ShopItem) int {
		done := func(i ShopItem) int {
			if i.Passive && i.Owned > 0 {
				return 1
			}
			return 0
		}
		return cmp.Compare(done(a), done(b))
	})
	return v
}

func (e *DexEntry) logEntry() LogEntry {
	out := LogEntry{ID: e.ID, SpeciesID: e.FinalID, Name: displayName(e.FinalID, e.Form),
		Form: resolveForm(e.FinalID, e.Form), Rarity: string(rarityOf(e.BaseID)), Nature: e.Nature,
		Shiny: e.IsShiny, Level: e.Profile.Level, CaughtAt: e.CaughtAt.unixMilli(), Released: e.ReleasedAt != nil}
	for _, id := range e.ChainOrder {
		out.Chain = append(out.Chain, lineStep(id, e.Form, "done"))
	}
	return out
}

// entries lists every individual, the one being raised first and the rest newest first. The
// first result says whether the list starts with the one being raised.
func (g *game) entries() (bool, []DexEntry) {
	st := g.st()
	list := slices.Clone(st.Dex)
	slices.Reverse(list) // records without a date keep their newest-first order
	slices.SortStableFunc(list, func(a, b DexEntry) int {
		return cmp.Compare(b.CaughtAt.unixMilli(), a.CaughtAt.unixMilli())
	})
	m := st.Active
	if m == nil {
		return false, list
	}
	return true, slices.Insert(list, 0, DexEntry{ID: m.Profile.InstanceID, BaseID: m.BaseID,
		FinalID: m.currentID(), ChainOrder: m.PathIDs, IsShiny: m.showsShiny(), Nature: m.Nature,
		Form: m.Form, Profile: m.Profile})
}

func (g *game) log() []LogEntry {
	raising, entries := g.entries()
	out := make([]LogEntry, len(entries))
	for i := range entries {
		out[i] = entries[i].logEntry()
	}
	if raising {
		out[0].Raising = true
	}
	return out
}

// Species returns the page of an owned species.
func (c *Companion) Species(id int) (SpeciesDetail, error) {
	var out SpeciesDetail
	err := c.peek(func(g *game) error {
		s, o := speciesByID(id), g.st().owned()[id]
		if s == nil || o == nil {
			return errNotOwned
		}
		out = SpeciesDetail{ID: id, Name: s.Name, Rarity: string(o.rarity), Types: s.Types,
			Stats: []BaseStat{}, Forms: []FormView{}, Individuals: []Individual{}}
		for i, name := range statNames {
			out.Stats = append(out.Stats, BaseStat{Name: name, Base: s.Stats[i]})
		}
		for _, form := range formNames(id) {
			f, has := o.forms[form]
			out.Forms = append(out.Forms, FormView{Form: form, Label: formLabel(id, form), Owned: has, Shiny: f.shiny})
		}
		raising, entries := g.entries()
		for i := range entries {
			e := &entries[i]
			if e.FinalID != id {
				continue
			}
			ind := Individual{Entry: e.logEntry(), Gender: e.Profile.Gender, Ability: e.Profile.AbilityName,
				AbilityHidden: e.Profile.AbilityHidden, Stats: computeStats(s, e.Profile, e.Nature), Moves: []Move{}}
			ind.Entry.Raising = raising && i == 0
			for _, m := range e.Profile.Moves {
				ind.Moves = append(ind.Moves, Move(m))
			}
			out.Individuals = append(out.Individuals, ind)
		}
		return nil
	})
	return out, err
}

// Buy spends wallet tokens on an item, or on an egg that releases the current Pokémon.
func (c *Companion) Buy(item string, count int) error {
	return c.mutate(func(g *game) error { return g.buy(item, count) })
}

// PreviewCandy tells what using some Rare Candy would do.
func (c *Companion) PreviewCandy(count int) (CandyPlan, error) {
	var plan CandyPlan
	err := c.peek(func(g *game) (err error) {
		plan, err = g.planCandy(count)
		return err
	})
	return plan, err
}

// UseCandy feeds Rare Candy to the current Pokémon.
func (c *Companion) UseCandy(count int) error {
	return c.mutate(func(g *game) error { return g.useCandy(count) })
}

// UseMint changes the current Pokémon's nature.
func (c *Companion) UseMint() error { return c.mutate((*game).useMint) }

// UpdateSettings stores the switches. A new growth rate keeps the fraction already earned.
func (c *Companion) UpdateSettings(s Settings) error {
	return c.mutate(func(g *game) error {
		g.setGrowthPercent(s.GrowthPercent)
		g.save.ShopPercent = clampPercent(s.ShopPercent)
		g.save.SpriteIcon, g.save.LimitsEnabled = s.SpriteIcon, s.LimitsEnabled
		return nil
	})
}
