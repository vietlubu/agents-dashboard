// Command pokemon-data regenerates internal/pokemon/species.json from PokéAPI.
//
// It is a development-time tool: the application embeds the file it writes and never calls
// PokéAPI for species data at run time. Run it through `go generate ./internal/pokemon`.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"slices"
	"time"
)

const (
	endpoint     = "https://graphql.pokeapi.co/v1beta2"
	speciesCount = 649 // the last species with a Gen V animated sprite
)

const query = `{ pokemonspecies(where:{id:{_lte:649}}, order_by:{id:asc}) {
  id capture_rate is_legendary is_mythical gender_rate evolves_from_species_id
  pokemonspeciesnames(where:{language:{name:{_eq:"en"}}}) { name }
  pokemons(where:{is_default:{_eq:true}}) {
    pokemontypes(order_by:{slot:asc}) { type { name } }
    pokemonstats { base_stat stat { name } }
    pokemonabilities(order_by:{slot:asc}) { slot is_hidden ability { name } }
    pokemonmoves(where:{movelearnmethod:{name:{_eq:"level-up"}}, versiongroup:{name:{_eq:"black-2-white-2"}}}) { level move { name } }
  } } }`

var statOrder = [6]string{"hp", "attack", "defense", "special-attack", "special-defense", "speed"}

type named struct {
	Name string `json:"name"`
}

type response struct {
	Data struct {
		Species []struct {
			ID        int     `json:"id"`
			Rate      int     `json:"capture_rate"`
			Legendary bool    `json:"is_legendary"`
			Mythical  bool    `json:"is_mythical"`
			Gender    int     `json:"gender_rate"`
			From      int     `json:"evolves_from_species_id"`
			Names     []named `json:"pokemonspeciesnames"`
			Pokemons  []struct {
				Types []struct {
					Type named `json:"type"`
				} `json:"pokemontypes"`
				Stats []struct {
					Base int   `json:"base_stat"`
					Stat named `json:"stat"`
				} `json:"pokemonstats"`
				Abilities []struct {
					Slot    int   `json:"slot"`
					Hidden  bool  `json:"is_hidden"`
					Ability named `json:"ability"`
				} `json:"pokemonabilities"`
				Moves []struct {
					Level int   `json:"level"`
					Move  named `json:"move"`
				} `json:"pokemonmoves"`
			} `json:"pokemons"`
		} `json:"pokemonspecies"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// The output shapes mirror pokemon.Species. They are declared here because that package
// embeds the file this command writes, so it cannot be imported before the file exists.
type species struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Rate      int       `json:"rate"`
	From      int       `json:"from,omitempty"`
	Gender    int       `json:"gender"`
	Legendary bool      `json:"legendary,omitempty"`
	Types     []string  `json:"types"`
	Stats     [6]int    `json:"stats"`
	Abilities []ability `json:"abilities"`
	Moves     []move    `json:"moves"`
}

type ability struct {
	Name   string `json:"name"`
	Slot   int    `json:"slot"`
	Hidden bool   `json:"hidden,omitempty"`
}

type move struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
}

func main() {
	out := flag.String("out", "species.json", "file to write")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "pokemon-data:", err)
		os.Exit(1)
	}
}

func run(out string) error {
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("query pokeapi: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("query pokeapi: %s", resp.Status)
	}
	var data response
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	if len(data.Errors) > 0 {
		return fmt.Errorf("query pokeapi: %s", data.Errors[0].Message)
	}
	list, err := convert(data)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, append(encoded, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %d species to %s (%d bytes)\n", len(list), out, len(encoded))
	return nil
}

func convert(data response) ([]species, error) {
	if n := len(data.Data.Species); n != speciesCount {
		return nil, fmt.Errorf("got %d species, want %d", n, speciesCount)
	}
	list := make([]species, 0, speciesCount)
	for i, raw := range data.Data.Species {
		if raw.ID != i+1 || len(raw.Names) == 0 || len(raw.Pokemons) == 0 {
			return nil, fmt.Errorf("species #%d is missing or incomplete", i+1)
		}
		p := raw.Pokemons[0]
		s := species{
			ID: raw.ID, Name: raw.Names[0].Name, Rate: raw.Rate, From: raw.From, Gender: raw.Gender,
			Legendary: raw.Legendary || raw.Mythical,
			Types:     []string{}, Abilities: []ability{}, Moves: []move{},
		}
		for _, t := range p.Types {
			s.Types = append(s.Types, t.Type.Name)
		}
		for _, st := range p.Stats {
			if at := slices.Index(statOrder[:], st.Stat.Name); at >= 0 {
				s.Stats[at] = st.Base
			}
		}
		if slices.Contains(s.Stats[:], 0) || len(s.Types) == 0 || len(p.Abilities) == 0 {
			return nil, fmt.Errorf("species #%d has no stats, types or abilities", raw.ID)
		}
		for _, a := range p.Abilities {
			s.Abilities = append(s.Abilities, ability{Name: a.Ability.Name, Slot: a.Slot, Hidden: a.Hidden})
		}
		lowest := map[string]int{}
		for _, m := range p.Moves {
			if level, seen := lowest[m.Move.Name]; !seen || m.Level < level {
				lowest[m.Move.Name] = m.Level
			}
		}
		for name, level := range lowest {
			s.Moves = append(s.Moves, move{Name: name, Level: level})
		}
		slices.SortFunc(s.Moves, func(a, b move) int {
			return cmp.Or(cmp.Compare(a.Level, b.Level), cmp.Compare(a.Name, b.Name))
		})
		list = append(list, s)
	}
	return list, nil
}
