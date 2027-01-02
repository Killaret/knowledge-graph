<script lang="ts">
  import { fade } from "svelte/transition";
  import { LinkType } from "$entities";
  import { formatDate } from "$shared/utils/date";
  import Chip from "$components/atoms/Chip.svelte";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import type { ParallelTooltipEntry } from "$entities/graph-canvas/lib/parallel-links";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  const {
    visible,
    x,
    y,
    linkType,
    weight,
    sourceType,
    sourceTitle,
    targetTitle,
    lastWeightUpdate,
    parallelCount = 1,
    parallelTypes = [],
    parallelEntries = [],
    onEdit,
    onDelete,
    onConfirm,
  }: {
    visible: boolean;
    x: number;
    y: number;
    linkType: string;
    weight: number;
    sourceType: string;
    sourceTitle: string;
    targetTitle: string;
    lastWeightUpdate?: string;
    /** UX-6.2: merged parallel-edge info — count above 1 plus every type. */
    parallelCount?: number;
    parallelTypes?: string[];
    /** UX-6-PAIR-MERGE-1: per-link direction rows for mixed-direction groups. */
    parallelEntries?: ParallelTooltipEntry[];
    onEdit?: () => void;
    onDelete?: () => void;
    onConfirm?: () => void;
  } = $props();

  const resolvedLinkType = $derived(LinkType.fromString(linkType));
  const linkTypeColor = $derived(resolvedLinkType.color);
  const hasMixedParallelDirections = $derived.by(() => {
    if (parallelCount <= 1 || parallelEntries.length < 2) return false;
    const first = parallelEntries[0];
    return parallelEntries.some(
      (entry) => entry.sourceId !== first.sourceId || entry.targetId !== first.targetId
    );
  });

  // Smart positioning to keep tooltip within viewport
  let adjustedX = $derived(x);
  let adjustedY = $derived(y);

  $effect(() => {
    if (!visible) return;

    const tooltipWidth = 240;
    const tooltipHeight = 170;
    const viewportWidth = window.innerWidth;
    const viewportHeight = window.innerHeight;

    if (x + tooltipWidth > viewportWidth - 20) {
      adjustedX = x - tooltipWidth - 10;
    }

    if (y + tooltipHeight > viewportHeight - 20) {
      adjustedY = y - tooltipHeight - 10;
    }

    if (y < 20) {
      adjustedY = 20;
    }
  });
</script>

