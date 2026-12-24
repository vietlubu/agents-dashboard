import { defineStore } from "pinia";
import { ref } from "vue";
import { Events } from "@wailsio/runtime";
import * as api from "@/api/pokemon";
import { EVENTS } from "@/api/sync";

const MAX_TOASTS = 3;

/**
 * The Pokémon companion, pushed by the backend.
 *
 * `pokemon:changed` only says "read again", so it is ignored until the page has been opened
 * once. `pokemon:moment` carries something worth announcing on any page.
 */
export const usePokemonStore = defineStore("pokemon", () => {
  const view = ref<api.View | null>(null);
  const error = ref("");
  const toasts = ref<{ id: number; moment: api.Moment }[]>([]);

  let unsubscribe: (() => void)[] = [];
  let requestId = 0;
  let toastId = 0;

  async function refresh() {
    const id = ++requestId;
    try {
      const next = await api.view();
      if (id === requestId) view.value = next;
    } catch (err) {
      if (id === requestId) error.value = message(err);
    }
  }

  /** Runs one action and reads the result back. Resolves to whether it succeeded. */
  async function act(action: () => Promise<void>): Promise<boolean> {
    error.value = "";
    try {
      await action();
    } catch (err) {
      error.value = message(err);
      return false;
    }
    await refresh();
    return true;
  }

  function dismiss(id: number) {
    toasts.value = toasts.value.filter((toast) => toast.id !== id);
  }

  function start() {
    if (unsubscribe.length) return;
    unsubscribe = [
      Events.On(EVENTS.pokemonChanged, () => {
        if (view.value) void refresh();
      }),
      Events.On(EVENTS.pokemonMoment, (event: { data: api.Moment }) => {
        if (!event.data) return;
        toasts.value = [...toasts.value, { id: ++toastId, moment: event.data }].slice(-MAX_TOASTS);
      }),
    ];
  }

  function stop() {
    unsubscribe.forEach((off) => off());
    unsubscribe = [];
  }

  return { view, error, toasts, start, stop, refresh, act, dismiss };
});

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
