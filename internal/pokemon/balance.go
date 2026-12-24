package pokemon

import "math"

// Rarity is derived from the first species of an evolution line and shared by all of it.
type Rarity string

const (
	RarityCommon    Rarity = "common"
	RarityUncommon  Rarity = "uncommon"
	RarityRare      Rarity = "rare"
	RarityLegendary Rarity = "legendary"
)

// Token economy at 100% difficulty.
const (
	eggHatchTokens = 5_000_000
	candyXP        = 100_000_000
	candyWeekly    = 5 // Rare Candy for a maxed weekly limit; a session limit gives one

	candyPrice = 500_000_000
	mintPrice  = 100_000_000
	charmPrice = 3_000_000_000
	eggPrice   = 1_000_000_000

	shinyOdds      = 64
	shinyCharmOdds = 48
	dittoOdds      = 128

	minPercent     = 10
	maxPercent     = 200
	defaultPercent = 100

	// maxTokens bounds every token count read from a save, far above real usage and low
	// enough that sums and products of the values below stay inside int64.
	maxTokens = 1_000_000_000_000_000
)

// captureCeiling is the highest capture rate that still means "this rarity or better". It is
// zero for a legendary, which capture rate alone cannot express.
func (r Rarity) captureCeiling() int {
	switch r {
	case RarityCommon:
		return 255
	case RarityUncommon:
		return 120
	case RarityRare:
		return 45
	}
	return 0
}

// graduationTokens is what a whole line costs, however many forms it has.
func (r Rarity) graduationTokens() int64 {
	switch r {
	case RarityUncommon:
		return 1_875_000_000
	case RarityRare:
		return 3_000_000_000
	case RarityLegendary:
		return 6_000_000_000
	}
	return 750_000_000
}

func (s *Species) rarity() Rarity {
	switch {
	case s.Legendary:
		return RarityLegendary
	case s.Rate <= RarityRare.captureCeiling():
		return RarityRare
	case s.Rate <= RarityUncommon.captureCeiling():
		return RarityUncommon
	}
	return RarityCommon
}

// rarityOf is the rarity of the line starting at baseID.
func rarityOf(baseID int) Rarity {
	if s := speciesByID(baseID); s != nil {
		return s.rarity()
	}
	return RarityCommon
}

// roundDiv is a/b rounded half up, for non-negative operands.
func roundDiv(a, b int64) int64 { return (2*a + b) / (2 * b) }

// phaseTokens is the cost of leaving the given 0-based stage: stage i of k forms costs
// i/(1+…+k) of the line's total, so later stages cost more. A boosted line grows twice as fast.
func phaseTokens(r Rarity, forms, stage int, boost bool) int64 {
	k := int64(max(1, forms))
	cost := roundDiv(r.graduationTokens()*int64(stage+1), k*(k+1)/2)
	if boost {
		cost = roundDiv(cost, 2)
	}
	return max(1, cost)
}

// scaled applies a difficulty percentage to a token amount.
func scaled(base int64, percent int) int64 {
	return max(1, (base*int64(percent)+50)/100)
}

func clampPercent(p int) int { return min(max(p, minPercent), maxPercent) }

func clampTokens(n int64) int64 { return min(max(0, n), maxTokens) }

// rescale keeps the earned fraction of a phase when its cost changes. Rounding never turns an
// incomplete phase into a complete one.
func rescale(credits, base int64, from, to int) int64 {
	before, after := scaled(base, from), scaled(base, to)
	next := int64(min(maxTokens, math.Floor(float64(credits)/float64(before)*float64(after))))
	if credits < before {
		return min(after-1, next)
	}
	return next
}
