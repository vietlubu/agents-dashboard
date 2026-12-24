package pokemon

import (
	"errors"
	"math"
	"slices"
	"time"
)

var (
	ErrNotEnoughTokens = errors.New("not enough tokens")
	ErrNoPokemon       = errors.New("there is no hatched pokemon")
	ErrNoItem          = errors.New("the item is not in the bag")
	ErrUnknownItem     = errors.New("unknown item")
	errAlreadyOwned    = errors.New("the item is already owned")
	errBadCount        = errors.New("the count must be at least 1")
)

// save is the persisted file: settings, the credit ledger and the progress itself.
type save struct {
	Version       int              `json:"version"`
	GrowthPercent int              `json:"growthPercent"`
	ShopPercent   int              `json:"shopPercent"`
	SpriteIcon    bool             `json:"spriteIcon"`
	LimitsEnabled bool             `json:"limitsEnabled"`
	LedgerTZ      string           `json:"ledgerTz"`
	Ledger        map[string]int64 `json:"ledger"` // local day → tokens already credited
	State         State            `json:"state"`
}

func newSave() *save {
	s := &save{Version: 1, GrowthPercent: defaultPercent, ShopPercent: defaultPercent,
		SpriteIcon: true, Ledger: map[string]int64{}}
	s.State.fillEmpty()
	return s
}

// Event is one moment worth announcing. Names carry the form; a disguised Ditto is always
// reported as what it pretends to be.
type Event struct {
	Kind      string `json:"kind"` // hatch|evolve|graduate|ditto|candy|badge
	Name      string `json:"name"`
	From      string `json:"from"`
	Form      string `json:"form"`
	Provider  string `json:"provider"`
	Badge     string `json:"badge"`
	Region    string `json:"region"`
	SpeciesID int    `json:"speciesId"`
	Count     int    `json:"count"`
	Shiny     bool   `json:"shiny"`
	Weekly    bool   `json:"weekly"`
}

// game applies the rules to a save it owns for the length of one change. It does no I/O.
type game struct {
	save   *save
	roll   func() uint64
	now    time.Time
	events []Event
	quiet  bool // replacing the progress is not a string of achievements
}

func (g *game) st() *State { return &g.save.State }

func (g *game) eggThreshold() int64 { return scaled(eggHatchTokens, g.save.GrowthPercent) }

func (g *game) stageThreshold(m *Mon, stage int) int64 {
	return scaled(m.phaseTokens(stage), g.save.GrowthPercent)
}

// credit banks real usage: it feeds the wallet and whatever is growing.
func (g *game) credit(tokens int64) {
	st := g.st()
	st.UsedSinceInstall = clampTokens(st.UsedSinceInstall + tokens)
	if st.Active != nil {
		st.Active.UsedAtStage = clampTokens(st.Active.UsedAtStage + tokens)
	} else {
		st.EggUsage = clampTokens(st.EggUsage + tokens)
	}
}

// settle hatches, evolves and graduates until the banked growth is below the next threshold,
// carrying the excess over. Graduation discards it, so a new egg always starts empty.
func (g *game) settle() {
	st := g.st()
	for range 64 {
		m := st.Active
		if m == nil {
			if st.EggUsage < g.eggThreshold() {
				break
			}
			g.hatch()
			continue
		}
		if m.UsedAtStage < g.stageThreshold(m, m.StageIndex) {
			break
		}
		g.syncProfile()
		switch {
		case m.disguised():
			g.revealDitto()
		case m.atFinalForm():
			g.graduate()
		default:
			g.evolve()
		}
	}
	g.syncProfile()
}

func pickWeighted(roll uint64, weights []int) int {
	total := 0
	for _, w := range weights {
		total += w
	}
	left := int(roll % uint64(total))
	for i, w := range weights {
		if left -= w; left < 0 {
			return i
		}
	}
	return len(weights) - 1
}

