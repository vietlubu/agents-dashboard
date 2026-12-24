<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import * as api from "@/api/pokemon";
import Modal from "@/components/ui/Modal.vue";
import Select from "@/components/ui/Select.vue";
import RarityTag from "@/components/pokemon/RarityTag.vue";
import ShinyMark from "@/components/pokemon/ShinyMark.vue";
import Sprite from "@/components/pokemon/Sprite.vue";
import { formatDay } from "@/lib/format";
import { titleCase } from "@/lib/pokemon";
import { usePokemonStore } from "@/stores/pokemon";
import { useSettingsStore } from "@/stores/settings";

/** One owned species: its looks, base stats and every individual that ended as it. */
const props = withDefaults(defineProps<{ id: number; form?: string; shiny?: boolean }>(), {
  form: "",
  shiny: false,
});
const emit = defineEmits<{ close: [] }>();

const pokemon = usePokemonStore();
const settings = useSettingsStore();

const detail = ref<api.SpeciesDetail | null>(null);
const error = ref("");
const form = ref(props.form);
const shiny = ref(props.shiny);

async function load() {
  try {
    detail.value = await api.species(props.id);
    if (!form.value) form.value = detail.value.forms.find((f) => f.owned)?.form ?? "";
  } catch (err) {
    error.value = String(err);
  }
}
watch(() => pokemon.view, load, { immediate: true });

const formOptions = computed(() =>
  (detail.value?.forms ?? []).map((f) => ({ value: f.form, label: f.label, disabled: !f.owned }))
);
const maxStat = computed(() => Math.max(150, ...(detail.value?.stats ?? []).map((stat) => stat.base)));

function onKey(event: KeyboardEvent) {
  if (event.key === "Escape") emit("close");
}
onMounted(() => window.addEventListener("keydown", onKey));
onUnmounted(() => window.removeEventListener("keydown", onKey));
</script>

<template>
  <Modal
    :title="detail ? `#${String(props.id).padStart(3, '0')} ${detail.name}` : $t('common.loading')"
    role="dialog"
    aria-modal="true"
    @close="emit('close')"
  >
    <div v-if="error" class="note">{{ error }}</div>
    <template v-if="detail">
      <div class="top">
        <div class="look" :class="`rarity-${detail.rarity}`">
          <Sprite :id="props.id" :form="form" :shiny="shiny" :size="160" :alt="detail.name" animated />
          <div class="row-wrap look-controls">
            <div class="seg">
              <button :class="{ active: !shiny }" :aria-pressed="!shiny" @click="shiny = false">{{ $t('pokemon.species.normal') }}</button>
              <button :class="{ active: shiny }" :aria-pressed="shiny" @click="shiny = true">{{ $t('pokemon.shiny') }}</button>
            </div>
            <Select v-if="formOptions.length" v-model="form" :options="formOptions" :aria-label="$t('pokemon.species.form')" />
          </div>
        </div>
        <div class="facts">
          <div class="row-wrap">
            <RarityTag :rarity="detail.rarity" />
            <span v-for="type in detail.types" :key="type" class="tag">{{ titleCase(type) }}</span>
          </div>
          <h3 class="card-title">{{ $t('pokemon.species.baseStats') }}</h3>
          <div v-for="stat in detail.stats" :key="stat.name" class="stat-row">
            <span class="muted">{{ $t(`pokemon.stat.${stat.name}`) }}</span>
            <span class="num right">{{ stat.base }}</span>
            <div class="bar"><span :style="{ width: `${(stat.base / maxStat) * 100}%` }" /></div>
          </div>
        </div>
      </div>

      <h3 class="card-title individuals">{{ $t('pokemon.species.individuals') }}</h3>
      <div v-if="!detail.individuals.length" class="empty">{{ $t('pokemon.species.passedThrough') }}</div>
      <section v-for="{ entry, ...own } in detail.individuals" :key="entry.id" class="individual">
        <div class="row-wrap">
          <Sprite :id="entry.speciesId" :form="entry.form" :shiny="entry.shiny" :size="48" />
          <strong>{{ entry.name }}</strong>
          <ShinyMark v-if="entry.shiny" />
          <span class="num">Lv.{{ entry.level }}</span>
          <span class="muted">{{ $t(`pokemon.gender.${own.gender}`) }}</span>
          <span v-if="entry.nature" class="muted">{{ titleCase(entry.nature) }}</span>
          <div class="spacer" />
          <span class="faint num">{{ entry.raising ? $t('pokemon.log.raising') : entry.caughtAt ? formatDay(entry.caughtAt, settings.timezone) : '—' }}</span>
        </div>
        <dl class="kv traits">
          <dt>{{ $t('pokemon.species.ability') }}</dt>
          <dd>
            {{ titleCase(own.ability) }}
            <span v-if="own.abilityHidden" class="faint">({{ $t('pokemon.species.hidden') }})</span>
          </dd>
          <dt>{{ $t('pokemon.species.moves') }}</dt>
          <dd>{{ own.moves.map((move) => titleCase(move.name)).join(', ') || '—' }}</dd>
        </dl>
        <div class="values">
          <div v-for="stat in own.stats" :key="stat.name">
            <span class="muted">{{ $t(`pokemon.stat.${stat.name}`) }}</span>
            <span class="num">{{ stat.value }}</span>
            <span class="faint num">IV {{ stat.iv }}</span>
          </div>
        </div>
      </section>
    </template>
  </Modal>
</template>

<style scoped>
.top {
  display: grid;
  grid-template-columns: 260px minmax(0, 1fr);
  gap: 24px;
  align-items: start;
}

.look {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 16px;
  border-radius: var(--radius-sm);
  background: radial-gradient(
    ellipse 70% 70% at 50% 35%,
    color-mix(in srgb, var(--rarity) 14%, transparent),
    transparent
  );
}

.look-controls {
  justify-content: center;
}

.facts {
  display: grid;
  gap: 8px;
}

.facts h3 {
  margin-top: 8px;
}

.stat-row {
  display: grid;
  grid-template-columns: 120px 36px 1fr;
  align-items: center;
  gap: 10px;
  font-size: 13px;
}

.right {
  text-align: right;
}

.individuals {
  margin: 24px 0 4px;
}

.individual {
  padding: 12px 0;
  border-top: 1px solid var(--border);
}

.traits {
  margin: 8px 0;
}

.values {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 8px;
  font-size: 13px;
}

.values > div {
  display: flex;
  flex-direction: column;
}

@media (max-width: 760px) {
  .top {
    grid-template-columns: minmax(0, 1fr);
  }

  .values {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
</style>
