<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import * as api from "@/api/pokemon";
import type { View } from "@/api/pokemon";
import Card from "@/components/ui/Card.vue";
import NumberInput from "@/components/ui/NumberInput.vue";
import Toggle from "@/components/ui/Toggle.vue";
import ConfirmButton from "@/components/pokemon/ConfirmButton.vue";
import { formatDateTime, formatInt, formatTokens } from "@/lib/format";
import { usePokemonStore } from "@/stores/pokemon";
import { useSettingsStore } from "@/stores/settings";

/** Difficulty, the sprite icon, and moving progress in from PokeTokenBar or a backup. */
const props = defineProps<{ view: View }>();
const pokemon = usePokemonStore();
const settings = useSettingsStore();

const growth = ref(100);
const shop = ref(100);
const saved = ref(false);
watch(
  () => [props.view.settings.growthPercent, props.view.settings.shopPercent],
  ([g, s]) => {
    growth.value = g;
    shop.value = s;
  },
  { immediate: true }
);

const valid = (percent: number) => percent >= 10 && percent <= 200;
const changed = computed(
  () => growth.value !== props.view.settings.growthPercent || shop.value !== props.view.settings.shopPercent
);
watch([growth, shop], () => (saved.value = false));

async function save() {
  saved.value = await pokemon.act(() =>
    api.updateSettings({
      ...props.view.settings,
      growthPercent: Math.round(growth.value),
      shopPercent: Math.round(shop.value),
    })
  );
}

const backups = ref<api.Backup[]>([]);
async function loadBackups() {
  try {
    backups.value = await api.backups();
  } catch (err) {
    pokemon.error = String(err);
  }
}
onMounted(loadBackups);

// Empty content stands for the save PokeTokenBar keeps on this machine.
const candidate = ref<{ content: string; preview: api.ImportPreview } | null>(null);
const imported = ref(false);

async function inspect(content: string) {
  candidate.value = null;
  imported.value = false;
  await pokemon.act(async () => {
    candidate.value = { content, preview: await api.inspectImport(content) };
  });
}

async function pick(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = ""; // picking the same file again must fire once more
  if (!file) return;
  // An empty file must not be taken for "the local save".
  await inspect((await file.text()) || " ");
}

async function replace() {
  const content = candidate.value?.content;
  if (content === undefined) return;
  if (await pokemon.act(() => api.importSave(content))) {
    candidate.value = null;
    imported.value = true;
    await loadBackups();
  }
}

async function restore(name: string) {
  if (await pokemon.act(() => api.restore(name))) await loadBackups();
}

const graduated = computed(() => props.view.log.filter((entry) => !entry.raising).length);
const candy = computed(() => props.view.bag.find((item) => item.id === "rareCandy")?.count ?? 0);
</script>

