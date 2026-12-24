<script setup lang="ts">
import { ref } from "vue";

/**
 * A button that asks in place before it acts. `second` asks once more, in red, for actions that
 * lose something rare.
 */
const props = withDefaults(
  defineProps<{
    label: string;
    question: string;
    confirm: string;
    second?: string;
    danger?: boolean;
    primary?: boolean;
    disabled?: boolean;
    action: () => Promise<unknown>;
  }>(),
  { second: "", danger: false, primary: false, disabled: false }
);

const step = ref(0);
const busy = ref(false);

async function next() {
  if (step.value === 1 && props.second) {
    step.value = 2;
    return;
  }
  busy.value = true;
  try {
    await props.action();
  } finally {
    busy.value = false;
    step.value = 0;
  }
}
</script>

<template>
  <button
    v-if="step === 0"
    class="btn"
    :class="{ 'btn-danger': props.danger, 'btn-primary': props.primary }"
    :disabled="props.disabled"
    @click="step = 1"
  >
    {{ props.label }}
  </button>
  <div v-else class="ask" role="group" :aria-label="props.label">
    <span>{{ step === 2 ? props.second : props.question }}</span>
    <div class="row">
      <button
        class="btn"
        :class="props.danger || step === 2 ? 'btn-danger' : 'btn-primary'"
        :disabled="busy || props.disabled"
        @click="next"
      >
        {{ props.confirm }}
      </button>
      <button class="btn" :disabled="busy" @click="step = 0">{{ $t('common.cancel') }}</button>
    </div>
  </div>
</template>

<style scoped>
.ask {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  font-size: 13px;
}
</style>
