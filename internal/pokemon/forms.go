package pokemon

import (
	"slices"
	"strconv"
	"strings"
	"sync"
)

const unownID = 201

// formEntry is one appearance of a species. PokemonID is the PokéAPI variety whose static PNG
// holds it; zero means the static sprite is named like the animated one.
type formEntry struct {
	name      string
	pokemonID int
}

// formCatalog lists every species with several Gen V appearances, the default first. The
// default keeps the plain <id> sprite names.
var formCatalog = sync.OnceValue(func() map[int][]formEntry {
	plain := func(names ...string) []formEntry {
		out := make([]formEntry, len(names))
		for i, name := range names {
			out[i].name = name
		}
		return out
	}
	unown := plain(strings.Split("abcdefghijklmnopqrstuvwxyz", "")...)
	unown = append(unown, plain("exclamation", "question")...)
	return map[int][]formEntry{
		unownID: unown,
		351:     {{"normal", 0}, {"sunny", 10013}, {"rainy", 10014}, {"snowy", 10015}},
		386:     {{"normal", 0}, {"attack", 10001}, {"defense", 10002}, {"speed", 10003}},
		412:     plain("plant", "sandy", "trash"),
		413:     {{"plant", 0}, {"sandy", 10004}, {"trash", 10005}},
		421:     plain("overcast", "sunshine"),
		422:     plain("west", "east"),
		423:     plain("west", "east"),
		479:     {{"normal", 0}, {"heat", 10008}, {"wash", 10009}, {"frost", 10010}, {"fan", 10011}, {"mow", 10012}},
		487:     {{"altered", 0}, {"origin", 10007}},
		492:     {{"land", 0}, {"sky", 10006}},
		493: plain("normal", "fighting", "flying", "poison", "ground", "rock", "bug", "ghost", "steel",
			"fire", "water", "grass", "electric", "psychic", "ice", "dragon", "dark", "fairy"),
		550: {{"red-striped", 0}, {"blue-striped", 10016}},
		555: {{"standard", 0}, {"zen", 10017}},
		585: plain("spring", "summer", "autumn", "winter"),
		586: plain("spring", "summer", "autumn", "winter"),
		641: {{"incarnate", 0}, {"therian", 10019}},
		642: {{"incarnate", 0}, {"therian", 10020}},
		645: {{"incarnate", 0}, {"therian", 10021}},
		646: {{"normal", 0}, {"black", 10022}, {"white", 10023}},
		647: {{"ordinary", 0}, {"resolute", 10024}},
		648: {{"aria", 0}, {"pirouette", 10018}},
		649: plain("normal", "douse", "shock", "burn", "chill"),
	}
})

// lineBase maps catalogued species whose line starts elsewhere. The form is chosen at hatch,
// so a Cherubi already knows which Cherrim it will become.
var lineBase = map[int]int{413: 412, 421: 420, 423: 422, 555: 554, 586: 585}

func formNames(id int) []string {
	entries := formCatalog()[id]
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.name
	}
	return out
}

// formSpecies lists the species of a line that change appearance with the individual's form.
func formSpecies(baseID int) []int {
	var out []int
	for id := range formCatalog() {
		base := id
		if b, ok := lineBase[id]; ok {
			base = b
		}
		if base == baseID {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// lineForms is every form an individual of the line can carry, the default first.
func lineForms(baseID int) []string {
	var out []string
	for _, id := range formSpecies(baseID) {
		for _, name := range formNames(id) {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

func resolveIn(forms []string, form string) string {
	if len(forms) == 0 {
		return ""
	}
	if slices.Contains(forms, form) {
		return form
	}
	return forms[0]
}

// resolveForm is the appearance of an individual at one species: its own form when the species
// has it, else the species default. Empty for species with a single appearance.
func resolveForm(id int, form string) string { return resolveIn(formNames(id), form) }

// resolveLineForm normalizes the form an individual stores.
func resolveLineForm(baseID int, form string) string { return resolveIn(lineForms(baseID), form) }

func isDefaultForm(id int, form string) bool { return resolveForm(id, form) == resolveForm(id, "") }

// rollForm picks a form; ones already collected weigh half.
func rollForm(roll uint64, forms []string, collected map[string]bool) string {
	weight := func(form string) int {
		if collected[form] {
			return 1
		}
		return 2
	}
	total := 0
	for _, form := range forms {
		total += weight(form)
	}
	left := int(roll % uint64(total))
	for _, form := range forms {
		if left -= weight(form); left < 0 {
			return form
		}
	}
	return forms[len(forms)-1]
}

// assetName names animated sprites and cache files: <id>, or <id>-<form> off the default.
func assetName(id int, form string) string {
	if isDefaultForm(id, form) {
		return strconv.Itoa(id)
	}
	return strconv.Itoa(id) + "-" + form
}

// staticAssetName names static PNGs, where separate varieties live under their own id.
func staticAssetName(id int, form string) string {
	form = resolveForm(id, form)
	for _, e := range formCatalog()[id] {
		if e.name == form && e.pokemonID != 0 {
			return strconv.Itoa(e.pokemonID)
		}
	}
	return assetName(id, form)
}

// formLabel is the readable form name: "blue-striped" becomes "Blue Striped", and Unown shows
// its symbol.
func formLabel(id int, form string) string {
	form = resolveForm(id, form)
	if id == unownID {
		switch form {
		case "exclamation":
			return "!"
		case "question":
			return "?"
		}
		return strings.ToUpper(form)
	}
	words := strings.Split(form, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// displayName adds the form to the species name. Unown always names its letter; the others
// only a non-default form.
func displayName(id int, form string) string {
	s := speciesByID(id)
	if s == nil {
		return "#" + strconv.Itoa(id)
	}
	if id != unownID && isDefaultForm(id, form) {
		return s.Name
	}
	return s.Name + " [" + formLabel(id, form) + "]"
}