// chooseBase picks the species to hatch by capture rate. Lines already completed weigh half,
// and a guaranteed egg only considers species at or above its rarity.
func (g *game) chooseBase() *Species {
	st := g.st()
	var pool []*Species
	var weights []int
	for _, s := range dex().bases {
		if st.EggTier != "" && s.Rate > st.EggTier.captureCeiling() {
			continue
		}
		weight := max(1, s.Rate)
		if st.hasCollectedBase(s.ID) {
			weight = max(1, weight/2)
		}
		pool, weights = append(pool, s), append(weights, weight)
	}
	return pool[pickWeighted(g.roll(), weights)]
}

func lineDepth(id int) int {
	deepest := 0
	for _, child := range childrenOf(id) {
		deepest = max(deepest, lineDepth(child))
	}
	return 1 + deepest
}

func (g *game) hasNewFinal(baseID, id int) bool {
	children := childrenOf(id)
	if len(children) == 0 {
		return !g.st().hasCollected(baseID, id)
	}
	return slices.ContainsFunc(children, func(child int) bool { return g.hasNewFinal(baseID, child) })
}

// planFrom chooses the rest of the evolution path, preferring branches that end in a form not
// collected yet.
func (g *game) planFrom(id, baseID int) []int {
	plan := []int{id}
	for {
		children := childrenOf(id)
		if len(children) == 0 {
			return plan
		}
		var pool []int
		for _, child := range children {
			if g.hasNewFinal(baseID, child) {
				pool = append(pool, child)
			}
		}
		if len(pool) == 0 {
			pool = children
		}
		id = pool[g.roll()%uint64(len(pool))]
		plan = append(plan, id)
	}
}

func (g *game) shinyOdds() int {
	if g.st().Inventory[itemCharm] > 0 {
		return shinyCharmOdds
	}
	return shinyOdds
}

func (g *game) hatch() {
	st := g.st()
	base := g.chooseBase()
	m := &Mon{
		BaseID:         base.ID,
		PathIDs:        []int{base.ID},
		UsedAtStage:    max(0, st.EggUsage-g.eggThreshold()),
		IsShiny:        g.roll()%uint64(g.shinyOdds()) == 0,
		Nature:         natures[g.roll()%uint64(len(natures))],
		HasGrowthBoost: st.hasCollectedBase(base.ID),
	}
	if base.rarity() == RarityCommon && lineDepth(base.ID) >= 2 && g.roll()%dittoOdds == 0 {
		m.DittoDisguise = base.ID
	}
	m.PlannedPathIDs = g.planFrom(base.ID, base.ID)
	m.Profile = newProfile(g.roll())
	if forms := lineForms(base.ID); len(forms) > 0 {
		m.Form = rollForm(g.roll(), forms, st.collectedLineForms(base.ID))
	}
	st.Active, st.EggUsage, st.EggTier = m, 0, ""
	g.emit("hatch", m, "")
}

// emit records an event about the active Pokémon.
func (g *game) emit(kind string, m *Mon, from string) {
	id := m.currentID()
	g.events = append(g.events, Event{
		Kind: kind, Name: displayName(id, m.Form), From: from, Form: resolveForm(id, m.Form),
		SpeciesID: id, Shiny: m.showsShiny(),
	})
}

func (g *game) evolve() {
	m := g.st().Active
	from := displayName(m.currentID(), m.Form)
	m.UsedAtStage -= g.stageThreshold(m, m.StageIndex)
	m.PathIDs = append(slices.Clone(m.PathIDs[:m.StageIndex+1]), m.PlannedPathIDs[m.StageIndex+1])
	m.StageIndex++
	g.emit("evolve", m, from)
}

// revealDitto replaces the disguise at its first evolution. The excess growth, colour and
// nature carry over; the hatch boost belonged to the disguise's line and does not.
func (g *game) revealDitto() {
	st := g.st()
	m := st.Active
	from := displayName(m.currentID(), m.Form)
	before := m.rarity()
	m.UsedAtStage -= g.stageThreshold(m, m.StageIndex)
	m.BaseID, m.StageIndex, m.Form, m.DittoRevealed = dittoID, 0, "", true
	m.PathIDs, m.PlannedPathIDs = []int{dittoID}, []int{dittoID}
	m.HasGrowthBoost = st.hasCollectedBase(dittoID)
	if m.Profile != nil {
		m.Profile.rebase(before, m.rarity())
	}
	g.emit("ditto", m, from)
}

