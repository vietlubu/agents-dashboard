// Pokémon companion API: the page view, the player's actions, and import and backups.
import * as Pokemon from "@bindings/github.com/vietlubu/agents-dashboard/internal/service/pokemonservice";
import type * as Models from "@bindings/github.com/vietlubu/agents-dashboard/internal/pokemon/models";
import type * as LimitModels from "@bindings/github.com/vietlubu/agents-dashboard/internal/limits/models";

/** The generated models type every Go slice as nullable; here they are always arrays. */
type Lists<T> = { [K in keyof T]: NonNullable<T[K]> extends (infer U)[] ? Lists<U>[] : T[K] };

export type LineStep = Models.LineStep;
export type Active = Lists<Models.ActiveView>;
export type Egg = Models.EggView;
export type DexSpecies = Models.DexSpecies;
export type LogEntry = Lists<Models.LogEntry>;
export type Region = Models.Region;
export type Badge = Models.Badge;
export type Item = Models.Item;
export type ShopItem = Models.ShopItem;
export type CompanionSettings = Models.Settings;
export type LimitWindow = LimitModels.Window;
export type ProviderLimits = Lists<Models.ProviderLimits>;
export type CandyPlan = Models.CandyPlan;
export type ImportPreview = Models.ImportPreview;
export type Backup = Models.Backup;
export type Moment = Models.Event;
export type Individual = Omit<Lists<Models.Individual>, "entry"> & { entry: LogEntry };
export type SpeciesDetail = Omit<Lists<Models.SpeciesDetail>, "individuals"> & { individuals: Individual[] };
export type View = Omit<Lists<Models.View>, "active" | "log"> & { active: Active | null; log: LogEntry[] };

const logEntry = (e: Models.LogEntry): LogEntry => ({ ...e, chain: e.chain ?? [] });

export async function view(): Promise<View> {
  const v = await Pokemon.View();
  return {
    ...v,
    active: v.active ? { ...v.active, line: v.active.line ?? [] } : null,
    dex: v.dex ?? [],
    log: (v.log ?? []).map(logEntry),
    regions: v.regions ?? [],
    badges: v.badges ?? [],
    bag: v.bag ?? [],
    shop: v.shop ?? [],
    limits: (v.limits ?? []).map((p) => ({ ...p, windows: p.windows ?? [] })),
  };
}

export async function species(id: number): Promise<SpeciesDetail> {
  const s = await Pokemon.Species(id);
  return {
    ...s,
    types: s.types ?? [],
    stats: s.stats ?? [],
    forms: s.forms ?? [],
    individuals: (s.individuals ?? []).map((i) => ({
      ...i,
      entry: logEntry(i.entry),
      stats: i.stats ?? [],
      moves: i.moves ?? [],
    })),
  };
}

export async function backups(): Promise<Backup[]> {
  return (await Pokemon.Backups()) ?? [];
}

export const buy = Pokemon.Buy as (item: string, count: number) => Promise<void>;
export const previewCandy = Pokemon.PreviewCandy as (count: number) => Promise<CandyPlan>;
export const useCandy = Pokemon.UseCandy as (count: number) => Promise<void>;
export const useMint = Pokemon.UseMint as () => Promise<void>;
export const updateSettings = Pokemon.UpdateSettings as (settings: CompanionSettings) => Promise<void>;
export const refreshLimits = Pokemon.RefreshLimits as () => Promise<void>;
/** Empty content means the save PokeTokenBar keeps on this machine. */
export const inspectImport = Pokemon.InspectImport as (content: string) => Promise<ImportPreview>;
export const importSave = Pokemon.Import as (content: string) => Promise<void>;
export const restore = Pokemon.Restore as (name: string) => Promise<void>;
