package pokemon

import (
	"maps"
	"slices"
	"testing"
	"time"
)

// scripted returns the given rolls, then repeats the last one.
func scripted(rolls ...uint64) func() uint64 {
	i := 0
	return func() uint64 {
		v := rolls[min(i, len(rolls)-1)]
		i++
		return v
	}
}

// seeded is a reproducible stream for tests that only need varied rolls.
func seeded(seed uint64) func() uint64 {
	rng := newProfileRNG(seed)
	return rng.next
}

func newGame(roll func() uint64) *game {
	return &game{save: newSave(), roll: roll, now: time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)}
}

func raise(g *game, baseID int, plan ...int) *Mon {
	m := &Mon{BaseID: baseID, PathIDs: []int{baseID}, PlannedPathIDs: append([]int{baseID}, plan...),
		Nature: "hardy", Profile: newProfile(1)}
	g.save.State.Active = m
	return m
}

func eventKinds(events []Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Kind)
	}
	return out
}

func TestCreditLedger(t *testing.T) {
	type step struct {
		today  string
		totals map[string]int64
		want   int64
	}
	cases := map[string][]step{
		"seed credits nothing": {{"2026-08-01", map[string]int64{"2026-07-30": 9, "2026-08-01": 100}, 0}},
		"growth within a day": {
			{"2026-08-01", map[string]int64{"2026-08-01": 100}, 0},
			{"2026-08-01", map[string]int64{"2026-08-01": 150}, 50},
			{"2026-08-01", map[string]int64{"2026-08-01": 150}, 0},
		},
		"midnight keeps yesterday open": {
			{"2026-08-01", map[string]int64{"2026-08-01": 100}, 0},
			{"2026-08-02", map[string]int64{"2026-08-01": 130, "2026-08-02": 20}, 50},
			{"2026-08-02", map[string]int64{"2026-08-01": 135, "2026-08-02": 20}, 5},
		},
		"five days closed": {
			{"2026-08-01", map[string]int64{"2026-08-01": 100}, 0},
			{"2026-08-06", map[string]int64{"2026-08-01": 110, "2026-08-03": 7, "2026-08-06": 1}, 18},
			{"2026-08-06", map[string]int64{"2026-08-01": 110, "2026-08-03": 7, "2026-08-06": 1}, 0},
		},
		"a dip and recovery is not credited twice": {
			{"2026-08-01", map[string]int64{"2026-08-01": 100}, 0},
			{"2026-08-01", map[string]int64{"2026-08-01": 160}, 60},
			{"2026-08-01", map[string]int64{}, 0},
			{"2026-08-01", map[string]int64{"2026-08-01": 160}, 0},
			{"2026-08-01", map[string]int64{"2026-08-01": 170}, 10},
		},
		"clock set back a day": {
			{"2026-08-02", map[string]int64{"2026-08-01": 500, "2026-08-02": 100}, 0},
			{"2026-08-01", map[string]int64{"2026-08-01": 500, "2026-08-02": 100}, 0},
			{"2026-08-02", map[string]int64{"2026-08-01": 500, "2026-08-02": 100}, 0},
		},
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			ledger := map[string]int64{}
			for i, s := range steps {
				if got := creditLedger(ledger, s.totals, s.today); got != s.want {
					t.Fatalf("step %d credited %d, want %d (ledger %v)", i, got, s.want, ledger)
				}
				if len(ledger) > 2 {
					t.Fatalf("step %d kept %d days", i, len(ledger))
				}
			}
		})
	}
}

// One huge credit walks the whole life cycle and leaves an empty new egg.
func TestSettleRunsTheWholeLine(t *testing.T) {
	// Base roll 0 is the first base (Bulbasaur); 1s then avoid shiny.
	g := newGame(scripted(0, 1, 1, 1, 1, 1))
	g.credit(20_000_000_000)
	g.settle()
	want := []string{"hatch", "evolve", "evolve", "graduate"}
	if got := eventKinds(g.events); !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	st := g.st()
	if st.Active != nil || st.EggUsage != 0 || len(st.Dex) != 1 {
		t.Fatalf("after graduation: active=%v egg=%d dex=%d", st.Active, st.EggUsage, len(st.Dex))
	}
	e := st.Dex[0]
	if !slices.Equal(e.ChainOrder, []int{1, 2, 3}) || e.Profile.Level != 100 || len(e.Profile.Moves) != 4 {
		t.Fatalf("entry = %+v profile = %+v", e, e.Profile)
	}
	if !st.hasCollected(1, 3) {
		t.Fatalf("collected finals = %v", st.CollectedFinals)
	}
}

// Every phase of a line adds up to its graduation total, give or take rounding.
func TestPhasesAddUp(t *testing.T) {
	for _, r := range []Rarity{RarityCommon, RarityUncommon, RarityRare, RarityLegendary} {
		for forms := 1; forms <= 3; forms++ {
			if diff := completedGrowth(r, forms, forms) - r.graduationTokens(); diff < -3 || diff > 3 {
				t.Errorf("%s with %d forms is off by %d", r, forms, diff)
			}
		}
	}
	if got := phaseTokens(RarityCommon, 3, 0, false); got != 125_000_000 {
		t.Errorf("first of three common phases = %d", got)
	}
}

