<script setup lang="ts">
const props = defineProps<{ rarity: string }>();
</script>

<template>
  <span class="tag tag-rarity" :class="`rarity-${props.rarity}`">{{ $t(`pokemon.rarity.${props.rarity}`) }}</span>
</template>