<template>
  <div class="grid">
    <Card :title="$t('pokemon.settings.difficulty')" :subtitle="$t('pokemon.settings.difficultyHint')">
      <div class="percents">
        <div class="field">
          <label for="pokemon-growth">{{ $t('pokemon.settings.growth') }}</label>
          <NumberInput id="pokemon-growth" v-model="growth" :min="10" :max="200" :step="10" />
        </div>
        <div class="field">
          <label for="pokemon-shop">{{ $t('pokemon.settings.shop') }}</label>
          <NumberInput id="pokemon-shop" v-model="shop" :min="10" :max="200" :step="10" />
        </div>
        <button class="btn btn-primary" :disabled="!changed || !valid(growth) || !valid(shop)" @click="save">
          {{ $t('common.save') }}
        </button>
        <span class="muted saved" aria-live="polite">{{ saved ? $t('settings.saved') : '' }}</span>
      </div>
      <Toggle
        :model-value="props.view.settings.spriteIcon"
        :label="$t('pokemon.settings.spriteIcon')"
        :hint="$t('pokemon.settings.spriteIconHint')"
        @update:model-value="(spriteIcon) => pokemon.act(() => api.updateSettings({ ...props.view.settings, spriteIcon }))"
      />
    </Card>

    <Card :title="$t('pokemon.import.title')" :subtitle="$t('pokemon.import.hint')">
      <div class="row-wrap">
        <button v-if="props.view.localSavePath" class="btn" :title="props.view.localSavePath" @click="inspect('')">
          {{ $t('pokemon.import.useLocal') }}
        </button>
        <label class="btn file">
          {{ $t('pokemon.import.pickFile') }}
          <input type="file" accept=".json,application/json" @change="pick" />
        </label>
        <span class="muted" aria-live="polite">{{ imported ? $t('pokemon.import.done') : '' }}</span>
      </div>

      <div v-if="candidate" class="compare">
        <table class="data">
          <thead>
            <tr>
              <th />
              <th class="right">{{ $t('pokemon.import.current') }}</th>
              <th class="right">{{ $t('pokemon.import.incoming') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>{{ $t('pokemon.import.individuals') }}</td>
              <td class="right num">{{ formatInt(graduated) }}</td>
              <td class="right num">{{ formatInt(candidate.preview.dexCount) }}</td>
            </tr>
            <tr>
              <td>{{ $t('pokemon.lifetime') }}</td>
              <td class="right num">{{ formatTokens(props.view.lifetimeTokens) }}</td>
              <td class="right num">{{ formatTokens(candidate.preview.lifetimeTokens) }}</td>
            </tr>
            <tr>
              <td>{{ $t('pokemon.item.rareCandy') }}</td>
              <td class="right num">{{ formatInt(candy) }}</td>
              <td class="right num">{{ formatInt(candidate.preview.candy) }}</td>
            </tr>
            <tr>
              <td>{{ $t('pokemon.log.raising') }}</td>
              <td class="right">{{ props.view.active?.name ?? $t('pokemon.egg.name') }}</td>
              <td class="right">{{ candidate.preview.active || $t('pokemon.egg.name') }}</td>
            </tr>
            <tr>
              <td>{{ $t('pokemon.import.skipped') }}</td>
              <td class="right">—</td>
              <td class="right num">{{ formatInt(candidate.preview.skipped) }}</td>
            </tr>
          </tbody>
        </table>
        <div class="row-wrap">
          <ConfirmButton
            :label="$t('pokemon.import.replace')"
            :question="$t('pokemon.import.confirm')"
            :confirm="$t('pokemon.import.replace')"
            :action="replace"
            danger
          />
          <button class="btn" @click="candidate = null">{{ $t('common.cancel') }}</button>
        </div>
      </div>
    </Card>

    <Card :title="$t('pokemon.backup.title')" :subtitle="$t('pokemon.backup.hint')">
      <div v-if="!backups.length" class="empty">{{ $t('pokemon.backup.empty') }}</div>
      <table v-else class="data">
        <thead>
          <tr>
            <th>{{ $t('pokemon.log.date') }}</th>
            <th class="right">{{ $t('pokemon.import.individuals') }}</th>
            <th class="right">{{ $t('pokemon.lifetime') }}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          <tr v-for="backup in backups" :key="backup.name">
            <td class="num">{{ formatDateTime(backup.savedAt, settings.timezone) }}</td>
            <td class="right num">{{ formatInt(backup.dexCount) }}</td>
            <td class="right num">{{ formatTokens(backup.lifetimeTokens) }}</td>
            <td class="restore">
              <ConfirmButton
                :label="$t('pokemon.backup.restore')"
                :question="$t('pokemon.backup.confirm')"
                :confirm="$t('pokemon.backup.restore')"
                :action="() => restore(backup.name)"
                danger
              />
            </td>
          </tr>
        </tbody>
      </table>
    </Card>
  </div>
</template>

<style scoped>
.percents {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 12px;
  margin-bottom: 16px;
}

.percents .field {
  width: 200px;
}

.saved {
  line-height: 32px;
  font-size: 13px;
}

/* The native input stays focusable; its label is the visible button. */
.file {
  position: relative;
  overflow: hidden;
}

.file:focus-within {
  outline: 2px solid var(--accent);
}

.file input {
  position: absolute;
  inset: 0;
  opacity: 0;
  font-size: 0;
  cursor: pointer;
}

.compare {
  display: grid;
  gap: 14px;
  max-width: 560px;
  margin-top: 16px;
}

.restore {
  width: 1%;
  white-space: normal;
}

.restore :deep(.ask) {
  width: 260px;
}
</style>