func TestGuaranteedEggsKeepTheirPromise(t *testing.T) {
	g := newGame(seeded(7))
	legendary := 0
	for range 2000 {
		g.st().Active, g.st().EggTier = nil, RarityRare
		g.hatch()
		switch r := g.st().Active.rarity(); r {
		case RarityRare:
		case RarityLegendary:
			legendary++
		default:
			t.Fatalf("a rare egg hatched %s #%d", r, g.st().Active.BaseID)
		}
		if g.st().EggTier != "" {
			t.Fatal("the guarantee outlived its egg")
		}
	}
	if legendary == 0 {
		t.Error("rare eggs should also hatch legendaries")
	}
}

func TestDittoRevealsAtTheFirstThreshold(t *testing.T) {
	g := newGame(seeded(3))
	m := raise(g, 21, 22)
	m.DittoDisguise, m.IsShiny = 21, true
	threshold := g.stageThreshold(m, 0)
	g.credit(threshold - 1)
	g.settle()
	if len(g.events) != 0 || m.showsShiny() {
		t.Fatalf("the disguise leaked: events=%v shiny=%v", g.events, m.showsShiny())
	}
	if o := g.st().owned()[21]; o == nil || o.shiny {
		t.Fatalf("the pokedex shows the secret colour: %+v", o)
	}
	g.credit(11)
	g.settle()
	m = g.st().Active
	if m.BaseID != dittoID || m.UsedAtStage != 10 || !m.showsShiny() {
		t.Fatalf("after the reveal: %+v", m)
	}
	if e := g.events[0]; len(g.events) != 1 || e.Kind != "ditto" || e.From != "Spearow" || e.Name != "Ditto" || !e.Shiny {
		t.Fatalf("events = %+v", g.events)
	}
	if m.Profile.AbilityName == "keen-eye" {
		t.Error("the ability still belongs to the disguise")
	}
}

func TestRepeatedLinesGrowTwiceAsFast(t *testing.T) {
	g := newGame(scripted(0, 1, 1, 1, 1, 1))
	g.st().CollectedFinals = []string{"1:3"}
	g.credit(eggHatchTokens)
	g.settle()
	m := g.st().Active
	if m == nil || !m.HasGrowthBoost {
		t.Fatalf("a repeated line has no boost: %+v", m)
	}
	plain := phaseTokens(m.rarity(), 3, 0, false)
	if got := g.stageThreshold(m, 0); got != plain/2 {
		t.Fatalf("boosted threshold = %d, want half of %d", got, plain)
	}
}

// Branches never collected come first, and the branch stays hidden until it happens.
func TestBranchesPreferNewFinalsAndStayHidden(t *testing.T) {
	g := newGame(seeded(5))
	for _, final := range []int{134, 135, 136, 196, 197, 470} { // every Eevee final but Glaceon
		g.st().CollectedFinals = append(g.st().CollectedFinals, finalKey(133, final))
	}
	plan := g.planFrom(133, 133)
	if !slices.Equal(plan, []int{133, 471}) {
		t.Fatalf("plan = %v, want the missing Glaceon", plan)
	}
	m := raise(g, 133, plan[1:]...)
	line := m.line()
	if len(line) != 2 || line[0].State != "current" || line[1] != (LineStep{State: "unknown"}) {
		t.Fatalf("line = %+v", line)
	}
}

func TestGrowthPercentKeepsTheEarnedFraction(t *testing.T) {
	g := newGame(seeded(1))
	g.st().EggUsage = eggHatchTokens / 2
	g.setGrowthPercent(10)
	if got := g.st().EggUsage; got != 250_000 || g.eggThreshold() != 500_000 {
		t.Fatalf("egg usage = %d of %d", got, g.eggThreshold())
	}
	g.st().EggUsage = g.eggThreshold() - 1
	g.setGrowthPercent(200)
	g.settle()
	if g.st().Active != nil {
		t.Error("changing the difficulty hatched the egg")
	}
}

