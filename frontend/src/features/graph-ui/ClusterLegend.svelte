<script lang="ts">
  /* eslint-disable prefer-const -- Svelte 5 $props() with $bindable requires let */
  import { onMount } from "svelte";
  import { graphStore } from "$shared/stores/graph.svelte";
  import { renameCluster } from "$shared/api/graph";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import {
    announceExclusiveOverlay,
    EXCLUSIVE_OVERLAY_EVENT,
    shouldCloseExclusiveOverlay,
  } from "$shared/utils/exclusive-overlay";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  /**
   * P11-4: legend of the clustering layer — cluster names in their graph
   * colors, the "only this cluster" filter, the clouds/names layer toggle
   * and the manual rename entry point. The legend never mutates graph data:
   * the filter is a view concern in graphStore, and the rename goes through
   * the cluster API, with the server error shown explicitly.
   */
  let {
    clusters = [],
    collapsed = $bindable(false),
    collapsible = true,
    readonly = false,
    onRenamed,
  }: {
    clusters?: Array<{
      id: string;
      parent_id?: string;
      name?: string;
      color?: string;
      size?: number;
    }>;
    collapsed?: boolean;
    collapsible?: boolean;
    /** Community/anonymous scenes have no writable scope — no rename. */
    readonly?: boolean;
    /** Called after a successful rename so the parent can refresh the graph. */
    onRenamed?: () => void;
  } = $props();
  /* eslint-enable prefer-const */

  let legendContainer: HTMLDivElement | null = $state(null);
  let renamingId = $state<string | null>(null);
  let renameDraft = $state("");
  let renameError = $state<string | null>(null);
  let renameBusy = $state(false);

  /** Expose the rendered container so the parent can measure footprint. */
  export function getContainer(): HTMLDivElement | null {
    return legendContainer;
  }

  const sorted = $derived(
    [...clusters].sort((a, b) => (b.size ?? 0) - (a.size ?? 0) || a.id.localeCompare(b.id))
  );

  function toggleCollapsed() {
    collapsed = !collapsed;
    if (!collapsed) announceExclusiveOverlay("cluster-legend");
  }

  function handleRowClick(id: string) {
    if (renamingId) return;
    graphStore.toggleClusterFilter(id);
  }

  function startRename(cluster: { id: string; name?: string }, event: Event) {
    event.stopPropagation();
    renamingId = cluster.id;
    renameDraft = cluster.name ?? "";
    renameError = null;
  }

  function cancelRename() {
    renamingId = null;
    renameError = null;
    renameBusy = false;
  }

  /** Server validation strings are API vocabulary, not user interface copy. */
  function localizedRenameError(error: unknown): string {
    const message = error instanceof Error ? error.message : "";
    if (message === "name too long") return t("clusterLegend.renameErrorTooLong");
    if (message === "name must not be empty") return t("clusterLegend.renameErrorEmpty");
    if (message === "cluster id not found in this scope") {
      return t("clusterLegend.renameErrorUnknownCluster");
    }
    return t("graph.renameError");
  }

  async function submitRename(id: string) {
    const name = renameDraft.trim();
    if (!name || renameBusy) return;
    renameBusy = true;
    renameError = null;
    try {
      await renameCluster(id, name);
      renamingId = null;
      onRenamed?.();
    } catch (error) {
      renameError = localizedRenameError(error);
    } finally {
      renameBusy = false;
    }
  }

  function handleRenameKeydown(event: KeyboardEvent, id: string) {
    if (event.key === "Enter") {
      event.preventDefault();
      submitRename(id);
    } else if (event.key === "Escape") {
      event.preventDefault();
      cancelRename();
    }
  }

  onMount(() => {
    const closeForOtherOverlay = (event: Event) => {
      if (collapsible && shouldCloseExclusiveOverlay("cluster-legend", event)) {
        collapsed = true;
      }
    };
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
    return () => window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
  });
</script>

