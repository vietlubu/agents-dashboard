<script setup lang="ts">
import { computed, ref, watch } from "vue";

/** One Pokémon, or the egg when `id` is null, in a frame that keeps its size while loading. */
const props = withDefaults(
  defineProps<{
    id: number | null;
    form?: string;
    shiny?: boolean;
    animated?: boolean;
    size?: number;
    alt?: string;
  }>(),
  { form: "", shiny: false, animated: false, size: 72, alt: "" }
);

const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

// The animated image falls back to the still one, and that one to an empty frame.
const failures = ref(0);
watch(() => [props.id, props.form, props.shiny, props.animated], () => (failures.value = 0));

const animate = computed(() => props.animated && !still && props.id !== null && failures.value === 0);
const hidden = computed(() => failures.value > (props.animated && !still && props.id !== null ? 1 : 0));

const src = computed(() => {
  if (props.id === null) return "/sprites/egg.png";
  const query = new URLSearchParams();
  if (props.form) query.set("form", props.form);
  if (props.shiny) query.set("shiny", "1");
  const suffix = query.size ? `?${query}` : "";
  return `/sprites/pokemon/${props.id}.${animate.value ? "gif" : "png"}${suffix}`;
});
</script>

<template>
  <span class="sprite" :style="{ width: `${props.size}px`, height: `${props.size}px` }">
    <img
      v-if="!hidden"
      :key="src"
      :class="{ egg: props.id === null }"
      :src="src"
      :alt="props.alt"
      loading="lazy"
      draggable="false"
      @error="failures++"
    />
  </span>
</template>

<style scoped>
.sprite {
  display: inline-flex;
  flex: 0 0 auto;
}

img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  image-rendering: pixelated;
}

/* The egg fills only a third of its image. */
.egg {
  transform: scale(2);
}
</style>
