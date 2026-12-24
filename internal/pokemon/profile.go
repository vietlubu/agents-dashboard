package pokemon

import (
	"crypto/rand"
	"math"
	"slices"
)

const shedinjaID = 292

var statNames = [6]string{"hp", "attack", "defense", "special-attack", "special-defense", "speed"}

// natures are the 25 main-series natures, by the ids PokeTokenBar stores.
var natures = []string{
	"hardy", "lonely", "brave", "adamant", "naughty",
	"bold", "docile", "relaxed", "impish", "lax",
	"timid", "hasty", "serious", "jolly", "naive",
	"modest", "mild", "quiet", "bashful", "rash",
	"calm", "gentle", "sassy", "careful", "quirky",
}

// natureEffects are the raised and lowered statNames indexes; neutral natures are absent.
var natureEffects = map[string][2]int{
	"lonely": {1, 2}, "brave": {1, 5}, "adamant": {1, 3}, "naughty": {1, 4},
	"bold": {2, 1}, "relaxed": {2, 5}, "impish": {2, 3}, "lax": {2, 4},
	"timid": {5, 1}, "hasty": {5, 2}, "jolly": {5, 3}, "naive": {5, 4},
	"modest": {3, 1}, "mild": {3, 2}, "quiet": {3, 5}, "rash": {3, 4},
	"calm": {4, 1}, "gentle": {4, 2}, "sassy": {4, 5}, "careful": {4, 3},
}

// natureTenths is the stat multiplier in tenths: 9, 10 or 11.
func natureTenths(nature string, stat int) int {
	if effect, ok := natureEffects[nature]; ok {
		switch stat {
		case effect[0]:
			return 11
		case effect[1]:
			return 9
		}
	}
	return 10
}

// IVs are the individual values, 0 to 31.
type IVs struct {
	HP             int `json:"hp"`
	Attack         int `json:"attack"`
	Defense        int `json:"defense"`
	SpecialAttack  int `json:"specialAttack"`
	SpecialDefense int `json:"specialDefense"`
	Speed          int `json:"speed"`
}

func (v IVs) list() [6]int {
	return [6]int{v.HP, v.Attack, v.Defense, v.SpecialAttack, v.SpecialDefense, v.Speed}
}

// KnownMove is a move an individual has learned.
type KnownMove struct {
	Name  string `json:"name"`
	Level int    `json:"learnedAtLevel"`
}

// Profile is what makes one caught Pokémon distinct from another. The JSON keys are
// PokeTokenBar's.
type Profile struct {
	InstanceID    string `json:"instanceID"`
	Seed          uint64 `json:"seed"`
	Gender        string `json:"gender,omitempty"` // male|female|genderless
	IVs           IVs    `json:"ivs"`
	AbilitySlot   int    `json:"abilitySlot,omitempty"`
	AbilityName   string `json:"abilityName,omitempty"`
	AbilityHidden bool   `json:"abilityIsHidden"`
	Level         int    `json:"level"`
	// GrowthTokens is earned growth at 100% difficulty, without the repeat boost.
	GrowthTokens int64       `json:"growthTokens"`
	Moves        []KnownMove `json:"moves"`
}

// profileRNG is SplitMix64, seeded per individual so its traits are reproducible.
type profileRNG uint64

func newProfileRNG(seed uint64) profileRNG {
	if seed == 0 {
		seed = 0x9E3779B97F4A7C15
	}
	return profileRNG(seed)
}

func (r *profileRNG) next() uint64 {
	*r += 0x9E3779B97F4A7C15
	v := uint64(*r)
	v = (v ^ (v >> 30)) * 0xBF58476D1CE4E5B9
	v = (v ^ (v >> 27)) * 0x94D049BB133111EB
	return v ^ (v >> 31)
}

func newProfile(seed uint64) *Profile {
	rng := newProfileRNG(seed)
	iv := func() int { return int(rng.next() % 32) }
	return &Profile{
		InstanceID: rand.Text(),
		Seed:       seed,
		IVs: IVs{HP: iv(), Attack: iv(), Defense: iv(),
			SpecialAttack: iv(), SpecialDefense: iv(), Speed: iv()},
		Level: 5,
		Moves: []KnownMove{},
	}
}