func (g *game) graduate() {
	st := g.st()
	m := st.Active
	final := m.currentID()
	m.Profile.advanceGrowth(m.rarity().graduationTokens(), m.rarity())
	m.Profile.enrich(speciesByID(final))
	if !st.hasCollected(m.BaseID, final) {
		st.CollectedFinals = append(st.CollectedFinals, finalKey(m.BaseID, final))
	}
	st.Dex = append(st.Dex, DexEntry{
		ID: m.Profile.InstanceID, BaseID: m.BaseID, FinalID: final, ChainOrder: m.PathIDs,
		CaughtAt: &saveTime{g.now}, IsShiny: m.IsShiny, Nature: m.Nature, Form: m.Form, Profile: m.Profile,
	})
	g.emit("graduate", m, "")
	st.Active, st.EggUsage = nil, 0
}

// release records the active Pokémon with only the forms it reached, so its species stay in
// the Pokédex. It is not a completed line.
func (g *game) release() {
	st := g.st()
	m := st.Active
	st.Dex = append(st.Dex, DexEntry{
		ID: m.Profile.InstanceID, BaseID: m.BaseID, FinalID: m.currentID(),
		ChainOrder: slices.Clone(m.PathIDs[:m.StageIndex+1]),
		CaughtAt:   &saveTime{g.now}, ReleasedAt: &saveTime{g.now},
		IsShiny: m.showsShiny(), Nature: m.Nature, Form: m.Form, Profile: m.Profile,
	})
	st.Active = nil
}

// completedGrowth is the standard growth of the stages already finished.
func completedGrowth(r Rarity, forms, stages int) int64 {
	var total int64
	for stage := range min(max(0, stages), forms) {
		total += phaseTokens(r, forms, stage, false)
	}
	return total
}

// syncProfile moves the individual's growth and level to the current progress, then refreshes
// what depends on species and level.
func (g *game) syncProfile() {
	m := g.st().Active
	if m == nil {
		return
	}
	r, forms := m.rarity(), len(m.PlannedPathIDs)
	fraction := min(1, float64(m.UsedAtStage)/float64(g.stageThreshold(m, m.StageIndex)))
	phase := float64(phaseTokens(r, forms, m.StageIndex, false))
	growth := completedGrowth(r, forms, m.StageIndex) + int64(math.Floor(phase*fraction))
	m.Profile.advanceGrowth(min(growth, r.graduationTokens()), r)
	m.Profile.enrich(speciesByID(m.currentID()))
}

// longestPath follows ids from the root for as long as each is a child of the previous one.
func longestPath(ids []int, root int) []int {
	path := []int{root}
	if len(ids) == 0 || ids[0] != root {
		return path
	}
	for _, id := range ids[1:] {
		if !slices.Contains(childrenOf(path[len(path)-1]), id) {
			break
		}
		path = append(path, id)
	}
	return path
}

// normalize fits a loaded Pokémon to the embedded evolution data. A complete plan is reused;
// a broken one is planned again from the last valid form.
func (g *game) normalize(m *Mon) {
	path := longestPath(m.PathIDs, m.BaseID)
	last := path[len(path)-1]
	plan := longestPath(m.PlannedPathIDs, m.BaseID)
	complete := slices.Equal(plan, m.PlannedPathIDs) && len(plan) >= len(path) &&
		slices.Equal(plan[:len(path)], path) && len(childrenOf(plan[len(plan)-1])) == 0
	if !complete {
		plan = append(slices.Clone(path), g.planFrom(last, m.BaseID)[1:]...)
	}
	m.PathIDs, m.PlannedPathIDs, m.StageIndex = path, plan, len(path)-1
	m.Form = resolveLineForm(m.BaseID, m.Form)
	if m.Profile == nil {
		m.Profile = newProfile(g.roll())
	}
}

