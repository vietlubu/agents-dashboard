<script setup lang="ts">
import { computed } from "vue";
import { formatTokens } from "@/lib/format";

/** Tokens spent towards the next hatch, evolution or graduation. */
const props = defineProps<{ used: number; threshold: number; label: string; goal: string }>();

const percent = computed(() => Math.min(100, Math.floor((props.used / Math.max(1, props.threshold)) * 100)));
const remaining = computed(() => formatTokens(Math.max(0, props.threshold - props.used)));
</script>

<template>
  <div class="growth">
    <div
      class="bar"
      role="progressbar"
      aria-valuemin="0"
      aria-valuemax="100"
      :aria-valuenow="percent"
      :aria-label="props.label"
    >
      <span :style="{ transform: `scaleX(${percent / 100})` }" />
    </div>
    <div class="row-wrap legend-text">
      <span class="num">{{ formatTokens(props.used) }} / {{ formatTokens(props.threshold) }}</span>
      <div class="spacer" />
      <span class="muted">{{ $t(props.goal, { tokens: remaining }) }}</span>
    </div>
  </div>
</template>

<style scoped>
.growth {
  width: 100%;
}

.bar {
  height: 10px;
}

.bar > span {
  background: var(--rarity, var(--accent));
  transform-origin: left;
  transition: transform 0.5s cubic-bezier(0.16, 1, 0.3, 1);
}

.legend-text {
  margin-top: 6px;
  font-size: 13px;
}
</style>
