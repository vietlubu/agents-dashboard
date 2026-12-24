package pokemon

import "testing"

// Golden values from a real PokeTokenBar save: the generator must reproduce its individuals.
func TestProfileMatchesPokeTokenBar(t *testing.T) {
	p := newProfile(13546569293550734194)
	if want := (IVs{HP: 24, Attack: 16, Defense: 9, SpecialAttack: 3, SpecialDefense: 11, Speed: 19}); p.IVs != want {
		t.Fatalf("ivs = %+v, want %+v", p.IVs, want)
	}
	p.advanceGrowth(216720052, RarityCommon)
	p.enrich(speciesByID(21))
	if p.Gender != "female" || p.AbilityName != "keen-eye" || p.AbilitySlot != 1 || p.AbilityHidden {
		t.Errorf("traits = %s, %s, %d, %v", p.Gender, p.AbilityName, p.AbilitySlot, p.AbilityHidden)
	}
	if p.Level != 32 {
		t.Errorf("level = %d, want 32", p.Level)
	}
	want := []KnownMove{{"aerial-ace", 17}, {"mirror-move", 21}, {"agility", 25}, {"assurance", 29}}
	if len(p.Moves) != 4 || [4]KnownMove(p.Moves) != [4]KnownMove(want) {
		t.Errorf("moves = %v, want %v", p.Moves, want)
	}
}

func TestComputeStats(t *testing.T) {
	p := newProfile(1)
	p.Level, p.IVs = 100, IVs{HP: 31, Attack: 31, Defense: 31, SpecialAttack: 31, SpecialDefense: 31, Speed: 31}
	stats := computeStats(speciesByID(1), p, "adamant") // Bulbasaur 45/49/49/65/65/45
	want := []int{231, 147, 134, 149, 166, 126}
	for i, s := range stats {
		if s.Value != want[i] {
			t.Errorf("%s = %d, want %d", s.Name, s.Value, want[i])
		}
	}
	if hp := computeStats(speciesByID(shedinjaID), p, "")[0].Value; hp != 1 {
		t.Errorf("shedinja hp = %d", hp)
	}
}
