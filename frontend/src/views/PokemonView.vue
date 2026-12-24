<script setup lang="ts">
import { computed, onMounted } from "vue";
import { useRoute, useRouter } from "vue-router";
import BagTab from "@/views/pokemon/BagTab.vue";
import DexTab from "@/views/pokemon/DexTab.vue";
import HomeTab from "@/views/pokemon/HomeTab.vue";
import LogTab from "@/views/pokemon/LogTab.vue";
import SettingsTab from "@/views/pokemon/SettingsTab.vue";
import ShopTab from "@/views/pokemon/ShopTab.vue";
import { usePokemonStore } from "@/stores/pokemon";

/** The companion page. The open tab lives in the query, so a reload or a link keeps it. */
const TABS = { home: HomeTab, dex: DexTab, log: LogTab, bag: BagTab, shop: ShopTab, settings: SettingsTab };
type Tab = keyof typeof TABS;

const pokemon = usePokemonStore();
const route = useRoute();
const router = useRouter();

const tab = computed<Tab>(() => {
  const wanted = String(route.query.tab ?? "");
  return Object.hasOwn(TABS, wanted) ? (wanted as Tab) : "home";
});

function open(next: Tab) {
  pokemon.error = "";
  void router.replace({ query: next === "home" ? {} : { tab: next } });
}

onMounted(pokemon.refresh);
</script>

<template>
  <div class="page">
    <nav class="seg tabs" :aria-label="$t('nav.pokemon')">
      <button
        v-for="(_, key) in TABS"
        :key="key"
        :class="{ active: tab === key }"
        :aria-current="tab === key ? 'page' : undefined"
        @click="open(key)"
      >
        {{ $t(`pokemon.tabs.${key}`) }}
      </button>
    </nav>

    <div aria-live="polite">
      <div v-if="pokemon.error" class="note error">{{ pokemon.error }}</div>
    </div>

    <component :is="TABS[tab]" v-if="pokemon.view" :view="pokemon.view" @open="open" />
    <div v-else-if="!pokemon.error" class="empty">{{ $t('common.loading') }}</div>
  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.tabs {
  align-self: flex-start;
  max-width: 100%;
  overflow-x: auto;
}

.tabs > button {
  padding: 7px 14px;
  font-size: 13px;
  white-space: nowrap;
}

.error {
  color: var(--negative);
}
</style>