// setGrowthPercent reprices what is banked so the earned fraction stays the same. Changing the
// difficulty never evolves anything by itself.
func (g *game) setGrowthPercent(percent int) {
	from, to := g.save.GrowthPercent, clampPercent(percent)
	st := g.st()
	if m := st.Active; m != nil {
		m.UsedAtStage = rescale(m.UsedAtStage, m.phaseTokens(m.StageIndex), from, to)
	} else {
		st.EggUsage = rescale(st.EggUsage, eggHatchTokens, from, to)
	}
	g.save.GrowthPercent = to
}

// CandyPlan is what using some Rare Candy would do.
type CandyPlan struct {
	Count     int   `json:"count"`
	XP        int64 `json:"xp"`
	Evolves   bool  `json:"evolves"`
	Graduates bool  `json:"graduates"`
	Carryover int64 `json:"carryover"`
	Discarded int64 `json:"discarded"`
}

func candiesFor(tokens int64) int64 { return (max(0, tokens) + candyXP - 1) / candyXP }

// maxCandyUse is how many candies the rest of the visible line can absorb.
func (g *game) maxCandyUse() int {
	m := g.st().Active
	if m == nil {
		return 0
	}
	left := -m.UsedAtStage
	for stage := m.StageIndex; stage < len(m.PlannedPathIDs); stage++ {
		left += g.stageThreshold(m, stage)
	}
	return int(min(int64(g.st().Inventory[itemCandy]), candiesFor(left)))
}

// planCandy previews the apparent line, so a disguise cannot be told from the preview.
func (g *game) planCandy(count int) (CandyPlan, error) {
	st := g.st()
	switch {
	case st.Active == nil:
		return CandyPlan{}, ErrNoPokemon
	case st.Inventory[itemCandy] < 1:
		return CandyPlan{}, ErrNoItem
	case count < 1:
		return CandyPlan{}, errBadCount
	}
	m := st.Active
	plan := CandyPlan{Count: min(count, g.maxCandyUse())}
	plan.XP = int64(plan.Count) * candyXP
	left := m.UsedAtStage + plan.XP
	for stage := m.StageIndex; stage < len(m.PlannedPathIDs); stage++ {
		cost := g.stageThreshold(m, stage)
		if left < cost {
			break
		}
		left -= cost
		if stage == len(m.PlannedPathIDs)-1 {
			plan.Graduates, plan.Discarded = true, left
			return plan, nil
		}
		plan.Evolves = true
	}
	if plan.Evolves {
		plan.Carryover = left
	}
	return plan, nil
}

func (g *game) useCandy(count int) error {
	plan, err := g.planCandy(count)
	if err != nil {
		return err
	}
	st := g.st()
	m, used := st.Active, plan.Count
	if m.disguised() {
		// Candies past the surprise stay in the bag.
		used = min(used, int(candiesFor(g.stageThreshold(m, m.StageIndex)-m.UsedAtStage)))
	}
	st.Inventory[itemCandy] -= used
	m.UsedAtStage = clampTokens(m.UsedAtStage + int64(used)*candyXP)
	return nil
}

// useMint always changes the nature.
func (g *game) useMint() error {
	st := g.st()
	if st.Active == nil {
		return ErrNoPokemon
	}
	if st.Inventory[itemMint] < 1 {
		return ErrNoItem
	}
	pool := slices.DeleteFunc(slices.Clone(natures), func(n string) bool { return n == st.Active.Nature })
	st.Active.Nature = pool[g.roll()%uint64(len(pool))]
	st.Inventory[itemMint]--
	return nil
}

// product is something the shop sells. A tier is only set on guaranteed eggs.
type product struct {
	id    string
	price int64
	egg   bool
	tier  Rarity
}

