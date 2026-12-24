package service

import "github.com/vietlubu/agents-dashboard/internal/pokemon"

// PokemonService exposes the Pokémon companion.
type PokemonService struct {
	deps *Deps
}

// NewPokemonService builds the companion service.
func NewPokemonService(deps *Deps) *PokemonService { return &PokemonService{deps: deps} }

// View returns everything the Pokémon page shows.
func (s *PokemonService) View() (pokemon.View, error) { return s.deps.Pokemon.View() }

// Species returns the page of an owned species.
func (s *PokemonService) Species(id int) (pokemon.SpeciesDetail, error) {
	return s.deps.Pokemon.Species(id)
}

// Buy spends wallet tokens: rareCandy, mint, shinyCharm, egg, egg-uncommon or egg-rare. An egg
// releases the Pokémon being raised.
func (s *PokemonService) Buy(item string, count int) error { return s.deps.Pokemon.Buy(item, count) }

// PreviewCandy tells what using some Rare Candy would do.
func (s *PokemonService) PreviewCandy(count int) (pokemon.CandyPlan, error) {
	return s.deps.Pokemon.PreviewCandy(count)
}

// UseCandy feeds Rare Candy to the Pokémon being raised.
func (s *PokemonService) UseCandy(count int) error { return s.deps.Pokemon.UseCandy(count) }

// UseMint gives the Pokémon being raised another nature.
func (s *PokemonService) UseMint() error { return s.deps.Pokemon.UseMint() }

// UpdateSettings stores the difficulty and the switches.
func (s *PokemonService) UpdateSettings(settings pokemon.Settings) error {
	return s.deps.Pokemon.UpdateSettings(settings)
}

// RefreshLimits reads the Claude and Codex limits now.
func (s *PokemonService) RefreshLimits() error { return s.deps.Pokemon.RefreshLimits() }

// InspectImport describes a PokeTokenBar save without changing anything. Empty content means
// the save PokeTokenBar keeps on this machine.
func (s *PokemonService) InspectImport(content string) (pokemon.ImportPreview, error) {
	return s.deps.Pokemon.InspectImport(content)
}

// Import replaces the progress with a PokeTokenBar save, after backing up the current one.
func (s *PokemonService) Import(content string) error { return s.deps.Pokemon.Import(content) }

// Backups lists the saved copies of the progress, newest first.
func (s *PokemonService) Backups() ([]pokemon.Backup, error) { return s.deps.Pokemon.Backups() }

// Restore puts a backup back, after backing up the current progress.
func (s *PokemonService) Restore(name string) error { return s.deps.Pokemon.Restore(name) }
