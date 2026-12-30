import { browser } from "$app/env";
import { listComets, type CometsResponse } from "$shared/api/notes";
import { onNotesChanged } from "$shared/services/note-events";

export type CometsStatus = "idle" | "loading" | "ready" | "error";

const state = $state({
  groups: null as CometsResponse | null,
  status: "idle" as CometsStatus,
});

let refreshPromise: Promise<void> | null = null;
let refreshQueued = false;
let subscriberCount = 0;
let unsubscribeNotesChanged: (() => void) | null = null;
let focusListener: (() => void) | null = null;

async function refresh(): Promise<void> {
  if (refreshPromise) {
    refreshQueued = true;
    return refreshPromise;
  }

  refreshPromise = (async () => {
    do {
      refreshQueued = false;
      state.status = "loading";
      try {
        state.groups = await listComets();
        state.status = "ready";
      } catch {
        state.status = "error";
      }
    } while (refreshQueued);
  })();

  try {
    await refreshPromise;
  } finally {
    refreshPromise = null;
  }
}

function start(): () => void {
  subscriberCount += 1;

  if (subscriberCount === 1) {
    state.groups = null;
    state.status = "idle";
    void refresh();
    unsubscribeNotesChanged = onNotesChanged(() => {
      void refresh();
    });
    if (browser) {
      focusListener = () => {
        void refresh();
      };
      window.addEventListener("focus", focusListener);
    }
  }

  let stopped = false;
  return () => {
    if (stopped) return;
    stopped = true;
    subscriberCount = Math.max(0, subscriberCount - 1);
    if (subscriberCount === 0) {
      unsubscribeNotesChanged?.();
      unsubscribeNotesChanged = null;
      if (browser && focusListener) {
        window.removeEventListener("focus", focusListener);
      }
      focusListener = null;
    }
  };
}

export const cometsStore = {
  get groups(): CometsResponse | null {
    return state.groups;
  },
  get status(): CometsStatus {
    return state.status;
  },
  refresh,
  start,
};
