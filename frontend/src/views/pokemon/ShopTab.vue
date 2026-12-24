<script setup lang="ts">
import { reactive } from "vue";
import * as api from "@/api/pokemon";
import type { ShopItem, View } from "@/api/pokemon";
import Card from "@/components/ui/Card.vue";
import NumberInput from "@/components/ui/NumberInput.vue";
import ConfirmButton from "@/components/pokemon/ConfirmButton.vue";
import ItemIcon from "@/components/pokemon/ItemIcon.vue";
import RarityTag from "@/components/pokemon/RarityTag.vue";
import { formatInt, formatTokens } from "@/lib/format";
import { usePokemonStore } from "@/stores/pokemon";

/** Spends the wallet. Buying never touches growth, except an egg, which starts it over. */
const props = defineProps<{ view: View }>();
const emit = defineEmits<{ open: [tab: "home"] }>();

const pokemon = usePokemonStore();
const counts = reactive<Record<string, number>>({});

const countOf = (item: ShopItem) => counts[item.id] ?? 1;
const stackable = (item: ShopItem) => !item.egg && !item.passive;

function blocked(item: ShopItem): string {
  if (item.maxBuy > 0) return "";
  if (item.passive && item.owned) return "pokemon.shop.owned";
  if (item.egg && props.view.egg) return "pokemon.shop.eggWaiting";
  return "pokemon.shop.tooExpensive";
}

async function buy(item: ShopItem) {
  const bought = await pokemon.act(() => api.buy(item.id, countOf(item)));
  delete counts[item.id];
  if (bought && item.egg) emit("open", "home");
}
</script>

<template>
  <div class="grid">
    <Card>
      <div class="row-wrap balance">
        <span class="muted">{{ $t('pokemon.wallet') }}</span>
        <strong class="num">{{ formatTokens(props.view.availableTokens) }}</strong>
        <span class="faint">{{ $t('pokemon.shop.hint') }}</span>
      </div>
    </Card>

    <div class="shelf">
      <Card v-for="item in props.view.shop" :key="item.id">
        <div class="product">
          <div class="row">
            <ItemIcon :id="item.id" :size="56" />
            <div>
              <div class="card-title">{{ $t(`pokemon.item.${item.id}`) }}</div>
              <div class="num">{{ formatTokens(item.price) }}</div>
            </div>
            <div class="spacer" />
            <RarityTag v-if="item.rarity" :rarity="item.rarity" />
            <span v-else-if="item.owned" class="tag">{{ $t('pokemon.shop.have', { count: formatInt(item.owned) }) }}</span>
          </div>
          <p class="muted text">{{ $t(`pokemon.itemHint.${item.id}`) }}</p>
          <p v-if="item.egg && props.view.active" class="muted text">
            {{ $t('pokemon.shop.releases', { name: props.view.active.name }) }}
          </p>
          <div class="spacer" />
          <div v-if="blocked(item)" class="faint text">{{ $t(blocked(item)) }}</div>
          <div v-else class="buy">
            <div v-if="stackable(item)" class="quantity">
              <div class="field count">
                <label :for="`count-${item.id}`">{{ $t('pokemon.count') }}</label>
                <NumberInput
                  :id="`count-${item.id}`"
                  :model-value="countOf(item)"
                  :min="1"
                  :max="item.maxBuy"
                  @update:model-value="counts[item.id] = $event"
                />
              </div>
              <span class="num muted">= {{ formatTokens(item.price * countOf(item)) }}</span>
            </div>
            <ConfirmButton
              :label="$t('pokemon.shop.buy')"
              :question="
                item.egg && props.view.active
                  ? $t('pokemon.shop.confirmEgg', { name: props.view.active.name, tokens: formatTokens(item.price) })
                  : $t('pokemon.shop.confirm', { tokens: formatTokens(item.price * countOf(item)) })
              "
              :second="
                item.egg && props.view.active?.precious
                  ? $t('pokemon.shop.confirmPrecious', { name: props.view.active.name })
                  : ''
              "
              :confirm="$t(item.egg ? 'pokemon.shop.releaseAndBuy' : 'pokemon.shop.buy')"
              :disabled="!(countOf(item) >= 1 && countOf(item) <= item.maxBuy)"
              :action="() => buy(item)"
              primary
            />
          </div>
        </div>
      </Card>
    </div>
  </div>
</template>

<style scoped>
.balance strong {
  font-size: 18px;
}

.shelf {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: var(--gap);
}

.product {
  display: flex;
  flex-direction: column;
  gap: 10px;
  height: 100%;
}

.text {
  margin: 0;
  font-size: 13px;
}

.buy {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 10px;
}

.quantity {
  display: flex;
  align-items: flex-end;
  gap: 10px;
  line-height: 32px;
}

.count {
  width: 110px;
  line-height: normal;
}
</style>
