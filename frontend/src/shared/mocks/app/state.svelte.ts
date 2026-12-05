/**
 * Reactive mock of `$app/state` for Vitest unit tests.
 *
 * Built on real runes state so mutations in tests (`Object.assign(page, ...)`)
 * propagate to components the same way the real framework module does.
 * `$app/state` does not exist outside SvelteKit runtime, so vitest.config.ts
 * aliases the module here and spec files re-mock it per file when they need
 * custom initial values.
 */

export function createStateMock(init?: {
  url?: URL;
  status?: number;
  error?: unknown;
  params?: Record<string, string>;
  routeId?: string | null;
}) {
  const page = $state({
    url: init?.url ?? new URL("http://localhost"),
    params: (init?.params ?? {}) as Record<string, string>,
    route: { id: (init?.routeId ?? null) as string | null },
    status: init?.status ?? 200,
    error: (init?.error ?? null) as unknown,
    data: {} as Record<string, unknown>,
    state: {} as Record<string, unknown>,
    shallow: null as unknown,
    form: undefined as unknown,
  });

  const navigating = $state({
    to: null as unknown,
    from: null as unknown,
    type: null as unknown,
  });

  const updated = { current: false };

  return { page, navigating, updated };
}

const shared = createStateMock();

export const page = shared.page;
export const navigating = shared.navigating;
export const updated = shared.updated;
