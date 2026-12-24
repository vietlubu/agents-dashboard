<script setup lang="ts">
import { computed, ref, watch } from "vue";
import * as api from "@/api/pokemon";
import type { LimitWindow, View } from "@/api/pokemon";
import Card from "@/components/ui/Card.vue";
import NumberInput from "@/components/ui/NumberInput.vue";
import Toggle from "@/components/ui/Toggle.vue";
import ConfirmButton from "@/components/pokemon/ConfirmButton.vue";
import ItemIcon from "@/components/pokemon/ItemIcon.vue";
import { formatDateTime, formatInt, formatTokens } from "@/lib/format";
import { titleCase } from "@/lib/pokemon";
import { usePokemonStore } from "@/stores/pokemon";
import { useSettingsStore } from "@/stores/settings";

/** Items to use, and the opt-in reward for maxing out a usage limit. */
const props = defineProps<{ view: View }>();
const emit = defineEmits<{ open: [tab: "shop"] }>();

const pokemon = usePokemonStore();
const settings = useSettingsStore();

const count = ref(1);
const plan = ref<api.CandyPlan | null>(null);
const reading = ref(false);

const candy = computed(() => props.view.bag.find((item) => item.id === "rareCandy"));
const maxCandy = computed(() => candy.value?.maxUse ?? 0);
const enabled = computed(() => props.view.settings.limitsEnabled);

// The preview follows both the number and the Pokémon it would be used on.
let request = 0;
watch(
  () => [count.value, maxCandy.value, props.view.active?.speciesId, props.view.active?.used],
  async () => {
    const id = ++request;
    if (maxCandy.value > 0 && count.value > maxCandy.value) count.value = maxCandy.value;
    let next: api.CandyPlan | null = null;
    if (maxCandy.value > 0 && count.value >= 1) {
      try {
        next = await api.previewCandy(count.value);
      } catch {
        next = null; // using it reports the reason
      }
    }
    if (id === request) plan.value = next;
  },
  { immediate: true }
);

async function readLimits() {
  reading.value = true;
  await pokemon.act(api.refreshLimits);
  reading.value = false;
}

async function setEnabled(limitsEnabled: boolean) {
  const saved = await pokemon.act(() => api.updateSettings({ ...props.view.settings, limitsEnabled }));
  if (saved && limitsEnabled) await readLimits();
}

function reward(w: LimitWindow): number {
  return w.weekly ? 5 : 1;
}

function bucket(w: LimitWindow): string {
  return w.bucket && w.bucket !== "codex" ? ` · ${w.bucket}` : "";
}
</script>

