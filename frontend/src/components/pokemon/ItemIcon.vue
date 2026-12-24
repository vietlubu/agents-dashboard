<script setup lang="ts">
import { computed } from "vue";
import Sprite from "@/components/pokemon/Sprite.vue";

/** An item of the bag or the shop. Mints have no sprite in the games' older sets. */
const props = withDefaults(defineProps<{ id: string; size?: number }>(), { size: 48 });

const file = computed(() => ({ rareCandy: "rare-candy", shinyCharm: "shiny-charm" })[props.id]);
</script>

<template>
  <span class="icon" :style="{ width: `${props.size}px`, height: `${props.size}px` }" aria-hidden="true">
    <img v-if="file" :src="`/sprites/item/${file}.png`" alt="" draggable="false" />
    <svg v-else-if="props.id === 'mint'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
      <path d="M5 19C4 10 9 4 20 4c0 11-6 16-15 15Z" />
      <path d="M5 19 14 10M9.500 14.500V11M9.500 14.500H13" />
    </svg>
    <Sprite v-else :id="null" :size="props.size" />
  </span>
</template>

<style scoped>
.icon {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
}

img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  image-rendering: pixelated;
}

svg {
  width: 60%;
  height: 60%;
  color: var(--positive);
}
</style>
