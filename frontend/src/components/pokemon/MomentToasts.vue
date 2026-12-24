<script setup lang="ts">
import { useRouter } from "vue-router";
import ItemIcon from "@/components/pokemon/ItemIcon.vue";
import Sprite from "@/components/pokemon/Sprite.vue";
import { momentText } from "@/lib/pokemon";
import { usePokemonStore } from "@/stores/pokemon";

/**
 * Announces hatches, evolutions and rewards on any page.
 *
 * A toast lives as long as its animation, so hovering or focusing it stops the clock and a
 * hidden window keeps it for later.
 */
const pokemon = usePokemonStore();
const router = useRouter();

function open(id: number) {
  pokemon.dismiss(id);
  void router.push("/pokemon");
}
</script>

<template>
  <div class="toasts" aria-live="polite">
    <div v-for="toast in pokemon.toasts" :key="toast.id" class="card toast" @animationend.self="pokemon.dismiss(toast.id)">
      <button class="toast-body" @click="open(toast.id)">
        <Sprite
          v-if="toast.moment.speciesId"
          :id="toast.moment.speciesId"
          :form="toast.moment.form"
          :shiny="toast.moment.shiny"
          :size="48"
          animated
        />
        <ItemIcon v-else-if="toast.moment.kind === 'candy'" id="rareCandy" :size="48" />
        <span>{{ momentText($t, toast.moment) }}</span>
      </button>
      <button class="btn toast-close" :aria-label="$t('common.close')" @click="pokemon.dismiss(toast.id)">
        <svg width="10" height="10" viewBox="0 0 10 10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true">
          <path d="M1 1 9 9M9 1 1 9" />
        </svg>
      </button>
    </div>
  </div>
</template>

<style scoped>
.toasts {
  position: fixed;
  right: 20px;
  bottom: 20px;
  z-index: 50;
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: min(340px, calc(100vw - 40px));
}

.toast {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-color: var(--border-strong);
  animation: toast-life 6s linear forwards;
}

.toast:hover,
.toast:focus-within {
  animation-play-state: paused;
}

.toast-body {
  flex: 1;
  min-width: 0;
  min-height: 48px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0;
  background: none;
  border: 0;
  text-align: left;
  font-size: 13px;
  cursor: pointer;
}

.toast-close {
  padding: 0;
  width: 26px;
  height: 26px;
}

@keyframes toast-life {
  0% {
    opacity: 0;
    transform: translateY(10px);
    animation-timing-function: cubic-bezier(0.16, 1, 0.3, 1);
  }
  5%,
  96% {
    opacity: 1;
    transform: none;
  }
  100% {
    opacity: 0;
  }
}

@media (prefers-reduced-motion: reduce) {
  @keyframes toast-life {
    0%,
    99% {
      opacity: 1;
    }
    100% {
      opacity: 0;
    }
  }
}
</style>
