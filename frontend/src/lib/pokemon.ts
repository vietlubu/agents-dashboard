// Wording and order shared by the Pokémon tabs and toasts.
import type { Badge, Moment } from "@/api/pokemon";

type Translate = (key: string, named?: Record<string, unknown>) => string;

export const RARITIES = ["common", "uncommon", "rare", "legendary"];

/** "blue-striped" becomes "Blue Striped": names PokéAPI only has in English. */
export function titleCase(slug: string): string {
  return slug
    .split("-")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");
}

export function regionName(t: Translate, id: string): string {
  return id === "national" ? t("pokemon.dex.national") : titleCase(id);
}

export function badgeName(t: Translate, badge: Badge): string {
  return t(`pokemon.badge.${badge.kind}`, { region: titleCase(badge.region) });
}

export function momentText(t: Translate, moment: Moment): string {
  switch (moment.kind) {
    case "hatch":
      return t(moment.shiny ? "pokemon.moment.hatchShiny" : "pokemon.moment.hatch", { name: moment.name });
    case "candy":
      return t("pokemon.moment.candy", { provider: titleCase(moment.provider), count: moment.count });
    case "badge":
      return t("pokemon.moment.badge", {
        badge: badgeName(t, { kind: moment.badge, region: moment.region }),
      });
    default:
      return t(`pokemon.moment.${moment.kind}`, { name: moment.name, from: moment.from });
  }
}
