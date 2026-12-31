<script lang="ts">
  import { onMount } from "svelte";
  import { goto } from "$app/navigation";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { isEditableKeyboardTarget } from "$shared/utils/editable-target";
  import {
    announceExclusiveOverlay,
    EXCLUSIVE_OVERLAY_EVENT,
    shouldCloseExclusiveOverlay,
  } from "$shared/utils/exclusive-overlay";
  import {
    inAppNotifications,
    markInAppNotificationRead,
  } from "$widgets/notification/in-app-notifications.svelte";

  const locale = getCurrentLocale();
  const t = (key: string) => formatMessage(key, locale);

  let open = $state(false);
  let markReadFailed = $state(false);
  let bellEl: HTMLButtonElement | undefined = $state();
  let panelEl: HTMLElement | undefined = $state();

  function timeLabel(value: string): string {
    return new Date(value).toLocaleString(locale);
  }

  // DEFECT-FIX-1 FB-10: opening the panel moves focus inside so keyboard and
  // screen-reader users land in the dialog; closing returns focus to the bell.
  $effect(() => {
    if (open && panelEl) {
      panelEl.focus();
    }
  });

  function closePanel() {
    if (!open) return;
    open = false;
    bellEl?.focus();
  }

  function togglePanel() {
    open = !open;
    if (open) announceExclusiveOverlay("notifications");
  }

  onMount(() => {
    const closeForOtherOverlay = (event: Event) => {
      if (shouldCloseExclusiveOverlay("notifications", event)) open = false;
    };
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
    return () => window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
  });

  function handleWindowKeydown(event: KeyboardEvent) {
    if (event.key === "Escape" && !isEditableKeyboardTarget(event)) closePanel();
  }

  async function markRead(event: MouseEvent, id: string) {
    event.stopPropagation();
    // DEFECT-FIX-1 FB-02: a failed mark-read leaves the item unread and tells
    // the user instead of failing silently.
    const saved = await markInAppNotificationRead(id);
    markReadFailed = !saved;
  }

  function openNote(noteId: string | null) {
    if (!noteId) return;
    open = false;
    void goto(`/notes/${noteId}`);
  }
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<div class="notifications-center">
  <button
    type="button"
    class="notifications-bell"
    bind:this={bellEl}
    onclick={togglePanel}
    aria-expanded={open}
    aria-controls="notifications-panel"
    aria-label={t("notifications.title")}
    data-testid="notifications-bell"
  >
    🔔
    {#if inAppNotifications.unreadCount > 0}
      <span class="unread-badge" data-testid="notifications-unread-count">
        {inAppNotifications.unreadCount}
      </span>
    {/if}
  </button>

  {#if open}
    <div
      class="notifications-panel"
      id="notifications-panel"
      data-testid="notifications-panel"
      role="dialog"
      aria-labelledby="notifications-panel-title"
      tabindex="-1"
      bind:this={panelEl}
    >
      <header class="panel-header">
        <h2 id="notifications-panel-title">{t("notifications.title")}</h2>
      </header>
      {#if markReadFailed}
        <p class="panel-error" role="alert" data-testid="notifications-mark-read-error">
          {t("notifications.markReadError")}
        </p>
      {/if}
      <div class="panel-list">
        {#each inAppNotifications.items as item (item.id)}
          <article
            class:unread={!item.read_at}
            class="notification-row"
            data-testid="notification-item"
          >
            <button type="button" class="notification-main" onclick={() => openNote(item.note_id)}>
              <span class="notification-title">{item.title}</span>
              {#if item.body}
                <span class="notification-body">{item.body}</span>
              {/if}
              <time datetime={item.created_at}>{timeLabel(item.created_at)}</time>
            </button>
            {#if !item.read_at}
              <button
                type="button"
                class="mark-read"
                onclick={(e) => markRead(e, item.id)}
                data-testid="notification-mark-read"
              >
                {t("notifications.markRead")}
              </button>
            {/if}
          </article>
        {:else}
          <p class="empty" data-testid="notifications-empty">{t("notifications.empty")}</p>
        {/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .notifications-center {
    position: fixed;
    top: 7px;
    right: 12px;
    z-index: 9000;
  }

  .notifications-bell {
    position: relative;
    width: 38px;
    height: 38px;
    border-radius: 50%;
    border: 1px solid rgba(125, 211, 252, 0.35);
    background: rgba(8, 15, 35, 0.86);
    color: white;
    cursor: pointer;
    font-size: 18px;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.3);
  }

  .unread-badge {
    position: absolute;
    top: -5px;
    right: -5px;
    min-width: 18px;
    height: 18px;
    padding: 0 4px;
    border-radius: 999px;
    background: #ef4444;
    color: white;
    font-size: 11px;
    font-weight: 700;
    line-height: 18px;
  }

  .notifications-panel {
    position: absolute;
    top: 44px;
    right: 0;
    width: min(360px, calc(100vw - 24px));
    max-height: 70vh;
    overflow: hidden;
    border: 1px solid rgba(125, 211, 252, 0.25);
    border-radius: 12px;
    background: rgba(8, 15, 35, 0.96);
    color: var(--color-text, #e5e7eb);
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.42);
    backdrop-filter: blur(12px);
  }

  .panel-header {
    padding: 12px 14px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.09);
  }

  .panel-header h2 {
    margin: 0;
    font-size: 15px;
  }

  .panel-list {
    max-height: calc(70vh - 48px);
    overflow-y: auto;
  }

  .notification-row {
    display: flex;
    gap: 6px;
    padding: 10px 12px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    opacity: 0.68;
  }

  .notification-row.unread {
    opacity: 1;
    background: rgba(59, 130, 246, 0.08);
  }

  .notification-main {
    flex: 1;
    min-width: 0;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    text-align: left;
    cursor: pointer;
  }

  .notification-title,
  .notification-body,
  time {
    display: block;
  }

  .notification-title {
    font-size: 13px;
    font-weight: 700;
  }

  .notification-body {
    margin-top: 3px;
    color: rgba(255, 255, 255, 0.72);
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  time {
    margin-top: 5px;
    color: rgba(255, 255, 255, 0.45);
    font-size: 11px;
  }

  .mark-read {
    align-self: center;
    border: 1px solid rgba(125, 211, 252, 0.3);
    border-radius: 6px;
    padding: 4px 7px;
    background: transparent;
    color: #7dd3fc;
    font-size: 11px;
    cursor: pointer;
    white-space: nowrap;
  }

  .panel-error {
    margin: 0;
    padding: 8px 14px;
    border-bottom: 1px solid rgba(239, 68, 68, 0.35);
    color: #fca5a5;
    font-size: 12px;
  }

  .notifications-panel:focus {
    outline: none;
  }

  .empty {
    margin: 0;
    padding: 22px 14px;
    color: rgba(255, 255, 255, 0.55);
    text-align: center;
    font-size: 13px;
  }
</style>