{#if visible}
  <div
    class="link-tooltip"
    data-testid="link-tooltip"
    style="left: {adjustedX}px; top: {adjustedY}px; --link-color: {linkTypeColor}; --link-bg: {linkTypeColor}33"
    transition:fade={{ duration: 200 }}
  >
    <div class="tooltip-header">
      <Chip
        size="sm"
        color={linkTypeColor}
        borderColor={linkTypeColor}
        background="{linkTypeColor}33"
      >
        <span class="link-type-icon">{resolvedLinkType.icon}</span>
        <span>{resolvedLinkType.label}</span>
      </Chip>
      {#if sourceType === "gamma"}
        <Chip
          size="sm"
          color="#c4b5fd"
          borderColor="rgba(139, 92, 246, 0.5)"
          background="linear-gradient(135deg, #8b5cf6, #a855f7)"
        >
          {t("linkTooltip.recommended")}
        </Chip>
      {/if}
    </div>
    <div class="tooltip-body">
      <div class="tooltip-row">
        <span class="label">{t("linkTooltip.weight")}</span>
        <span class="weight-bar">
          <span class="weight-fill" style="width: {weight * 100}%; background: {linkTypeColor}"
          ></span>
          <span class="weight-value">{weight.toFixed(2)}</span>
        </span>
      </div>
      {#if !hasMixedParallelDirections}
        <div class="tooltip-row">
          <span class="label">{t("linkTooltip.from")}</span>
          <span class="value">{sourceTitle}</span>
        </div>
        <div class="tooltip-row">
          <span class="label">{t("linkTooltip.to")}</span>
          <span class="value">{targetTitle}</span>
        </div>
      {/if}
      {#if parallelCount > 1}
        {#if hasMixedParallelDirections}
          <div class="tooltip-row parallel-row">
            <span class="label">{t("linkTooltip.parallelLinks", { count: parallelCount })}</span>
          </div>
          <div class="parallel-directions" data-testid="parallel-directions">
            {#each parallelEntries as entry}
              {@const entryType = LinkType.fromString(entry.type)}
              <div class="parallel-direction-row" data-testid="parallel-direction-row">
                <span class="direction-titles">
                  {entry.sourceTitle ?? entry.sourceId} → {entry.targetTitle ?? entry.targetId}
                </span>
                <Chip
                  size="sm"
                  color={entryType.color}
                  borderColor={entryType.color}
                  background="{entryType.color}33"
                >
                  <span class="link-type-icon">{entryType.icon}</span>
                  <span>{entryType.label}</span>
                </Chip>
              </div>
            {/each}
          </div>
        {:else}
          <div class="tooltip-row parallel-row" data-testid="parallel-types">
            <span class="label">{t("linkTooltip.parallelLinks", { count: parallelCount })}</span>
            <span class="value parallel-types">
              {#each parallelTypes as ptype}
                {@const pResolved = LinkType.fromString(ptype)}
                <Chip
                  size="sm"
                  color={pResolved.color}
                  borderColor={pResolved.color}
                  background="{pResolved.color}33"
                >
                  <span class="link-type-icon">{pResolved.icon}</span>
                  <span>{pResolved.label}</span>
                </Chip>
              {/each}
            </span>
          </div>
        {/if}
      {/if}
      {#if lastWeightUpdate}
        <div class="tooltip-row last-update">
          <span class="label">{t("linkTooltip.lastWeightUpdate")}</span>
          <span class="value">{formatDate(lastWeightUpdate)}</span>
        </div>
      {/if}
    </div>
    <div class="tooltip-actions">
      {#if sourceType === "gamma"}
        {#if onConfirm}
          <button class="action-btn confirm-btn" onmousedown={onConfirm}>
            {t("linkTooltip.confirm")}
          </button>
        {/if}
        {#if onDelete}
          <button class="action-btn delete-btn" onmousedown={onDelete}>
            {t("linkTooltip.notLinked")}
          </button>
        {/if}
      {:else}
        {#if onEdit}
          <button class="action-btn edit-btn" onmousedown={onEdit}>{t("linkTooltip.edit")}</button>
        {/if}
        {#if onDelete}
          <button class="action-btn delete-btn" onmousedown={onDelete}>
            {t("linkTooltip.delete")}
          </button>
        {/if}
      {/if}
    </div>
  </div>
{/if}

<style>
  .link-tooltip {
    position: absolute;
    background: rgba(15, 23, 42, 0.95);
    border: 1px solid var(--link-color, rgba(139, 92, 246, 0.5));
    border-radius: 8px;
    padding: 12px;
    min-width: 220px;
    max-width: 300px;
    color: white;
    font-size: 13px;
    /* Transient information must not swallow canvas pan/zoom underneath;
     * action buttons below explicitly opt back into hit testing. */
    pointer-events: none;
    z-index: 1000;
    box-shadow: 0 4px 20px rgba(0, 0, 0, 0.5);
    backdrop-filter: blur(8px);
  }

  .tooltip-header {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 10px;
  }

  .link-type-icon {
    font-size: 12px;
  }

  .tooltip-body {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 10px;
  }

  .parallel-types {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    justify-content: flex-end;
  }

  .parallel-directions {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 6px;
    border: 1px solid rgba(255, 255, 255, 0.1);
    border-radius: 6px;
    background: rgba(255, 255, 255, 0.04);
  }

  .parallel-direction-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-width: 0;
  }

  .direction-titles {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: rgba(255, 255, 255, 0.88);
    font-size: 12px;
  }

  .tooltip-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
  }

  .tooltip-row.last-update {
    justify-content: flex-start;
    gap: 6px;
    font-size: 11px;
  }

  .label {
    color: rgba(255, 255, 255, 0.6);
    flex-shrink: 0;
  }

  .value {
    color: white;
    font-weight: 500;
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .weight-bar {
    position: relative;
    display: inline-flex;
    align-items: center;
    width: 80px;
    height: 18px;
    background: rgba(255, 255, 255, 0.08);
    border-radius: 10px;
    overflow: hidden;
    border: 1px solid rgba(255, 255, 255, 0.1);
  }

  .weight-fill {
    display: block;
    height: 100%;
    border-radius: 10px;
    opacity: 0.7;
  }

  .weight-value {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 10px;
    font-weight: 600;
    color: white;
    text-shadow: 0 1px 2px rgba(0, 0, 0, 0.5);
  }

  .tooltip-actions {
    display: flex;
    gap: 8px;
    border-top: 1px solid rgba(255, 255, 255, 0.1);
    padding-top: 8px;
  }

  .action-btn {
    pointer-events: auto;
    flex: 1;
    padding: 6px 12px;
    border: none;
    border-radius: 4px;
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
    transition: all 0.2s;
  }

  .edit-btn {
    background: rgba(59, 130, 246, 0.2);
    color: #60a5fa;
  }

  .edit-btn:hover {
    background: rgba(59, 130, 246, 0.3);
  }

  .confirm-btn {
    background: rgba(34, 197, 94, 0.2);
    color: #4ade80;
  }

  .confirm-btn:hover {
    background: rgba(34, 197, 94, 0.3);
  }

  .delete-btn {
    background: rgba(239, 68, 68, 0.2);
    color: #f87171;
  }

  .delete-btn:hover {
    background: rgba(239, 68, 68, 0.3);
  }
</style>
