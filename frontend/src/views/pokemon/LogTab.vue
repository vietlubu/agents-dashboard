<script setup lang="ts">
import { ref } from "vue";
import type { LogEntry, View } from "@/api/pokemon";
import Card from "@/components/ui/Card.vue";
import RarityTag from "@/components/pokemon/RarityTag.vue";
import ShinyMark from "@/components/pokemon/ShinyMark.vue";
import SpeciesModal from "@/components/pokemon/SpeciesModal.vue";
import Sprite from "@/components/pokemon/Sprite.vue";
import { formatDay } from "@/lib/format";
import { titleCase } from "@/lib/pokemon";
import { useSettingsStore } from "@/stores/settings";

/** Every individual: the one being raised first, then the newest. */
const props = defineProps<{ view: View }>();
const settings = useSettingsStore();
const selected = ref<LogEntry | null>(null);

function status(entry: LogEntry): string {
  return entry.raising ? "raising" : entry.released ? "released" : "graduated";
}
</script>

<template>
  <Card>
    <div v-if="!props.view.log.length" class="empty">{{ $t('pokemon.log.empty') }}</div>
    <div v-else class="table-wrap">
      <table class="data">
        <thead>
          <tr>
            <th>{{ $t('pokemon.home.line') }}</th>
            <th>{{ $t('pokemon.log.name') }}</th>
            <th>{{ $t('pokemon.log.rarity') }}</th>
            <th>{{ $t('pokemon.log.nature') }}</th>
            <th class="right">{{ $t('pokemon.log.level') }}</th>
            <th>{{ $t('pokemon.log.date') }}</th>
            <th>{{ $t('pokemon.log.status') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="entry in props.view.log" :key="entry.id" @click="selected = entry">
            <td>
              <span class="chain">
                <Sprite v-for="step in entry.chain" :id="step.speciesId" :key="step.speciesId" :form="step.form" :shiny="entry.shiny" :size="40" />
              </span>
            </td>
            <td>
              <button class="name" @click.stop="selected = entry">{{ entry.name }}</button>
              <ShinyMark v-if="entry.shiny" />
            </td>
            <td><RarityTag :rarity="entry.rarity" /></td>
            <td>{{ entry.nature ? titleCase(entry.nature) : '—' }}</td>
            <td class="right num">{{ entry.level }}</td>
            <td class="num">{{ entry.caughtAt ? formatDay(entry.caughtAt, settings.timezone) : '—' }}</td>
            <td>
              <span class="tag" :class="{ 'tag-ok': entry.raising }">{{ $t(`pokemon.log.${status(entry)}`) }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </Card>

  <SpeciesModal
    v-if="selected"
    :id="selected.speciesId"
    :form="selected.form"
    :shiny="selected.shiny"
    @close="selected = null"
  />
</template>

<style scoped>
tbody tr {
  cursor: pointer;
}

.chain {
  display: inline-flex;
}

.name {
  padding: 0;
  background: none;
  border: 0;
  cursor: pointer;
}
</style>
