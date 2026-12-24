<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import type { DexSpecies, View } from "@/api/pokemon";
import Card from "@/components/ui/Card.vue";
import Select from "@/components/ui/Select.vue";
import Toggle from "@/components/ui/Toggle.vue";
import ShinyMark from "@/components/pokemon/ShinyMark.vue";
import SpeciesModal from "@/components/pokemon/SpeciesModal.vue";
import Sprite from "@/components/pokemon/Sprite.vue";
import { badgeName, RARITIES, regionName } from "@/lib/pokemon";

/** Every species owned so far, filtered here: the whole list is at most 649 rows. */
const props = defineProps<{ view: View }>();
const { t } = useI18n();

const region = ref("national");
const search = ref("");
const rarity = ref("");
const sort = ref("number");
const shinyOnly = ref(false);
const selected = ref<DexSpecies | null>(null);

const rarityOptions = computed(() => RARITIES.map((id) => ({ value: id, label: t(`pokemon.rarity.${id}`) })));
const sortOptions = computed(() =>
  ["number", "name", "rarity"].map((id) => ({ value: id, label: t(`pokemon.dex.sort.${id}`) }))
);

const species = computed(() => {
  const text = search.value.trim().toLowerCase().replace(/^#0*/, "");
  const list = props.view.dex.filter(
    (s) =>
      (region.value === "national" || s.region === region.value) &&
      (!rarity.value || s.rarity === rarity.value) &&
      (!shinyOnly.value || s.shiny) &&
      (!text || s.name.toLowerCase().includes(text) || String(s.id).startsWith(text))
  );
  if (sort.value === "name") list.sort((a, b) => a.name.localeCompare(b.name));
  if (sort.value === "rarity") list.sort((a, b) => RARITIES.indexOf(b.rarity) - RARITIES.indexOf(a.rarity));
  return list;
});
</script>

<template>
  <Card>
    <div class="regions" role="group" :aria-label="$t('pokemon.dex.regions')">
      <button
        v-for="r in props.view.regions"
        :key="r.id"
        class="btn region"
        :class="{ 'btn-primary': region === r.id }"
        :aria-pressed="region === r.id"
        @click="region = r.id"
      >
        <span>{{ regionName($t, r.id) }}</span>
        <span class="num">{{ r.owned }}/{{ r.total }}</span>
        <span v-if="r.shiny" class="num">✨ {{ r.shiny }}</span>
      </button>
    </div>

    <div v-if="props.view.badges.length" class="row-wrap badges">
      <span v-for="badge in props.view.badges" :key="badge.kind + badge.region" class="tag tag-ok">
        {{ badgeName($t, badge) }}
      </span>
    </div>

    <div class="row-wrap filters">
      <input
        v-model="search"
        class="input search"
        type="search"
        :placeholder="$t('pokemon.dex.search')"
        :aria-label="$t('pokemon.dex.search')"
      />
      <Select v-model="rarity" :options="rarityOptions" :placeholder="$t('pokemon.dex.anyRarity')" :aria-label="$t('pokemon.dex.anyRarity')" />
      <Select v-model="sort" :options="sortOptions" :aria-label="$t('pokemon.dex.sortBy')" />
      <Toggle v-model="shinyOnly" :label="$t('pokemon.dex.shinyOnly')" />
    </div>

    <div v-if="!props.view.dex.length" class="empty">{{ $t('pokemon.dex.empty') }}</div>
    <div v-else-if="!species.length" class="empty">{{ $t('pokemon.dex.noMatch') }}</div>
    <div v-else class="cells">
      <button v-for="s in species" :key="s.id" class="cell" :class="`rarity-${s.rarity}`" @click="selected = s">
        <span class="cell-head num">
          <span class="number">#{{ String(s.id).padStart(3, '0') }}</span>
          <ShinyMark v-if="s.shiny" />
        </span>
        <Sprite :id="s.id" :shiny="s.shiny && !s.normal" :size="72" />
        <span class="cell-name">{{ s.name }}</span>
        <span class="faint cell-note">
          <template v-if="s.raising">{{ $t('pokemon.log.raising') }}</template>
          <template v-else-if="s.formsTotal">{{ $t('pokemon.dex.forms', { n: s.forms, total: s.formsTotal }) }}</template>
        </span>
      </button>
    </div>
  </Card>

  <SpeciesModal v-if="selected" :id="selected.id" :shiny="selected.shiny && !selected.normal" @close="selected = null" />
</template>

<style scoped>
.regions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.badges {
  margin-top: 12px;
}

.filters {
  margin: 16px 0;
  gap: 8px 12px;
}

.search {
  width: 220px;
}

.cells {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
  gap: 8px;
}

.cell {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  padding: 8px;
  background: var(--bg-sunken);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.cell:hover {
  border-color: var(--rarity);
}

.cell-head {
  display: flex;
  justify-content: space-between;
  width: 100%;
  min-height: 20px;
  font-size: 12px;
}

.number {
  color: var(--rarity);
}

.cell-name {
  font-size: 13px;
}

.cell-note {
  min-height: 16px;
  font-size: 11px;
}
</style>