{#if sorted.length > 0}
  <div class="cluster-legend" class:collapsed bind:this={legendContainer}>
    <button type="button" class="legend-header" disabled={!collapsible} onclick={toggleCollapsed}>
      <span class="legend-title">{t("clusterLegend.title")}</span>
      {#if collapsible}
        <span class="legend-toggle">{collapsed ? "▼" : "▲"}</span>
      {/if}
    </button>

    {#if !collapsed}
      <div class="legend-content">
        <div class="legend-actions">
          <button
            type="button"
            class="legend-action"
            data-testid="cluster-filter-clear"
            disabled={graphStore.clusterFilterId === null}
            onclick={() => graphStore.clearClusterFilter()}
          >
            {t("clusterLegend.showAll")}
          </button>
          <button
            type="button"
            class="legend-action layer-toggle"
            data-testid="cluster-layer-toggle"
            aria-pressed={graphStore.clusterLayerVisible}
            onclick={() => graphStore.toggleClusterLayer()}
          >
            {graphStore.clusterLayerVisible
              ? t("clusterLegend.layerOn")
              : t("clusterLegend.layerOff")}
          </button>
        </div>

        <div class="legend-rows">
          {#each sorted as cluster (cluster.id)}
            {@const active = graphStore.clusterFilterId === cluster.id}
            {#if renamingId === cluster.id}
              <div class="legend-row rename-row">
                <input
                  class="rename-input"
                  data-testid="cluster-rename-input"
                  bind:value={renameDraft}
                  placeholder={t("clusterLegend.renamePlaceholder")}
                  maxlength="200"
                  disabled={renameBusy}
                  onkeydown={(e) => handleRenameKeydown(e, cluster.id)}
                />
                <button
                  type="button"
                  class="legend-action"
                  data-testid="cluster-rename-save"
                  disabled={renameBusy || renameDraft.trim() === ""}
                  onclick={() => submitRename(cluster.id)}
                >
                  {t("clusterLegend.renameSave")}
                </button>
                <button type="button" class="legend-action" onclick={cancelRename}>
                  {t("clusterLegend.renameCancel")}
                </button>
              </div>
            {:else}
              <div
                class="legend-row"
                class:active
                role="button"
                tabindex="0"
                aria-pressed={active}
                data-testid="cluster-row-{cluster.id}"
                onclick={() => handleRowClick(cluster.id)}
                onkeydown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    handleRowClick(cluster.id);
                  }
                }}
              >
                <span class="cluster-swatch" style:background-color={cluster.color ?? "#8c96aa"}
                ></span>
                <span class="cluster-name">{cluster.name || cluster.id}</span>
                {#if cluster.size != null}
                  <span class="cluster-size">{cluster.size}</span>
                {/if}
                {#if !readonly}
                  <button
                    type="button"
                    class="rename-button"
                    data-testid="cluster-rename-{cluster.id}"
                    title={t("clusterLegend.rename")}
                    aria-label={t("clusterLegend.rename")}
                    onclick={(e) => startRename(cluster, e)}
                    onkeydown={(e) => e.stopPropagation()}
                  >
                    ✎
                  </button>
                {/if}
              </div>
            {/if}
          {/each}
        </div>

        {#if renameError}
          <div class="rename-error" data-testid="cluster-rename-error" role="alert">
            {renameError}
          </div>
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .cluster-legend {
    position: absolute;
    bottom: 16px;
    left: 16px;
    z-index: 20;
    min-width: 180px;
    max-width: 260px;
    background: var(--color-surface-elevated, rgba(16, 20, 32, 0.92));
    border: 1px solid var(--color-border, rgba(255, 255, 255, 0.08));
    border-radius: 10px;
    backdrop-filter: blur(8px);
    color: var(--color-text, #e4eaf7);
    font-size: 12px;
    overflow: hidden;
  }

  .legend-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: 100%;
    padding: 8px 12px;
    background: transparent;
    border: none;
    color: inherit;
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  .legend-header:disabled {
    cursor: default;
  }

  .legend-content {
    padding: 0 12px 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .legend-actions {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }

  .legend-action {
    padding: 3px 8px;
    border-radius: 6px;
    border: 1px solid var(--color-border, rgba(255, 255, 255, 0.12));
    background: transparent;
    color: inherit;
    font: inherit;
    font-size: 11px;
    cursor: pointer;
  }

  .legend-action:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .legend-action:not(:disabled):hover {
    background: rgba(255, 255, 255, 0.08);
  }

  .layer-toggle[aria-pressed="false"] {
    opacity: 0.65;
  }

  .legend-rows {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 220px;
    overflow-y: auto;
  }

  .legend-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 6px;
    border-radius: 6px;
    cursor: pointer;
  }

  .legend-row:hover {
    background: rgba(255, 255, 255, 0.06);
  }

  .legend-row.active {
    background: rgba(255, 255, 255, 0.12);
    outline: 1px solid rgba(255, 255, 255, 0.18);
  }

  .cluster-swatch {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex-shrink: 0;
    box-shadow: 0 0 6px 1px currentColor;
  }

  .cluster-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cluster-size {
    opacity: 0.55;
    font-size: 10px;
  }

  .rename-button {
    border: none;
    background: transparent;
    color: inherit;
    opacity: 0.5;
    cursor: pointer;
    font-size: 12px;
    padding: 0 2px;
  }

  .rename-button:hover {
    opacity: 1;
  }

  .rename-row {
    cursor: default;
  }

  .rename-input {
    flex: 1;
    min-width: 0;
    background: rgba(0, 0, 0, 0.35);
    border: 1px solid var(--color-border, rgba(255, 255, 255, 0.2));
    border-radius: 5px;
    color: inherit;
    font: inherit;
    font-size: 11px;
    padding: 3px 6px;
  }

  .rename-error {
    color: #ff8a8a;
    font-size: 11px;
    padding: 2px 4px;
  }
</style>