<template>
  <div class="grid">
    <Card v-if="!props.view.bag.length">
      <div class="empty">
        <div>{{ $t('pokemon.bag.empty') }}</div>
        <button class="btn" style="margin-top: 12px" @click="emit('open', 'shop')">{{ $t('pokemon.bag.toShop') }}</button>
      </div>
    </Card>

    <Card v-for="item in props.view.bag" :key="item.id">
      <div class="item">
        <ItemIcon :id="item.id" />
        <div class="item-text">
          <div class="card-title">
            {{ $t(`pokemon.item.${item.id}`) }} <span class="num muted">×{{ formatInt(item.count) }}</span>
          </div>
          <div class="card-sub">{{ $t(`pokemon.itemHint.${item.id}`) }}</div>
          <div v-if="item.id === 'rareCandy' && plan && plan.count" class="plan" aria-live="polite">
            <span class="num">+{{ formatTokens(plan.xp) }}</span>
            <span v-if="plan.graduates">{{ $t('pokemon.bag.willGraduate') }}</span>
            <span v-else-if="plan.evolves">{{ $t('pokemon.bag.willEvolve', { tokens: formatTokens(plan.carryover) }) }}</span>
            <span v-else>{{ $t('pokemon.bag.willGrow') }}</span>
            <span v-if="plan.discarded" class="warn">{{ $t('pokemon.bag.discards', { tokens: formatTokens(plan.discarded) }) }}</span>
          </div>
          <div v-if="item.id !== 'shinyCharm' && !props.view.active" class="muted plan">{{ $t('pokemon.bag.needsPokemon') }}</div>
        </div>
        <div class="item-actions">
          <span v-if="item.id === 'shinyCharm'" class="tag tag-ok">{{ $t('pokemon.bag.alwaysOn') }}</span>
          <template v-else>
            <div v-if="item.id === 'rareCandy' && maxCandy > 1" class="field count">
              <label for="candy-count">{{ $t('pokemon.count') }}</label>
              <NumberInput id="candy-count" v-model="count" :min="1" :max="maxCandy" />
            </div>
            <ConfirmButton
              v-if="item.id === 'rareCandy'"
              :label="$t('pokemon.bag.use')"
              :question="$t('pokemon.bag.confirmCandy', { count })"
              :confirm="$t('pokemon.bag.use')"
              :disabled="maxCandy < 1 || !(count >= 1 && count <= maxCandy)"
              :action="() => pokemon.act(() => api.useCandy(count))"
              primary
            />
            <ConfirmButton
              v-else
              :label="$t('pokemon.bag.use')"
              :question="$t('pokemon.bag.confirmMint')"
              :confirm="$t('pokemon.bag.use')"
              :disabled="item.maxUse < 1"
              :action="() => pokemon.act(api.useMint)"
              primary
            />
          </template>
        </div>
      </div>
    </Card>

    <Card :title="$t('pokemon.limits.title')">
      <template v-if="enabled" #actions>
        <button class="btn" :disabled="reading" @click="readLimits">
          {{ reading ? $t('pokemon.limits.reading') : $t('common.refresh') }}
        </button>
      </template>
      <p class="muted intro">{{ $t('pokemon.limits.hint') }}</p>
      <Toggle :model-value="enabled" :label="$t('pokemon.limits.enable')" @update:model-value="setEnabled" />
      <p class="faint intro access">{{ $t('pokemon.limits.access') }}</p>

      <div v-if="enabled" class="providers">
        <section v-for="provider in props.view.limits" :key="provider.id">
          <div class="row-wrap">
            <h3 class="card-title">{{ titleCase(provider.id) }}</h3>
            <span v-if="provider.error" class="tag tag-warn">{{ $t(`pokemon.limits.error.${provider.error}`) }}</span>
            <span v-if="provider.checkedAt" class="faint num checked">
              {{ $t('pokemon.limits.checked', { time: formatDateTime(provider.checkedAt, settings.timezone) }) }}
            </span>
          </div>
          <div v-if="!provider.windows.length && !provider.error" class="faint none">
            {{ reading ? $t('pokemon.limits.reading') : $t('pokemon.limits.none') }}
          </div>
          <div v-for="w in provider.windows" :key="w.key" class="window">
            <span>{{ $t(w.weekly ? 'pokemon.limits.weekly' : 'pokemon.limits.session') }}{{ bucket(w) }}</span>
            <div
              class="bar"
              role="progressbar"
              aria-valuemin="0"
              aria-valuemax="100"
              :aria-valuenow="Math.min(100, Math.round(w.percent))"
              :aria-label="$t(w.weekly ? 'pokemon.limits.weekly' : 'pokemon.limits.session')"
            >
              <span :style="{ width: `${Math.min(100, w.percent)}%` }" />
            </div>
            <span class="num right">{{ Math.round(w.percent) }}%</span>
            <span class="muted num">
              {{ w.resetsAt ? $t('pokemon.limits.resets', { time: formatDateTime(w.resetsAt, settings.timezone) }) : '—' }}
            </span>
            <span class="muted nowrap">+{{ reward(w) }} Rare Candy</span>
          </div>
        </section>
      </div>
    </Card>
  </div>
</template>

<style scoped>
.item {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px 16px;
}

.item-text {
  flex: 1 1 280px;
  min-width: 0;
}

.plan {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 8px;
  margin-top: 6px;
  font-size: 13px;
}

.warn {
  color: var(--warn);
}

.item-actions {
  display: flex;
  align-items: flex-end;
  gap: 8px;
}

.count {
  width: 96px;
}

.intro {
  max-width: 75ch;
  margin: 0 0 12px;
  font-size: 13px;
}

.access {
  margin: 6px 0 0 24px;
}

.providers {
  display: grid;
  gap: 18px;
  margin-top: 18px;
}

.checked,
.none {
  font-size: 12px;
}

.window {
  display: grid;
  grid-template-columns: minmax(110px, 190px) minmax(60px, 1fr) 44px 226px 100px;
  align-items: center;
  gap: 12px;
  margin-top: 8px;
  font-size: 13px;
}

.right {
  text-align: right;
}
</style>
