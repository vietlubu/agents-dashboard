// Package pokemon raises a Pokémon companion on the tokens the dashboard records: usage
// hatches an egg, evolves what hatched and graduates it into the Pokédex.
//
// Species data is embedded, so the rules run offline and synchronously; only sprites need
// the network.
package pokemon

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:generate go run ../../cmd/pokemon-data
//go:embed species.json
var speciesJSON []byte

// maxSpeciesID is the last National Dex number with a Gen V animated sprite.
const maxSpeciesID = 649

// dittoID never hatches: it only appears by revealing a disguise.
const dittoID = 132

// Species is one entry of the embedded dataset.
type Species struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Rate      int       `json:"rate"`
	From      int       `json:"from,omitempty"` // 0 = start of its evolution line
	Gender    int       `json:"gender"`         // female eighths; -1 = genderless
	Legendary bool      `json:"legendary,omitempty"`
	Types     []string  `json:"types"`
	Stats     [6]int    `json:"stats"` // in statNames order
	Abilities []Ability `json:"abilities"`
	Moves     []Move    `json:"moves"` // by level, then name
}

// Ability is one ability slot of a species.
type Ability struct {
	Name   string `json:"name"`
	Slot   int    `json:"slot"`
	Hidden bool   `json:"hidden,omitempty"`
}

// Move is a level-up move and the lowest level it is learned at.
type Move struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
}

type speciesIndex struct {
	byID     map[int]*Species
	children map[int][]int // by id
	bases    []*Species    // hatchable species, by id
}

// dex is the parsed dataset. The file is compiled in, so a malformed one is a build error
// and panics rather than being handled.
var dex = sync.OnceValue(func() *speciesIndex {
	var list []Species
	if err := json.Unmarshal(speciesJSON, &list); err != nil {
		panic(fmt.Sprintf("pokemon: embedded species.json: %v", err))
	}
	ix := &speciesIndex{byID: make(map[int]*Species, len(list)), children: map[int][]int{}}
	for i := range list {
		s := &list[i]
		ix.byID[s.ID] = s
		if s.From != 0 {
			ix.children[s.From] = append(ix.children[s.From], s.ID)
		} else if s.ID != dittoID {
			ix.bases = append(ix.bases, s)
		}
	}
	return ix
})

func speciesByID(id int) *Species { return dex().byID[id] }

func childrenOf(id int) []int { return dex().children[id] }