// enrich fills the species-dependent traits: gender and ability slot once, then the ability
// name and the four latest level-up moves for the current species and level.
func (p *Profile) enrich(s *Species) {
	rng := newProfileRNG(p.Seed ^ 0xA11B1E5D9EED)
	if p.Gender == "" {
		switch {
		case s.Gender < 0:
			p.Gender = "genderless"
		case int(rng.next()%8) < s.Gender:
			p.Gender = "female"
		default:
			p.Gender = "male"
		}
	}

	var normal, hidden []Ability
	for _, a := range s.Abilities { // already in slot order
		if a.Hidden {
			hidden = append(hidden, a)
		} else {
			normal = append(normal, a)
		}
	}
	if p.AbilitySlot == 0 {
		var pick Ability
		switch {
		case len(hidden) > 0 && rng.next()%128 == 0:
			pick = hidden[rng.next()%uint64(len(hidden))]
		case len(normal) > 0:
			pick = normal[rng.next()%uint64(len(normal))]
		default:
			pick = s.Abilities[0]
		}
		p.AbilitySlot, p.AbilityHidden = pick.Slot, pick.Hidden
	}
	// An evolution keeps the slot when it has one, else falls back to a regular ability.
	at := slices.IndexFunc(s.Abilities, func(a Ability) bool {
		return a.Slot == p.AbilitySlot && a.Hidden == p.AbilityHidden
	})
	if at < 0 {
		at = slices.IndexFunc(s.Abilities, func(a Ability) bool { return a.Slot == p.AbilitySlot })
	}
	chosen := append(normal, hidden...)[0]
	if at >= 0 {
		chosen = s.Abilities[at]
	}
	p.AbilityName, p.AbilitySlot, p.AbilityHidden = chosen.Name, chosen.Slot, chosen.Hidden

	p.Moves = []KnownMove{}
	for _, m := range s.Moves {
		if m.Level <= p.Level {
			p.Moves = append(p.Moves, KnownMove(m))
		}
	}
	if extra := len(p.Moves) - 4; extra > 0 {
		p.Moves = p.Moves[extra:]
	}
}

// advanceGrowth raises the growth high-water mark and the level it earns. A cheaper difficulty
// or an import never takes a level back.
func (p *Profile) advanceGrowth(tokens int64, r Rarity) {
	p.GrowthTokens = clampTokens(max(p.GrowthTokens, tokens))
	total := r.graduationTokens()
	earned := 5 + int(min(p.GrowthTokens, total)*95/total)
	p.Level = min(100, max(p.Level, earned))
}

// rebase carries an individual to another species identity (Ditto's reveal): the growth
// fraction, seed and IVs stay, every species-dependent trait is rolled again.
func (p *Profile) rebase(from, to Rarity) {
	fraction := min(1, float64(p.GrowthTokens)/float64(from.graduationTokens()))
	p.GrowthTokens = int64(math.Floor(fraction * float64(to.graduationTokens())))
	p.Gender, p.AbilityName, p.AbilitySlot, p.AbilityHidden = "", "", 0, false
	p.Moves = []KnownMove{}
	p.advanceGrowth(p.GrowthTokens, to)
}

func (p *Profile) sanitize() {
	clampIV := func(v *int) { *v = min(31, max(0, *v)) }
	for _, v := range []*int{&p.IVs.HP, &p.IVs.Attack, &p.IVs.Defense,
		&p.IVs.SpecialAttack, &p.IVs.SpecialDefense, &p.IVs.Speed} {
		clampIV(v)
	}
	p.Level = min(100, max(5, p.Level))
	p.GrowthTokens = clampTokens(p.GrowthTokens)
	if !slices.Contains([]string{"male", "female", "genderless"}, p.Gender) {
		p.Gender = ""
	}
	if p.InstanceID == "" {
		p.InstanceID = rand.Text()
	}
	// Ability and moves are rewritten from the embedded species by the next enrich.
}

// Stat is one computed stat of an individual.
type Stat struct {
	Name  string `json:"name"`
	Base  int    `json:"base"`
	IV    int    `json:"iv"`
	Value int    `json:"value"`
}

func computeStats(s *Species, p *Profile, nature string) []Stat {
	ivs := p.IVs.list()
	out := make([]Stat, len(statNames))
	for i, name := range statNames {
		value := (2*s.Stats[i] + ivs[i]) * p.Level / 100
		switch {
		case i == 0 && s.ID == shedinjaID:
			value = 1
		case i == 0:
			value += p.Level + 10
		default:
			value = (value + 5) * natureTenths(nature, i) / 10
		}
		out[i] = Stat{Name: name, Base: s.Stats[i], IV: ivs[i], Value: value}
	}
	return out
}
