<script setup lang="ts">
import { computed } from "vue";
import type { View } from "@/api/pokemon";
import Card from "@/components/ui/Card.vue";
import GrowthBar from "@/components/pokemon/GrowthBar.vue";
import RarityTag from "@/components/pokemon/RarityTag.vue";
import ShinyMark from "@/components/pokemon/ShinyMark.vue";
import Sprite from "@/components/pokemon/Sprite.vue";
import { formatDay, formatInt, formatTokens } from "@/lib/format";
import { titleCase } from "@/lib/pokemon";
import { useSettingsStore } from "@/stores/settings";

/** What is being raised, and a short summary of the collection. */
const props = defineProps<{ view: View }>();
const emit = defineEmits<{ open: [tab: "log"] }>();

const settings = useSettingsStore();
const active = computed(() => props.view.active);
const egg = computed(() => props.view.egg);
const rarity = computed(() => active.value?.rarity ?? (egg.value?.tier || "common"));
const national = computed(() => props.view.regions.find((region) => region.id === "national"));
const recent = computed(() => props.view.log.filter((entry) => !entry.raising).slice(0, 5));
</script>

<template>
  <div class="home">
    <Card>
      <div class="stage" :class="`rarity-${rarity}`">
        <template v-if="active">
          <!-- Keyed by species, so a new form enters with its own small arrival. -->
          <Sprite
            :id="active.speciesId"
            :key="active.speciesId"
            class="arrive"
            :form="active.form"
            :shiny="active.shiny"
            :size="192"
            :alt="active.name"
            animated
          />
          <h2 class="name">
            {{ active.name }}
            <ShinyMark v-if="active.shiny" />
          </h2>
          <div class="row-wrap">
            <RarityTag :rarity="active.rarity" />
            <span class="num">Lv.{{ active.level }}</span>
            <span v-if="active.nature" class="muted">{{ titleCase(active.nature) }}</span>
          </div>
          <GrowthBar
            :used="active.used"
            :threshold="active.threshold"
            :label="$t('pokemon.home.growth')"
            :goal="active.final ? 'pokemon.home.toGraduate' : 'pokemon.home.toEvolve'"
          />
          <div v-if="active.boost" class="muted boost">{{ $t('pokemon.home.boost') }}</div>
          <ol v-if="active.line.length > 1" class="line" :aria-label="$t('pokemon.home.line')">
            <li v-for="(step, i) in active.line" :key="i" :class="step.state" :aria-current="step.state === 'current' || undefined">
              <template v-if="step.speciesId">
                <Sprite :id="step.speciesId" :form="step.form" :shiny="active.shiny && step.state !== 'future'" :size="56" />
                <span>{{ step.name }}</span>
              </template>
              <template v-else>
                <span class="mystery" aria-hidden="true">?</span>
                <span>{{ $t('pokemon.home.mystery') }}</span>
              </template>
            </li>
          </ol>
        </template>
        <template v-else-if="egg">
          <Sprite :id="null" class="arrive" :size="192" :alt="$t('pokemon.egg.name')" />
          <h2 class="name">{{ $t('pokemon.egg.name') }}</h2>
          <div v-if="egg.tier" class="row-wrap">
            <span class="tag tag-rarity">
              {{ $t('pokemon.egg.guaranteed', { rarity: $t(`pokemon.rarity.${egg.tier}`) }) }}
            </span>
          </div>
          <GrowthBar
            :used="egg.used"
            :threshold="egg.threshold"
            :label="$t('pokemon.home.incubation')"
            goal="pokemon.home.toHatch"
          />
          <div class="muted boost">{{ $t('pokemon.egg.hint') }}</div>
        </template>
      </div>
    </Card>

    <Card :title="$t('pokemon.home.collection')">
      <dl class="kv">
        <dt>{{ $t('pokemon.wallet') }}</dt>
        <dd class="num">{{ formatTokens(props.view.availableTokens) }}</dd>
        <dt>{{ $t('pokemon.lifetime') }}</dt>
        <dd class="num">{{ formatTokens(props.view.lifetimeTokens) }}</dd>
        <dt>{{ $t('pokemon.tabs.dex') }}</dt>
        <dd class="num">{{ formatInt(national?.owned) }} / {{ formatInt(national?.total) }}</dd>
        <dt>{{ $t('pokemon.shinyOdds') }}</dt>
        <dd class="num">1 / {{ props.view.shinyOdds }}</dd>
      </dl>

      <div class="row recent-head">
        <div class="card-title">{{ $t('pokemon.home.recent') }}</div>
        <div class="spacer" />
        <button v-if="recent.length" class="btn" @click="emit('open', 'log')">{{ $t('pokemon.tabs.log') }}</button>
      </div>
      <div v-if="!recent.length" class="empty">{{ $t('pokemon.log.empty') }}</div>
      <ul v-else class="recent">
        <li v-for="entry in recent" :key="entry.id">
          <Sprite :id="entry.speciesId" :form="entry.form" :shiny="entry.shiny" :size="44" />
          <span class="recent-name">{{ entry.name }} <ShinyMark v-if="entry.shiny" /></span>
          <span class="faint num">{{ entry.caughtAt ? formatDay(entry.caughtAt, settings.timezone) : '—' }}</span>
        </li>
      </ul>
    </Card>
  </div>
</template>

<style scoped>
.home {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: var(--gap);
  align-items: start;
}

.stage {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  margin: calc(var(--gap) * -1);
  padding: 28px clamp(16px, 8%, 72px) 24px;
  border-radius: var(--radius);
  background: radial-gradient(
    ellipse 70% 75% at 50% 24%,
    color-mix(in srgb, var(--rarity) 14%, transparent),
    transparent
  );
}

.name {
  font-size: 22px;
}

.boost {
  align-self: flex-start;
  font-size: 13px;
}

.line {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px 28px;
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}

.line li {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--text-muted);
}

.line li + li::before {
  content: "";
  position: absolute;
  top: 24px;
  left: -18px;
  width: 7px;
  height: 7px;
  border: solid var(--text-faint);
  border-width: 1.5px 1.5px 0 0;
  transform: rotate(45deg);
}

.line .current {
  color: var(--text);
  font-weight: 600;
}

.line .future .sprite {
  opacity: 0.45;
}

.mystery {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 56px;
  height: 56px;
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius-sm);
  font-size: 20px;
}

.recent-head {
  margin: 20px 0 8px;
  min-height: 32px;
}

.recent {
  margin: 0;
  padding: 0;
  list-style: none;
}

.recent li {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 4px 0;
  font-size: 13px;
}

.recent-name {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}

.arrive {
  animation: arrive 0.3s cubic-bezier(0.16, 1, 0.3, 1);
}

@keyframes arrive {
  from {
    transform: scale(0.82);
    filter: brightness(1.9);
  }
}

@media (max-width: 1100px) {
  .home {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (prefers-reduced-motion: reduce) {
  .arrive {
    animation: none;
  }
}
</style>