// Guaranteed eggs cost the plain egg times the ratio of the graduation totals.
var products = []product{
	{id: itemMint, price: mintPrice},
	{id: itemCandy, price: candyPrice},
	{id: "egg", price: eggPrice, egg: true},
	{id: "egg-uncommon", price: eggPrice * 5 / 2, egg: true, tier: RarityUncommon},
	{id: itemCharm, price: charmPrice},
	{id: "egg-rare", price: eggPrice * 4, egg: true, tier: RarityRare},
}

func (g *game) price(p product) int64 { return scaled(p.price, g.save.ShopPercent) }

// maxBuy is how many of a product can be bought now.
func (g *game) maxBuy(p product) int {
	st := g.st()
	affordable := int(st.available() / g.price(p))
	switch {
	case p.egg && st.Active == nil, p.id == itemCharm && st.Inventory[itemCharm] > 0:
		return 0
	case p.egg, p.id == itemCharm:
		return min(1, affordable)
	}
	return affordable
}

// buy spends wallet tokens. An egg releases the active Pokémon and starts over.
func (g *game) buy(id string, count int) error {
	at := slices.IndexFunc(products, func(p product) bool { return p.id == id })
	if at < 0 {
		return ErrUnknownItem
	}
	p, st := products[at], g.st()
	switch {
	case count < 1:
		return errBadCount
	case p.egg && st.Active == nil:
		return ErrNoPokemon
	case p.id == itemCharm && st.Inventory[itemCharm] > 0:
		return errAlreadyOwned
	case count > g.maxBuy(p):
		return ErrNotEnoughTokens
	}
	st.SpentTokens += g.price(p) * int64(count)
	if p.egg {
		g.release()
		st.EggUsage, st.EggTier = 0, p.tier
		return nil
	}
	st.Inventory[p.id] += count
	return nil
}

// LineStep is one form of an evolution line as the player may see it.
type LineStep struct {
	SpeciesID int    `json:"speciesId"` // 0 when unknown
	Name      string `json:"name"`
	Form      string `json:"form"`
	State     string `json:"state"` // done|current|future|unknown
}

func lineStep(id int, form, state string) LineStep {
	return LineStep{SpeciesID: id, Name: displayName(id, form), Form: resolveForm(id, form), State: state}
}

// line shows the reached forms, the forms certain to follow, and one unknown step where the
// line branches: the branch was chosen at hatch but stays a surprise.
func (m *Mon) line() []LineStep {
	var out []LineStep
	for i, id := range m.PathIDs {
		state := "done"
		if i == m.StageIndex {
			state = "current"
		}
		out = append(out, lineStep(id, m.Form, state))
	}
	children := childrenOf(m.currentID())
	for ; len(children) == 1; children = childrenOf(children[0]) {
		out = append(out, lineStep(children[0], m.Form, "future"))
	}
	if len(children) > 1 {
		out = append(out, LineStep{State: "unknown"})
	}
	return out
}

// creditLedger returns the tokens not credited yet and records them. The ledger keeps, per
// local day, the highest total already credited, so a repeated scan, a cancelled scan or a
// wiped database never credits a token twice. The first call only sets the starting point.
func creditLedger(ledger, totals map[string]int64, today string) int64 {
	if len(ledger) == 0 {
		ledger[today] = totals[today]
		return 0
	}
	first := firstDay(ledger)
	var delta int64
	for day, total := range totals {
		if day >= first && day <= today && total > ledger[day] {
			delta += total - ledger[day]
			ledger[day] = total
		}
	}
	if _, ok := ledger[today]; !ok && today > first {
		ledger[today] = 0
	}
	if t, err := time.Parse(time.DateOnly, today); err == nil {
		yesterday := t.AddDate(0, 0, -1).Format(time.DateOnly)
		for day := range ledger {
			if day < yesterday {
				delete(ledger, day)
			}
		}
	}
	return delta
}

func firstDay(ledger map[string]int64) string {
	first := ""
	for day := range ledger {
		if first == "" || day < first {
			first = day
		}
	}
	return first
}