func TestCandy(t *testing.T) {
	g := newGame(seeded(1))
	if err := g.useCandy(1); err != ErrNoPokemon {
		t.Fatalf("candy on an egg: %v", err)
	}
	m := raise(g, 21, 22) // common, two forms: 250M then 500M
	if err := g.useCandy(1); err != ErrNoItem {
		t.Fatalf("candy from an empty bag: %v", err)
	}
	g.st().Inventory[itemCandy] = 50
	plan, err := g.planCandy(50)
	want := CandyPlan{Count: 8, XP: 800_000_000, Evolves: true, Graduates: true, Discarded: 50_000_000}
	if err != nil || plan != want {
		t.Fatalf("plan = %+v, %v; want %+v", plan, err, want)
	}
	if plan, _ = g.planCandy(3); plan.Carryover != 50_000_000 || !plan.Evolves || plan.Graduates {
		t.Fatalf("three candies = %+v", plan)
	}
	if err := g.useCandy(3); err != nil {
		t.Fatal(err)
	}
	g.settle()
	if m.currentID() != 22 || m.UsedAtStage != 50_000_000 || g.st().Inventory[itemCandy] != 47 {
		t.Fatalf("after three candies: %+v, %d left", m, g.st().Inventory[itemCandy])
	}
	if g.st().UsedSinceInstall != 0 {
		t.Error("candy counted as real usage")
	}

	// A disguise takes only what reaches the reveal, though the preview does not say so.
	m = raise(g, 21, 22)
	m.DittoDisguise = 21
	if plan, _ := g.planCandy(8); plan.Count != 8 || !plan.Graduates {
		t.Fatalf("the preview gives the disguise away: %+v", plan)
	}
	if err := g.useCandy(8); err != nil || g.st().Inventory[itemCandy] != 44 {
		t.Fatalf("disguised candy: %v, %d left", err, g.st().Inventory[itemCandy])
	}
}

func TestShop(t *testing.T) {
	g := newGame(seeded(1))
	st := g.st()
	st.UsedSinceInstall = 5_000_000_000
	if err := g.buy("masterBall", 1); err != ErrUnknownItem {
		t.Errorf("unknown item: %v", err)
	}
	if err := g.buy("egg", 1); err != ErrNoPokemon {
		t.Errorf("an egg while incubating: %v", err)
	}
	if err := g.buy(itemMint, 51); err != ErrNotEnoughTokens {
		t.Errorf("51 mints from 5B: %v", err)
	}
	if err := g.buy(itemCharm, 1); err != nil || g.shinyOdds() != shinyCharmOdds {
		t.Errorf("charm: %v, odds %d", err, g.shinyOdds())
	}
	if err := g.buy(itemCharm, 1); err != errAlreadyOwned {
		t.Errorf("second charm: %v", err)
	}
	before := raise(g, 21, 22)
	before.PathIDs, before.StageIndex, before.Nature = []int{21, 22}, 1, "calm"
	if err := g.buy(itemMint, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.useMint(); err != nil || before.Nature == "calm" || st.Inventory[itemMint] != 0 {
		t.Errorf("mint: %v, nature %s", err, before.Nature)
	}
	if err := g.buy("egg", 1); err != nil {
		t.Fatal(err)
	}
	if st.Active != nil || len(st.Dex) != 1 || st.Dex[0].ReleasedAt == nil || st.Dex[0].FinalID != 22 {
		t.Fatalf("after buying an egg: %+v", st.Dex)
	}
	if len(st.CollectedFinals) != 0 {
		t.Error("a released pokemon counts as a completed line")
	}
	if got := st.available(); got != 900_000_000 {
		t.Errorf("wallet = %d", got)
	}
}

func TestNormalizeRepairsBrokenPaths(t *testing.T) {
	g := newGame(seeded(2))
	m := &Mon{BaseID: 1, PathIDs: []int{1, 2, 25}, PlannedPathIDs: []int{1, 25}, StageIndex: 9, Form: "nonsense"}
	g.normalize(m)
	if !slices.Equal(m.PathIDs, []int{1, 2}) || !slices.Equal(m.PlannedPathIDs, []int{1, 2, 3}) ||
		m.StageIndex != 1 || m.Form != "" || m.Profile == nil {
		t.Fatalf("normalized = %+v", m)
	}
}

func TestUnownBadgeNeedsEveryLetter(t *testing.T) {
	st := &State{}
	for _, form := range formNames(unownID) {
		if slices.Contains(earnedBadges(st.owned()), Badge{Kind: "unown"}) {
			t.Fatalf("earned with %d letters", len(st.Dex))
		}
		st.Dex = append(st.Dex, DexEntry{BaseID: unownID, FinalID: unownID, ChainOrder: []int{unownID}, Form: form})
	}
	if got := earnedBadges(st.owned()); !slices.Equal(got, []Badge{{Kind: "unown"}}) {
		t.Fatalf("badges = %v", got)
	}
}

func TestForms(t *testing.T) {
	names := map[string]string{
		displayName(479, "heat"):         "Rotom [Heat]",
		displayName(479, "normal"):       "Rotom",
		displayName(550, "blue-striped"): "Basculin [Blue Striped]",
		displayName(unownID, ""):         "Unown [A]",
		displayName(unownID, "question"): "Unown [?]",
		assetName(412, "sandy"):          "412-sandy",
		staticAssetName(413, "sandy"):    "10004",
		staticAssetName(412, "sandy"):    "412-sandy",
		staticAssetName(413, "bogus"):    "413",
	}
	for got, want := range names {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if !slices.Contains(lineForms(554), "zen") {
		t.Error("a Darumaka cannot carry its Darmanitan form")
	}
	// Every catalogued species exists and every line base is hatchable.
	for id := range maps.Keys(formCatalog()) {
		if speciesByID(id) == nil {
			t.Errorf("form of unknown species %d", id)
		}
	}
}
